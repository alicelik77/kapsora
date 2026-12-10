import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/invoices';
let sequence = 0;

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function context() {
  const session = api.signIn('billing.a', 'provider')!;
  const tenantId = session.activeTenantId!;
  const own = document('fatura-2026-03.pdf');
  const providerId = own.ownerOrganizationId!;
  const tenantCode = api.world.tenants.find((row) => row.id === tenantId)!.code;
  const grant = (permissions: string[], type: string, id: string | null) => ({
    tenantCode,
    permissions,
    scopes: [{ type, id }],
  });
  session.account.memberships = [
    grant(['invoice.manage'], 'ORGANIZATION', providerId),
    grant(['document.link'], 'ORGANIZATION', providerId),
  ];
  return { session, tenantId, providerId, grant };
}

function document(filename: string) {
  return api.world.documents.find((row) => row.originalFilename === filename)!;
}

function headers(tenantId: string, csrfToken: string, key = `invoice-source-${++sequence}`) {
  return {
    'X-Tenant-ID': tenantId,
    'X-CSRF-Token': csrfToken,
    'Idempotency-Key': key,
    'Content-Type': 'application/json',
  };
}

function payload(providerOrganizationId: string, documentId?: string | null) {
  return {
    providerOrganizationId,
    invoiceNumber: `KPS2026SRC${++sequence}`,
    invoiceDate: '2026-03-17',
    lineExtensionAmount: '100',
    taxAmount: '0',
    payableAmount: '100',
    ...(documentId === undefined ? {} : { documentId }),
  };
}

async function call(
  path: string,
  method: 'POST' | 'PATCH',
  requestHeaders: Record<string, string>,
  body: unknown,
) {
  const response = await fetch(`${base}${path}`, {
    method,
    headers: requestHeaders,
    body: JSON.stringify(body),
  });
  return {
    status: response.status,
    body: (await response.json()) as Record<string, unknown>,
    etag: response.headers.get('etag'),
  };
}

const snapshot = () =>
  JSON.stringify({
    invoices: api.world.invoices,
    links: api.world.documentLinks,
    allocations: api.world.invoiceAllocations,
    claims: api.world.claims,
  });

describe('invoice document source ingress', () => {
  it('refuses foreign, missing, wrong-app, absent and malformed grants without a write', async () => {
    const { session, tenantId, providerId, grant } = context();
    const foreign = document('baska-saglayici-fatura.pdf');
    foreign.duplicateOfDocumentId = document('fatura-2026-03.pdf').id;
    const requestHeaders = headers(tenantId, session.csrfToken);
    const invoice = payload(providerId, foreign.id);
    const before = snapshot();
    const foreignResult = await call('', 'POST', requestHeaders, invoice);
    expect(foreignResult.status).toBe(422);
    expect(foreignResult.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
    expect(snapshot()).toBe(before);

    const absent = await call('', 'POST', headers(tenantId, session.csrfToken), {
      ...invoice,
      documentId: api.world.nextId(),
    });
    expect(absent.status).toBe(422);
    expect(absent.body.code).toBe(foreignResult.body.code);
    expect(absent.body.title).toBe(foreignResult.body.title);
    expect(absent.body.detail).toBe(foreignResult.body.detail);
    const otherTenant = {
      ...foreign,
      id: api.world.nextId(),
      tenantId: api.world.tenants.find((row) => row.id !== tenantId)!.id,
    };
    api.world.documents.push(otherTenant);
    const wrongTenant = await call('', 'POST', headers(tenantId, session.csrfToken), {
      ...invoice,
      documentId: otherTenant.id,
    });
    expect(wrongTenant.status).toBe(422);
    expect(wrongTenant.body.code).toBe(foreignResult.body.code);
    expect(wrongTenant.body.title).toBe(foreignResult.body.title);

    session.account.memberships = [
      grant(['invoice.manage'], 'ORGANIZATION', providerId),
      grant(['document.read'], 'ORGANIZATION', foreign.ownerOrganizationId!),
    ];
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    session.account.memberships.push({
      tenantCode: grant([], 'TENANT', null).tenantCode,
      permissions: ['document.link'],
      scopes: [{ type: 'TENANT', id: foreign.id }],
    });
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    session.account.memberships.at(-1)!.scopes = [];
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    delete session.account.memberships.at(-1)!.scopes;
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    session.account.memberships.at(-1)!.scopes = [{ type: 'PERSON', id: api.world.nextId() }];
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    session.account.memberships.at(-1)!.scopes = [{ type: 'TENANT', id: null }];
    expect((await call('', 'POST', headers(tenantId, session.csrfToken), invoice)).status).toBe(
      422,
    );
    expect(snapshot()).toBe(before);
  });

  it('accepts an independent source organization, tenant grant, null owner and logical duplicate', async () => {
    const { session, tenantId, providerId, grant } = context();
    const foreign = document('baska-saglayici-fatura.pdf');
    const own = document('fatura-2026-03.pdf');
    foreign.duplicateOfDocumentId = own.id;
    session.account.memberships.push(
      grant(['document.link'], 'ORGANIZATION', foreign.ownerOrganizationId!),
    );
    const cross = await call(
      '',
      'POST',
      headers(tenantId, session.csrfToken),
      payload(providerId, foreign.id),
    );
    expect(cross.status).toBe(201);
    expect(cross.body.documentId).toBe(foreign.id);
    expect(
      api.world.documentLinks.some(
        (link) => link.documentId === foreign.id && link.aggregateId === cross.body.id,
      ),
    ).toBe(true);

    session.account.memberships = [
      grant(['invoice.manage'], 'ORGANIZATION', providerId),
      {
        tenantCode: grant([], 'TENANT', null).tenantCode,
        permissions: ['document.link'],
        scopes: [
          { type: 'ORGANIZATION', id: providerId },
          { type: 'TENANT', id: null },
        ],
      },
    ];
    const tenant = await call(
      '',
      'POST',
      headers(tenantId, session.csrfToken),
      payload(providerId, foreign.id),
    );
    expect(tenant.status).toBe(201);
    session.account.memberships = [
      grant(['invoice.manage'], 'ORGANIZATION', providerId),
      grant(['document.link'], 'ORGANIZATION', providerId),
    ];
    const unowned = document('sozlesme.pdf');
    expect(unowned.ownerOrganizationId).toBeNull();
    expect(
      (
        await call(
          '',
          'POST',
          headers(tenantId, session.csrfToken),
          payload(providerId, unowned.id),
        )
      ).status,
    ).toBe(201);
  });

  it('checks the merged retained source, permits clear, and keeps scan eligibility', async () => {
    const { session, tenantId, providerId, grant } = context();
    const own = document('fatura-2026-03.pdf');
    const created = await call(
      '',
      'POST',
      headers(tenantId, session.csrfToken),
      payload(providerId, own.id),
    );
    expect(created.status).toBe(201);
    const path = `/${created.body.id as string}`;
    const patchHeaders = {
      ...headers(tenantId, session.csrfToken),
      'If-Match': created.etag!,
      'Content-Type': 'application/merge-patch+json',
    };
    session.account.memberships = [grant(['invoice.manage'], 'ORGANIZATION', providerId)];
    const before = snapshot();
    const refused = await call(path, 'PATCH', patchHeaders, { notes: 'retained' });
    expect(refused.status).toBe(422);
    expect(refused.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
    expect(snapshot()).toBe(before);

    const cleared = await call(
      path,
      'PATCH',
      { ...patchHeaders, 'Idempotency-Key': `invoice-clear-${++sequence}` },
      { documentId: null },
    );
    expect(cleared.status).toBe(200);
    expect(cleared.body.documentId).toBeUndefined();
    expect(
      api.world.documentLinks.some(
        (link) => link.aggregateId === created.body.id && link.documentId === own.id,
      ),
    ).toBe(true);
    expect(api.world.documents.some((row) => row.id === own.id)).toBe(true);

    const noDocumentHeaders = headers(tenantId, session.csrfToken);
    const noDocumentBody = payload(providerId);
    const documentFree = await call('', 'POST', noDocumentHeaders, noDocumentBody);
    expect(documentFree.status).toBe(201);
    expect((await call('', 'POST', noDocumentHeaders, noDocumentBody)).body).toEqual(
      documentFree.body,
    );

    session.account.memberships.push(grant(['document.link'], 'ORGANIZATION', providerId));
    for (const filename of ['yeni-fatura.pdf', 'makbuz.pdf', 'eski-rapor.pdf']) {
      const result = await call(
        '',
        'POST',
        headers(tenantId, session.csrfToken),
        payload(providerId, document(filename).id),
      );
      expect(result.status).toBe(422);
      expect(result.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
    }
    expect(
      (await call('', 'POST', headers(tenantId, session.csrfToken), payload(providerId))).status,
    ).toBe(201);
  });

  it('authorizes replacement independently and protects a report source after invoice clear', async () => {
    const { session, tenantId, providerId, grant } = context();
    const own = document('fatura-2026-03.pdf');
    const foreign = document('baska-saglayici-fatura.pdf');
    const report = api.world.medicalReports.find(
      (row) => row.issuingProviderOrganizationId === providerId,
    )!;
    api.world.documentLinks.push({
      ...api.world.documentLinks[0]!,
      id: api.world.nextId(),
      documentId: own.id,
      aggregateType: 'MEDICAL_REPORT',
      aggregateId: report.id,
      documentTypeCode: 'MEDICAL_REPORT',
      requiredPermission: null,
    });
    const created = await call(
      '',
      'POST',
      headers(tenantId, session.csrfToken),
      payload(providerId, own.id),
    );
    expect(created.status).toBe(201);
    const requestHeaders = {
      ...headers(tenantId, session.csrfToken),
      'If-Match': created.etag!,
      'Content-Type': 'application/merge-patch+json',
    };
    const before = snapshot();
    const refused = await call(`/${created.body.id as string}`, 'PATCH', requestHeaders, {
      documentId: foreign.id,
    });
    expect(refused.status).toBe(422);
    expect(snapshot()).toBe(before);
    session.account.memberships.push(
      grant(['document.link'], 'ORGANIZATION', foreign.ownerOrganizationId!),
    );
    const replaced = await call(`/${created.body.id as string}`, 'PATCH', requestHeaders, {
      documentId: foreign.id,
    });
    expect(replaced.status).toBe(200);
    expect(replaced.body.documentId).toBe(foreign.id);
    expect(
      api.world.documentLinks.some(
        (link) => link.aggregateId === created.body.id && link.documentId === foreign.id,
      ),
    ).toBe(true);

    const cleared = await call(
      `/${created.body.id as string}`,
      'PATCH',
      {
        ...requestHeaders,
        'Idempotency-Key': `invoice-protected-clear-${++sequence}`,
        'If-Match': replaced.etag!,
      },
      { documentId: null },
    );
    expect(cleared.status).toBe(200);
    expect(
      api.world.documentLinks.some(
        (link) =>
          link.aggregateType === 'MEDICAL_REPORT' &&
          link.aggregateId === report.id &&
          link.documentId === own.id,
      ),
    ).toBe(true);

    session.account.memberships = [grant(['document.read'], 'ORGANIZATION', providerId)];
    const readHeaders = { 'X-Tenant-ID': tenantId, 'X-CSRF-Token': session.csrfToken };
    const get = await fetch(`http://mock.test/api/v1/documents/${own.id}`, {
      headers: readHeaders,
    });
    const list = await fetch('http://mock.test/api/v1/documents', { headers: readHeaders });
    const download = await fetch(`http://mock.test/api/v1/documents/${own.id}/download`, {
      method: 'POST',
      headers: { ...readHeaders, 'Idempotency-Key': `invoice-protected-read-${++sequence}` },
    });
    expect(get.status).toBe(404);
    expect(
      ((await list.json()) as { items: { id: string }[] }).items.map((row) => row.id),
    ).not.toContain(own.id);
    expect(download.status).toBe(404);
  });

  it('rechecks the saved create and update source after header movement without scanning or relinking', async () => {
    const { session, tenantId, providerId, grant } = context();
    const own = document('fatura-2026-03.pdf');
    const foreign = document('baska-saglayici-fatura.pdf');
    const createHeaders = headers(tenantId, session.csrfToken);
    const body = payload(providerId, own.id);
    const created = await call('', 'POST', createHeaders, body);
    expect(created.status).toBe(201);
    const path = `/${created.body.id as string}`;
    const updateHeaders = {
      ...headers(tenantId, session.csrfToken),
      'If-Match': created.etag!,
      'Content-Type': 'application/merge-patch+json',
    };
    const updated = await call(path, 'PATCH', updateHeaders, { notes: 'saved with A' });
    expect(updated.status).toBe(200);
    const live = api.world.invoices.find((row) => row.id === created.body.id)!;
    live.documentId = foreign.id;
    live.status = 'SUBMITTED';
    own.scanStatus = 'INFECTED';
    api.world.documentLinks = api.world.documentLinks.filter(
      (link) => link.aggregateId !== live.id,
    );
    const before = snapshot();
    expect((await call('', 'POST', createHeaders, body)).body).toEqual(created.body);
    expect((await call(path, 'PATCH', updateHeaders, { notes: 'saved with A' })).body).toEqual(
      updated.body,
    );
    expect(snapshot()).toBe(before);

    session.account.memberships = [
      grant(['invoice.manage'], 'ORGANIZATION', providerId),
      grant(['document.link'], 'ORGANIZATION', foreign.ownerOrganizationId!),
    ];
    const createDenied = await call('', 'POST', createHeaders, body);
    const updateDenied = await call(path, 'PATCH', updateHeaders, { notes: 'saved with A' });
    expect(createDenied.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
    expect(updateDenied.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
    expect(snapshot()).toBe(before);
    session.account.memberships = [
      grant(['invoice.manage'], 'ORGANIZATION', providerId),
      grant(['document.link'], 'ORGANIZATION', providerId),
    ];
    own.ownerOrganizationId = foreign.ownerOrganizationId!;
    expect((await call('', 'POST', createHeaders, body)).body.code).toBe(
      'INVOICE_DOCUMENT_UNUSABLE',
    );
    live.documentId = null;
    expect((await call(path, 'PATCH', updateHeaders, { notes: 'saved with A' })).body.code).toBe(
      'INVOICE_DOCUMENT_UNUSABLE',
    );
  });

  it('preserves the clinical receipt gate and rejects malformed stored proof', async () => {
    const { session, tenantId, providerId, grant } = context();
    session.account.memberships.push(grant(['health.clinical.read'], 'ORGANIZATION', providerId));
    const requestHeaders = headers(tenantId, session.csrfToken);
    const body = payload(providerId);
    const first = await call('', 'POST', requestHeaders, body);
    expect(first.status).toBe(201);
    expect(first.body.projection).toBe('CLINICAL');
    session.account.memberships.pop();
    expect((await call('', 'POST', requestHeaders, body)).status).toBe(403);

    const corruptKey = `invoice-malformed-${++sequence}`;
    api.rememberIdempotent(
      `${tenantId}:create:${corruptKey}`,
      201,
      {
        ...first.body,
        id: api.world.nextId(),
      },
      first.etag,
    );
    const corrupt = await call('', 'POST', headers(tenantId, session.csrfToken, corruptKey), body);
    expect(corrupt.status).toBe(422);
    expect(corrupt.body.code).toBe('INVOICE_DOCUMENT_UNUSABLE');
  });
});
