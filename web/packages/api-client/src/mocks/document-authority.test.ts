import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/documents';
const key = 'document-authority-test-key';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function context(
  username = 'provider.a',
  app: 'provider' | 'backoffice' | 'member' | null = 'provider',
) {
  const session = api.signIn(username, app)!;
  const tenantId = session.activeTenantId!;
  return {
    session,
    tenantId,
    headers: {
      'X-Tenant-ID': tenantId,
      'X-CSRF-Token': session.csrfToken,
      'Idempotency-Key': key,
      'Content-Type': 'application/json',
    },
  };
}

function document(filename: string) {
  return api.world.documents.find((row) => row.originalFilename === filename)!;
}

async function call(
  path: string,
  method = 'GET',
  headers?: Record<string, string>,
  body?: unknown,
) {
  const response = await fetch(`${base}${path}`, {
    method,
    ...(headers === undefined ? {} : { headers }),
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const result = (await response.json().catch(() => null)) as {
    items: { ownerOrganizationId: string | null }[];
    document: { id: string };
    id: string;
  };
  return { status: response.status, body: result };
}

describe('document operation provenance', () => {
  it('filters read before pagination and does not borrow an unrelated upload organization', async () => {
    const { session, tenantId, headers } = context();
    const own = document('fatura-2026-03.pdf');
    const foreign = document('baska-saglayici-fatura.pdf');
    const ownId = own.ownerOrganizationId!;
    const foreignId = foreign.ownerOrganizationId!;
    session.account.memberships = [
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.read'],
        scopes: [{ type: 'ORGANIZATION', id: ownId }],
      },
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.upload'],
        scopes: [{ type: 'ORGANIZATION', id: foreignId }],
      },
    ];
    const page = await call('?limit=1', 'GET', headers);
    expect(page.status).toBe(200);
    expect(page.body.items).toHaveLength(1);
    expect([null, ownId]).toContain(page.body.items[0]!.ownerOrganizationId);
    expect((await call(`/${foreign.id}`, 'GET', headers)).status).toBe(404);
    expect(
      (await call(`/${own.id}/complete`, 'POST', headers, { sha256: 'a'.repeat(64), byteSize: 1 }))
        .status,
    ).toBe(404);
    expect(tenantId).toBe(own.tenantId);
  });

  it('accepts a valid tenant operation beside malformed grants and denies malformed-only provenance', async () => {
    const { session, headers } = context('admin.a', 'backoffice');
    const foreign = document('baska-saglayici-fatura.pdf');
    session.account.memberships = [
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.read'],
        scopes: [{ type: 'TENANT', id: foreign.id }],
      },
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.read'],
        scopes: [{ type: 'TENANT', id: null }],
      },
    ];
    expect((await call(`/${foreign.id}`, 'GET', headers)).status).toBe(200);
    session.account.memberships.pop();
    expect((await call(`/${foreign.id}`, 'GET', headers)).status).toBe(404);
    expect((await call('', 'GET', headers)).status).toBe(403);
  });

  it('checks the returned digest row against upload authority', async () => {
    const { session, headers } = context();
    const own = document('fatura-2026-03.pdf');
    const foreign = document('baska-saglayici-fatura.pdf');
    foreign.sha256 = 'b'.repeat(64);
    foreign.scanStatus = 'CLEAN';
    foreign.duplicateOfDocumentId = null;
    session.account.memberships = [
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.upload'],
        scopes: [{ type: 'ORGANIZATION', id: own.ownerOrganizationId! }],
      },
    ];
    const before = api.world.documents.length;
    const result = await call('', 'POST', headers, {
      originalFilename: 'claimed.pdf',
      contentType: 'application/pdf',
      byteSize: 100,
      ownerOrganizationId: own.ownerOrganizationId,
      sha256: foreign.sha256,
    });
    expect(result.status).toBe(201);
    expect(result.body.document.id).not.toBe(foreign.id);
    expect(api.world.documents.length).toBe(before + 1);
  });

  it('binds member access to the resolved PERSON app and selected permission', async () => {
    const { session, headers } = context('member.a', 'member');
    const doc = api.world.documents.find(
      (row) => row.id === api.world.reimbursements[0]?.receiptDocumentId,
    )!;
    expect((await call(`/${doc.id}`, 'GET', headers)).status).toBe(200);
    expect((await call(`/${document('fatura-2026-03.pdf').id}`, 'GET', headers)).status).toBe(404);
    session.app = null;
    expect((await call(`/${doc.id}`, 'GET', headers)).status).toBe(404);
    session.app = 'member';
    session.account.memberships[0]!.scopes = [{ type: 'PERSON', id: null }];
    expect((await call(`/${doc.id}`, 'GET', headers)).status).toBe(403);
  });

  it('uses narrow booking evidence when general link exists only for another organization', async () => {
    const { session, headers, tenantId } = context();
    const booking = api.world.bookings.find(
      (b) => b.tenantId === tenantId && b.status === 'CONFIRMED',
    )!;
    const property = api.world.properties.find((p) => p.id === booking.propertyId)!;
    const providerId = property.providerOrganizationId;
    const other = document('baska-saglayici-fatura.pdf').ownerOrganizationId!;
    const doc = {
      ...document('fatura-2026-03.pdf'),
      id: api.world.nextId(),
      ownerOrganizationId: providerId,
      duplicateOfDocumentId: null,
    };
    api.world.documents.push(doc);
    session.account.memberships = [
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.link'],
        scopes: [{ type: 'ORGANIZATION', id: other }],
      },
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.booking_evidence.link'],
        scopes: [{ type: 'ORGANIZATION', id: providerId }],
      },
    ];
    const result = await call(`/${doc.id}/links`, 'POST', headers, {
      aggregateType: 'BOOKING',
      aggregateId: booking.id,
      documentTypeCode: 'NO_SHOW_EVIDENCE',
    });
    expect(result.status).toBe(201);
    expect((await call(`/${doc.id}/links/${result.body.id}`, 'DELETE', headers)).status).toBe(404);
  });
});
