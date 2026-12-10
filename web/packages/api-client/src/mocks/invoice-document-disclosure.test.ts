import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import {
  invoiceDocumentAllowed,
  invoiceDocumentRelations,
  retainInvoiceDocument,
} from './invoice-document-disclosure';
import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1';
let sequence = 0;

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function context() {
  const session = api.signIn('billing.a', 'provider')!;
  const tenantId = session.activeTenantId!;
  const tenantCode = api.world.tenants.find((row) => row.id === tenantId)!.code;
  const invoice = api.world.invoices.find((row) => row.tenantId === tenantId && row.documentId)!;
  const own = api.world.documents.find((row) => row.id === invoice.documentId)!;
  const grant = (permissions: string[], type: string, id: string | null) => ({
    tenantCode,
    permissions,
    scopes: [{ type, id }],
  });
  session.account.memberships = [
    grant(
      ['document.read', 'document.upload', 'document.link'],
      'ORGANIZATION',
      own.ownerOrganizationId!,
    ),
    grant(['invoice.read', 'invoice.manage'], 'ORGANIZATION', invoice.providerOrganizationId),
  ];
  const headers = (key = `disclosure-test-key-${++sequence}`) => ({
    'X-Tenant-ID': tenantId,
    'X-CSRF-Token': session.csrfToken,
    'Idempotency-Key': key,
    'Content-Type': 'application/json',
  });
  return { session, tenantId, tenantCode, own, invoice, grant, headers };
}

async function call(path: string, method: string, headers: Record<string, string>, body?: unknown) {
  const response = await fetch(`${base}${path}`, {
    method,
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  return {
    status: response.status,
    body: (await response.json().catch(() => null)) as {
      items: { id: string }[];
      document: { id: string };
      upload: { url: string };
      id: string;
    },
    headers: response.headers,
  };
}

describe('current invoice document disclosure', () => {
  it('requires all exact retained, live and header relations through invoice.read grants', async () => {
    const { session, tenantId, own, invoice, grant, headers } = context();
    expect(invoiceDocumentAllowed(api, session, tenantId, own.id)).toBe(true);
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(200);
    const foreign = api.world.documents.find(
      (row) => row.originalFilename === 'baska-saglayici-fatura.pdf',
    )!;
    const otherProvider = {
      ...invoice,
      id: api.world.nextId(),
      providerOrganizationId: foreign.ownerOrganizationId!,
      documentId: null,
    };
    api.world.invoices.push(otherProvider);
    retainInvoiceDocument(api.world, tenantId, own.id, otherProvider.id);
    expect(invoiceDocumentRelations(api.world, tenantId, own.id)).toContain(otherProvider.id);
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(404);
    expect((await call(`/documents/${own.id}/download`, 'POST', headers(), {})).status).toBe(404);
    const page = await call('/documents?limit=100', 'GET', headers());
    expect(page.status).toBe(200);
    expect(page.body.items.some((row: { id: string }) => row.id === own.id)).toBe(false);
    session.account.memberships.push(
      grant(['invoice.read'], 'ORGANIZATION', otherProvider.providerOrganizationId),
    );
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(200);
    session.account.memberships.pop();
    session.account.memberships.push(
      grant(['invoice.manage'], 'ORGANIZATION', otherProvider.providerOrganizationId),
    );
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(404);
  });

  it('treats null-permission links, header-only rows and missing exact targets as restrictive', async () => {
    const { session, tenantId, own, invoice, headers } = context();
    const link = api.world.documentLinks.find(
      (row) =>
        row.documentId === own.id &&
        row.aggregateType === 'INVOICE' &&
        row.aggregateId === invoice.id,
    )!;
    link.requiredPermission = null;
    invoice.documentId = null;
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(200);
    api.world.documentLinks.splice(api.world.documentLinks.indexOf(link), 1);
    invoice.documentId = own.id;
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(200);
    invoice.documentId = null;
    retainInvoiceDocument(api.world, tenantId, own.id, api.world.nextId());
    expect(invoiceDocumentAllowed(api, session, tenantId, own.id)).toBe(false);
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(404);
  });

  it('treats a protected clean digest as a miss and keeps a new logical upload independent', async () => {
    const { session, own, headers } = context();
    const digest = 'a'.repeat(64);
    own.sha256 = digest;
    const invoiceGrant = session.account.memberships.find((row) =>
      row.permissions.includes('invoice.read'),
    )!;
    session.account.memberships.splice(session.account.memberships.indexOf(invoiceGrant), 1);
    const before = api.world.documents.length;
    const upload = await call('/documents', 'POST', headers(), {
      originalFilename: 'copy.pdf',
      contentType: 'application/pdf',
      byteSize: 5,
      ownerOrganizationId: own.ownerOrganizationId,
      sha256: digest,
    });
    expect(upload.status, JSON.stringify(upload.body)).toBe(201);
    expect(upload.body.document.id).not.toBe(own.id);
    expect(upload.body.upload.url).toContain(upload.body.document.id);
    expect(api.world.documents).toHaveLength(before + 1);
    expect((await call(`/documents/${upload.body.document.id}`, 'GET', headers())).status).toBe(
      200,
    );
    expect((await call(`/documents/${own.id}`, 'GET', headers())).status).toBe(404);
  });

  it('revalidates exact upload receipts after later attachment and grant revocation', async () => {
    const { session, tenantId, own, invoice, headers } = context();
    const createHeaders = headers('disclosure-create-receipt');
    const payload = {
      originalFilename: 'fresh.pdf',
      contentType: 'application/pdf',
      byteSize: 5,
      ownerOrganizationId: own.ownerOrganizationId,
    };
    const created = await call('/documents', 'POST', createHeaders, payload);
    expect(created.status, JSON.stringify(created.body)).toBe(201);
    const id = created.body.document.id as string;
    const replay = await call('/documents', 'POST', createHeaders, payload);
    expect(replay.status).toBe(201);
    expect(replay.body).toEqual(created.body);
    const completeHeaders = headers('disclosure-complete-receipt');
    const completeBody = { sha256: 'b'.repeat(64), byteSize: 5 };
    const completed = await call(
      `/documents/${id}/complete`,
      'POST',
      completeHeaders,
      completeBody,
    );
    expect(completed.status).toBe(200);
    expect(
      (await call(`/documents/${id}/complete`, 'POST', completeHeaders, completeBody)).body,
    ).toEqual(completed.body);
    expect(
      (await call('/documents', 'POST', createHeaders, { ...payload, byteSize: 6 })).status,
    ).toBe(409);
    retainInvoiceDocument(api.world, tenantId, id, invoice.id);
    session.account.memberships = session.account.memberships.filter(
      (row) => !row.permissions.includes('invoice.read'),
    );
    expect((await call('/documents', 'POST', createHeaders, payload)).status).toBe(403);
    expect(
      (await call(`/documents/${id}/complete`, 'POST', completeHeaders, completeBody)).status,
    ).toBe(403);
    expect(api.world.documents.find((row) => row.id === id)!.scanStatus).toBe('SCANNING');
  });

  it('retains an exact generic invoice link after successful unlink', async () => {
    const { tenantId, own, headers } = context();
    const draft = api.world.invoices.find(
      (row) => row.tenantId === tenantId && row.status === 'DRAFT',
    )!;
    const linked = await call(`/documents/${own.id}/links`, 'POST', headers(), {
      aggregateType: 'INVOICE',
      aggregateId: draft.id,
      documentTypeCode: 'ALTERNATE_IMAGE',
      requiredPermission: null,
    });
    expect(linked.status, JSON.stringify(linked.body)).toBe(201);
    expect(
      (await call(`/documents/${own.id}/links/${linked.body.id}`, 'DELETE', headers())).status,
    ).toBe(204);
    expect(api.world.documentLinks.some((row) => row.id === linked.body.id)).toBe(false);
    expect(invoiceDocumentRelations(api.world, tenantId, own.id)).toContain(draft.id);
  });

  it('retains the old header when a draft image is explicitly cleared', async () => {
    const { tenantId, own, headers } = context();
    const draft = api.world.invoices.find(
      (row) => row.tenantId === tenantId && row.status === 'DRAFT',
    )!;
    const oldDocumentId = draft.documentId!;
    const response = await call(
      `/invoices/${draft.id}`,
      'PATCH',
      {
        ...headers(),
        'Content-Type': 'application/merge-patch+json',
        'If-Match': `"${draft.rowVersion}"`,
      },
      { documentId: null },
    );
    expect(response.status, JSON.stringify(response.body)).toBe(200);
    expect(draft.documentId).toBeNull();
    expect(invoiceDocumentRelations(api.world, tenantId, oldDocumentId)).toContain(draft.id);
    expect(own.id).toBe(oldDocumentId);
  });
});
