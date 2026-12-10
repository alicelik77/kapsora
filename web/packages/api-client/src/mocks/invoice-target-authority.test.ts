import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import type { StoredDocument } from './data';
import { invoiceAttachmentTarget } from './invoice-target-authority';
import { createMockServer } from './node';
import { reportRelations } from './report-document-authority';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/documents';
let sequence = 0;

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function fixture() {
  const session = api.signIn('billing.a', 'provider')!;
  const tenantId = session.activeTenantId!;
  const tenantCode = api.world.tenants.find((row) => row.id === tenantId)!.code;
  const own = api.world.documents.find((row) => row.originalFilename === 'fatura-2026-03.pdf')!;
  const foreign = api.world.documents.find(
    (row) => row.originalFilename === 'baska-saglayici-fatura.pdf',
  )!;
  const providerId = own.ownerOrganizationId!;
  const draft = api.world.invoices.find(
    (row) =>
      row.tenantId === tenantId &&
      row.status === 'DRAFT' &&
      row.providerOrganizationId === providerId,
  )!;
  const source: StoredDocument = {
    ...own,
    id: api.world.nextId(),
    originalFilename: 'invoice-target-pending.pdf',
    scanStatus: 'SCANNING' as const,
    duplicateOfDocumentId: foreign.id,
  };
  api.world.documents.push(source);
  const grant = (permissions: string[], type: string, id: string | null) => ({
    tenantCode,
    permissions,
    scopes: [{ type, id }],
  });
  session.account.memberships = [
    grant(['document.link'], 'ORGANIZATION', providerId),
    grant(['invoice.manage'], 'ORGANIZATION', providerId),
  ];
  return { session, tenantId, tenantCode, providerId, draft, source, foreign, grant };
}

function headers(tenantId: string, csrfToken: string, key = `invoice-target-key-${++sequence}`) {
  return {
    'X-Tenant-ID': tenantId,
    'X-CSRF-Token': csrfToken,
    'Idempotency-Key': key,
    'Content-Type': 'application/json',
  };
}

function linkBody(invoiceId: string, documentTypeCode = 'OTHER') {
  return {
    aggregateType: 'INVOICE',
    aggregateId: invoiceId,
    documentTypeCode,
    requiredPermission: 'invoice.read',
  };
}

async function link(documentId: string, requestHeaders: Record<string, string>, body: unknown) {
  const response = await fetch(`${base}/${documentId}/links`, {
    method: 'POST',
    headers: requestHeaders,
    body: JSON.stringify(body),
  });
  const raw = await response.clone().text();
  return {
    status: response.status,
    body: (await response.json()) as Record<string, unknown>,
    raw,
    replayed: response.headers.get('Idempotent-Replayed'),
  };
}

async function unlink(documentId: string, linkId: string, requestHeaders: Record<string, string>) {
  const response = await fetch(`${base}/${documentId}/links/${linkId}`, {
    method: 'DELETE',
    headers: requestHeaders,
  });
  return {
    status: response.status,
    body: (await response.json().catch(() => null)) as Record<string, unknown> | null,
  };
}

describe('INVOICE document link target authority', () => {
  it.each(['PENDING', 'SCANNING'] as const)(
    'authorizes a %s logical source independently of its DRAFT target and permits unlink',
    async (scanStatus) => {
      const f = fixture();
      f.source.scanStatus = scanStatus;
      const requestHeaders = headers(f.tenantId, f.session.csrfToken);
      const body = linkBody(f.draft.id, 'SUPPORTING_EVIDENCE');
      const created = await link(f.source.id, requestHeaders, body);
      expect(created.status).toBe(201);
      expect(created.body.documentId).toBe(f.source.id);
      expect(created.body.documentTypeCode).toBe('SUPPORTING_EVIDENCE');
      expect(created.body.requiredPermission).toBe('invoice.read');
      expect(f.source.scanStatus).toBe(scanStatus);
      expect((await unlink(f.source.id, created.body.id as string, requestHeaders)).status).toBe(
        204,
      );
      expect(api.world.documentLinks.some((row) => row.id === created.body.id)).toBe(false);
      expect(api.world.documents.some((row) => row.id === f.source.id)).toBe(true);
    },
  );

  it('leaves SERVICE_REQUEST document type and retained report protection untouched', async () => {
    const f = fixture();
    const request = api.world.serviceRequests.find((row) => row.tenantId === f.tenantId)!;
    const ordinary = await link(f.source.id, headers(f.tenantId, f.session.csrfToken), {
      aggregateType: 'SERVICE_REQUEST',
      aggregateId: request.id,
      documentTypeCode: 'INVOICE',
    });
    expect(ordinary.status).toBe(201);

    const report = api.world.medicalReports.find(
      (row) => row.issuingProviderOrganizationId === f.providerId,
    )!;
    api.world.documentLinks.push({
      ...api.world.documentLinks[0]!,
      id: api.world.nextId(),
      documentId: f.source.id,
      aggregateType: 'MEDICAL_REPORT',
      aggregateId: report.id,
      documentTypeCode: 'MEDICAL_REPORT',
    });
    const created = await link(
      f.source.id,
      headers(f.tenantId, f.session.csrfToken),
      linkBody(f.draft.id),
    );
    expect(created.status).toBe(201);
    expect(
      (
        await unlink(
          f.source.id,
          created.body.id as string,
          headers(f.tenantId, f.session.csrfToken),
        )
      ).status,
    ).toBe(204);
    expect(reportRelations(api.world, f.source.id)).toContain(report.id);
  });

  it('masks foreign, missing, other-tenant and malformed target grants without writing a link', async () => {
    const f = fixture();
    const other = {
      ...f.draft,
      id: api.world.nextId(),
      providerOrganizationId: f.foreign.ownerOrganizationId!,
    };
    const otherTenant = {
      ...f.draft,
      id: api.world.nextId(),
      tenantId: api.world.tenants.find((row) => row.id !== f.tenantId)!.id,
    };
    api.world.invoices.push(other, otherTenant);
    const before = api.world.documentLinks.length;
    for (const target of [other.id, otherTenant.id, api.world.nextId()]) {
      const result = await link(
        f.source.id,
        headers(f.tenantId, f.session.csrfToken),
        linkBody(target),
      );
      expect(result.status).toBe(404);
      expect(result.body.code).toBe('DOCUMENT_NOT_FOUND');
    }
    f.session.account.memberships.push(f.grant(['document.read'], 'TENANT', null));
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(other.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships.splice(1, 1);
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships.splice(
      1,
      0,
      f.grant(['invoice.manage'], 'ORGANIZATION', f.providerId),
    );
    f.session.account.memberships[1]!.scopes = [{ type: 'TENANT', id: other.id }];
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships[1]!.scopes = [];
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    delete f.session.account.memberships[1]!.scopes;
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships[1]!.scopes = [{ type: 'PERSON', id: api.world.nextId() }];
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships[1]!.scopes = [{ type: 'ORGANIZATION', id: f.providerId }];
    f.draft.providerOrganizationId = '';
    expect(invoiceAttachmentTarget(api, f.session, f.tenantId, f.draft.id)).toBeUndefined();
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    expect(api.world.documentLinks).toHaveLength(before);
  });

  it('allows independent source and target organization alternatives, tenant and null-owner sources', async () => {
    const f = fixture();
    const foreignTarget = {
      ...f.draft,
      id: api.world.nextId(),
      providerOrganizationId: f.foreign.ownerOrganizationId!,
    };
    api.world.invoices.push(foreignTarget);
    f.session.account.memberships.push(
      f.grant(['invoice.manage'], 'ORGANIZATION', foreignTarget.providerOrganizationId),
    );
    const cross = await link(
      f.source.id,
      headers(f.tenantId, f.session.csrfToken),
      linkBody(foreignTarget.id),
    );
    expect(cross.status).toBe(201);

    const nullOwned = api.world.documents.find((row) => row.originalFilename === 'sozlesme.pdf')!;
    expect(nullOwned.ownerOrganizationId).toBeNull();
    expect(
      (await link(nullOwned.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(201);

    const finance = api.signIn('financial.reviewer', 'backoffice')!;
    expect(invoiceAttachmentTarget(api, finance, f.tenantId, foreignTarget.id)?.id).toBe(
      foreignTarget.id,
    );
    expect(
      (await link(f.foreign.id, headers(f.tenantId, finance.csrfToken), linkBody(foreignTarget.id)))
        .status,
    ).toBe(201);
  });

  it('refuses wrong-app and actorless target contexts, and a foreign persisted unlink', async () => {
    const f = fixture();
    const before = api.world.documentLinks.length;
    f.session.account.memberships[1]!.scopes = [{ type: 'TENANT', id: null }];
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    f.session.account.memberships[1]!.scopes = [{ type: 'ORGANIZATION', id: f.providerId }];
    f.session.app = 'member';
    expect(invoiceAttachmentTarget(api, f.session, f.tenantId, f.draft.id)).toBeUndefined();
    f.session.app = 'provider';
    f.session.account.actorId = '';
    expect(
      (await link(f.source.id, headers(f.tenantId, f.session.csrfToken), linkBody(f.draft.id)))
        .status,
    ).toBe(404);
    expect(api.world.documentLinks).toHaveLength(before);

    f.session.account.actorId = api.world.nextId();
    const foreignInvoice = {
      ...f.draft,
      id: api.world.nextId(),
      providerOrganizationId: f.foreign.ownerOrganizationId!,
    };
    api.world.invoices.push(foreignInvoice);
    const seeded = {
      ...api.world.documentLinks[0]!,
      id: api.world.nextId(),
      documentId: f.source.id,
      aggregateType: 'INVOICE',
      aggregateId: foreignInvoice.id,
      documentTypeCode: 'OTHER',
    };
    api.world.documentLinks.push(seeded);
    const refused = await unlink(f.source.id, seeded.id, headers(f.tenantId, f.session.csrfToken));
    expect(refused.status).toBe(404);
    expect(refused.body?.code).toBe('DOCUMENT_NOT_FOUND');
    expect(api.world.documentLinks.some((row) => row.id === seeded.id)).toBe(true);
  });

  it.each([
    'SUBMITTED',
    'IN_BATCH',
    'RETURNED',
    'APPROVED',
    'REJECTED',
    'SETTLED',
    'CANCELLED',
  ] as const)('refuses new link and unlink on an accessible %s invoice', async (status) => {
    const f = fixture();
    const requestHeaders = headers(f.tenantId, f.session.csrfToken);
    const created = await link(f.source.id, requestHeaders, linkBody(f.draft.id));
    expect(created.status).toBe(201);
    f.draft.status = status;
    const before = api.world.documentLinks.length;
    const newLink = await link(
      f.source.id,
      headers(f.tenantId, f.session.csrfToken),
      linkBody(f.draft.id, 'SECONDARY'),
    );
    const removed = await unlink(f.source.id, created.body.id as string, requestHeaders);
    expect(newLink.status).toBe(409);
    expect(newLink.body.code).toBe('INVOICE_FROZEN');
    expect(removed.status).toBe(409);
    expect(removed.body?.code).toBe('INVOICE_FROZEN');
    expect(api.world.documentLinks).toHaveLength(before);
  });

  it('attaches to a new correction DRAFT while its returned parent remains frozen', async () => {
    const f = fixture();
    f.draft.status = 'RETURNED';
    const correction = {
      ...f.draft,
      id: api.world.nextId(),
      status: 'DRAFT' as const,
      supersedesInvoiceId: f.draft.id,
      documentId: null,
    };
    api.world.invoices.push(correction);
    const old = await link(
      f.source.id,
      headers(f.tenantId, f.session.csrfToken),
      linkBody(f.draft.id),
    );
    expect(old.status).toBe(409);
    expect(old.body.code).toBe('INVOICE_FROZEN');
    const fresh = await link(
      f.source.id,
      headers(f.tenantId, f.session.csrfToken),
      linkBody(correction.id),
    );
    expect(fresh.status).toBe(201);
  });

  it('replays the exact saved link after unlink and submit, rechecking both grants without relinking', async () => {
    const f = fixture();
    const requestHeaders = headers(f.tenantId, f.session.csrfToken);
    const body = linkBody(f.draft.id);
    const first = await link(f.source.id, requestHeaders, body);
    expect(first.status).toBe(201);
    expect(first.replayed).toBeNull();
    expect((await unlink(f.source.id, first.body.id as string, requestHeaders)).status).toBe(204);
    f.draft.status = 'SUBMITTED';
    f.source.scanStatus = 'INFECTED';
    const before = api.world.documentLinks.length;
    const replay = await link(f.source.id, requestHeaders, body);
    expect(replay.status).toBe(201);
    expect(replay.replayed).toBe('true');
    expect(replay.body).toEqual(first.body);
    expect(replay.raw).toBe(first.raw);
    expect(api.world.documentLinks).toHaveLength(before);

    const changed = await link(f.source.id, requestHeaders, {
      ...body,
      documentTypeCode: 'OTHER_TWO',
    });
    expect(changed.status).toBe(409);
    expect(changed.body.code).toBe('IDEMPOTENCY_CONFLICT');
    const otherPath = await link(f.foreign.id, requestHeaders, body);
    expect(otherPath.status).toBe(409);
    expect(otherPath.body.code).toBe('IDEMPOTENCY_CONFLICT');

    f.session.account.memberships = [f.grant(['document.link'], 'ORGANIZATION', f.providerId)];
    expect((await link(f.source.id, requestHeaders, body)).status).toBe(404);
    f.session.account.memberships = [
      f.grant(['document.link'], 'ORGANIZATION', f.foreign.ownerOrganizationId!),
      f.grant(['invoice.manage'], 'ORGANIZATION', f.providerId),
    ];
    expect((await link(f.source.id, requestHeaders, body)).status).toBe(404);
    f.session.account.memberships[0]!.scopes = [{ type: 'ORGANIZATION', id: f.providerId }];
    f.draft.providerOrganizationId = f.foreign.ownerOrganizationId!;
    expect((await link(f.source.id, requestHeaders, body)).status).toBe(404);
    expect(api.world.documentLinks).toHaveLength(before);
  });

  it('keeps a saved key scoped to its actor and tenant', async () => {
    const f = fixture();
    const requestHeaders = headers(f.tenantId, f.session.csrfToken);
    const body = linkBody(f.draft.id);
    const first = await link(f.source.id, requestHeaders, body);
    expect(first.status).toBe(201);
    const otherAccount = {
      ...f.session.account,
      actorId: api.world.nextId(),
      username: 'billing.other',
      memberships: f.session.account.memberships.map((row) => ({ ...row })),
    };
    api.world.accounts.push(otherAccount);
    const other = api.signIn(otherAccount.username, 'provider')!;
    const collision = await link(
      f.source.id,
      headers(f.tenantId, other.csrfToken, requestHeaders['Idempotency-Key']),
      body,
    );
    expect(collision.status).toBe(409);
    expect(collision.body.code).toBe('DOCUMENT_LINK_EXISTS');
    expect(api.world.documentLinks.filter((row) => row.id === first.body.id)).toHaveLength(1);

    const tenantB = api.world.tenants.find((row) => row.id !== f.tenantId)!;
    const providerB = api.world.relationships.find(
      (row) => row.tenantId === tenantB.id && row.relationshipRole === 'PROVIDER',
    )!;
    const sourceB: StoredDocument = {
      ...f.source,
      id: api.world.nextId(),
      tenantId: tenantB.id,
      ownerOrganizationId: providerB.id,
    };
    const invoiceB = {
      ...f.draft,
      id: api.world.nextId(),
      tenantId: tenantB.id,
      providerOrganizationId: providerB.id,
    };
    api.world.documents.push(sourceB);
    api.world.invoices.push(invoiceB);
    f.session.account.memberships.push(
      {
        tenantCode: tenantB.code,
        permissions: ['document.link'],
        scopes: [{ type: 'ORGANIZATION', id: providerB.id }],
      },
      {
        tenantCode: tenantB.code,
        permissions: ['invoice.manage'],
        scopes: [{ type: 'ORGANIZATION', id: providerB.id }],
      },
    );
    api.session = f.session;
    f.session.activeTenantId = tenantB.id;
    const tenantResult = await link(
      sourceB.id,
      headers(tenantB.id, f.session.csrfToken, requestHeaders['Idempotency-Key']),
      linkBody(invoiceB.id),
    );
    expect(tenantResult.status).toBe(201);
    expect(tenantResult.body.id).not.toBe(first.body.id);
  });
});
