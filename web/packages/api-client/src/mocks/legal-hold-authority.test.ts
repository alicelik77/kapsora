import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { legalHoldAuthority } from './legal-hold-authority';
import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/legal-holds';
const permission = 'document.legal_hold.manage';
const zero = '00000000-0000-0000-0000-000000000000';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function context(
  username = 'admin.a',
  app: 'provider' | 'backoffice' | 'member' | null = 'backoffice',
) {
  const session = api.signIn(username, app)!;
  const tenantId = session.activeTenantId!;
  return {
    session,
    tenantId,
    headers: {
      'X-Tenant-ID': tenantId,
      'X-CSRF-Token': session.csrfToken,
      'Idempotency-Key': 'legal-hold-test-key',
      'Content-Type': 'application/json',
    },
  };
}

function doc(filename: string) {
  return api.world.documents.find((row) => row.originalFilename === filename)!;
}

function grant(tenantCode: string, scopes?: { type: string; id: string | null }[]) {
  return { tenantCode, permissions: [permission], ...(scopes === undefined ? {} : { scopes }) };
}

async function call(path: string, headers: Record<string, string>, body?: unknown) {
  const response = await fetch(`${base}${path}`, {
    method: 'POST',
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  const value = (await response.json()) as {
    code?: string;
    detail?: string;
    id?: string;
    documentId?: string | null;
    personId?: string | null;
    aggregateType?: string | null;
    releasedAt?: string | null;
    rowVersion?: number;
  };
  return { status: response.status, value, etag: response.headers.get('ETag') };
}

const place = (headers: Record<string, string>, body: unknown) => call('', headers, body);
const release = (id: string, headers: Record<string, string>) => call(`/${id}/release`, headers);

describe('legal-hold operation provenance in the mock', () => {
  it('uses explicit tenant scope for standard backoffice admins, including another tenant', async () => {
    for (const username of ['admin.a', 'admin.b']) {
      const { session, tenantId, headers } = context(username);
      expect(legalHoldAuthority(api, session, tenantId)).toEqual({ kind: 'tenant' });
      const target = api.world.documents.find((row) => row.tenantId === tenantId);
      const placed = await place(headers, {
        ...(target
          ? { documentId: target.id }
          : { aggregateType: 'CLAIM', aggregateId: api.world.nextId() }),
        reason: 'Test hold',
      });
      expect(placed.status).toBe(201);
      const released = await release(placed.value.id!, { ...headers, 'If-Match': placed.etag! });
      expect(released.status).toBe(200);
      expect(released.etag).toBe('"2"');
      api.reset();
    }
  });

  it('denies missing, empty, malformed, unsupported and actorless provenance', async () => {
    const { session, tenantId, headers } = context();
    const target = doc('fatura-2026-03.pdf');
    const cases = [
      grant('DEMO_A'),
      grant('DEMO_A', []),
      grant('DEMO_A', [{ type: 'TENANT', id: zero }]),
      grant('DEMO_A', [{ type: 'TENANT', id: target.id }]),
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: zero }]),
      grant('DEMO_A', [{ type: 'WORK_QUEUE', id: target.id }]),
    ];
    for (const entry of cases) {
      session.account.memberships = [entry];
      expect(legalHoldAuthority(api, session, tenantId).kind).toBe('denied');
      const denied = await place(headers, { documentId: target.id, reason: 'Test hold' });
      expect(denied.status).toBe(403);
      expect(denied.value.detail).toBe(permission);
    }
    session.account.memberships = [grant('DEMO_A', [{ type: 'TENANT', id: null }])];
    session.account.actorId = zero;
    expect((await place(headers, { documentId: target.id, reason: 'Test hold' })).status).toBe(403);
    expect(api.world.legalHolds.filter((row) => row.documentId === target.id)).toHaveLength(0);
  });

  it('keeps a valid tenant alternative despite malformed grants and rejects another app', async () => {
    const { session, tenantId, headers } = context();
    const target = doc('baska-saglayici-fatura.pdf');
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'TENANT', id: target.id }]),
      grant('DEMO_A', [{ type: 'TENANT', id: null }]),
    ];
    expect(legalHoldAuthority(api, session, tenantId)).toEqual({ kind: 'tenant' });
    expect((await place(headers, { documentId: target.id, reason: 'Test hold' })).status).toBe(201);
    session.app = 'provider';
    expect(
      (await place(headers, { personId: api.world.people[0]!.id, reason: 'Test hold' })).status,
    ).toBe(403);
    session.app = 'member';
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'PERSON', id: api.world.people[0]!.id }]),
    ];
    expect(legalHoldAuthority(api, session, tenantId).kind).toBe('denied');
    session.app = null;
    expect(legalHoldAuthority(api, session, tenantId).kind).toBe('denied');
  });

  it('pairs TENANT with backoffice and ORGANIZATION with provider', () => {
    const { session, tenantId } = context();
    const ownId = doc('fatura-2026-03.pdf').ownerOrganizationId!;
    session.account.memberships = [grant('DEMO_A', [{ type: 'TENANT', id: null }])];
    expect(legalHoldAuthority(api, session, tenantId).kind).toBe('tenant');
    session.app = 'provider';
    expect(legalHoldAuthority(api, session, tenantId).kind).toBe('denied');
    session.account.memberships = [grant('DEMO_A', [{ type: 'ORGANIZATION', id: ownId }])];
    expect(legalHoldAuthority(api, session, tenantId)).toEqual({
      kind: 'organizations',
      ids: [ownId],
    });
    session.app = 'backoffice';
    expect(legalHoldAuthority(api, session, tenantId).kind).toBe('denied');
  });

  it('does not turn a mixed-scope provider grant into tenant authority', async () => {
    const { session, tenantId, headers } = context('provider.a', 'provider');
    const own = doc('fatura-2026-03.pdf');
    const foreign = doc('baska-saglayici-fatura.pdf');
    session.account.memberships = [
      grant('DEMO_A', [
        { type: 'TENANT', id: null },
        { type: 'ORGANIZATION', id: own.ownerOrganizationId! },
      ]),
    ];
    expect(legalHoldAuthority(api, session, tenantId)).toEqual({
      kind: 'organizations',
      ids: [own.ownerOrganizationId!],
    });
    expect((await place(headers, { documentId: foreign.id, reason: 'Foreign' })).status).toBe(404);
  });

  it('checks only legal-hold organizations, deduplicates them, and includes tenant-owned objects', async () => {
    const { session, tenantId, headers } = context('provider.a', 'provider');
    const own = doc('fatura-2026-03.pdf');
    const foreign = doc('baska-saglayici-fatura.pdf');
    const tenantOwned = doc('sozlesme.pdf');
    const ownId = own.ownerOrganizationId!;
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: ownId }]),
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: ownId }]),
      {
        tenantCode: 'DEMO_A',
        permissions: ['document.read', 'document.upload', 'document.link'],
        scopes: [{ type: 'ORGANIZATION', id: foreign.ownerOrganizationId! }],
      },
    ];
    expect(legalHoldAuthority(api, session, tenantId)).toEqual({
      kind: 'organizations',
      ids: [ownId],
    });
    const ownHold = await place(headers, { documentId: own.id, reason: 'Own' });
    const tenantHold = await place(headers, { documentId: tenantOwned.id, reason: 'Tenant' });
    expect(ownHold.status).toBe(201);
    expect(tenantHold.status).toBe(201);
    expect(
      (await release(ownHold.value.id!, { ...headers, 'If-Match': ownHold.etag! })).status,
    ).toBe(200);
    expect(
      (await release(tenantHold.value.id!, { ...headers, 'If-Match': tenantHold.etag! })).status,
    ).toBe(200);
    expect((await place(headers, { documentId: foreign.id, reason: 'Foreign' })).value.code).toBe(
      'DOCUMENT_NOT_FOUND',
    );
    expect((await place(headers, { documentId: zero, reason: 'Unknown' })).value.code).toBe(
      'DOCUMENT_NOT_FOUND',
    );
    expect(api.world.legalHolds.some((row) => row.documentId === foreign.id)).toBe(false);
    expect(
      (
        await place(headers, {
          documentId: foreign.id,
          personId: api.world.people[0]!.id,
          reason: 'Multi-target',
        })
      ).status,
    ).toBe(404);
  });

  it('hides a hold outside legal-hold scope before released and version checks', async () => {
    const { session, headers } = context();
    const foreign = doc('baska-saglayici-fatura.pdf');
    const own = doc('fatura-2026-03.pdf');
    const placed = await place(headers, { documentId: foreign.id, reason: 'Private reason' });
    expect(placed.status).toBe(201);
    const hold = api.world.legalHolds.find((row) => row.id === placed.value.id)!;
    const oldVersion = hold.rowVersion;
    session.app = 'provider';
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: own.ownerOrganizationId! }]),
    ];
    for (const tag of ['"999"', placed.etag!]) {
      const hidden = await release(hold.id, { ...headers, 'If-Match': tag });
      expect(hidden.status).toBe(404);
      expect(hidden.value.code).toBe('LEGAL_HOLD_NOT_FOUND');
      expect(JSON.stringify(hidden.value)).not.toContain('Private reason');
    }
    expect(hold.rowVersion).toBe(oldVersion);
    expect(hold.releasedAt).toBeNull();
    expect((await release(zero, { ...headers, 'If-Match': placed.etag! })).value.code).toBe(
      'LEGAL_HOLD_NOT_FOUND',
    );
    const otherTenant = context('admin.b');
    expect(
      (await release(hold.id, { ...otherTenant.headers, 'If-Match': placed.etag! })).value.code,
    ).toBe('LEGAL_HOLD_NOT_FOUND');
    api.session = session;
    session.app = 'backoffice';
    session.account.memberships = [grant('DEMO_A', [{ type: 'TENANT', id: null }])];
    const released = await release(hold.id, { ...headers, 'If-Match': placed.etag! });
    expect(released.status).toBe(200);
    expect(released.etag).toBe('"2"');
    session.app = 'provider';
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: own.ownerOrganizationId! }]),
    ];
    expect((await release(hold.id, { ...headers, 'If-Match': released.etag! })).status).toBe(404);
  });

  it('preserves tenant person, aggregate, and multi-target commands; organization non-object target remains legacy', async () => {
    const { session, headers } = context();
    const personId = api.world.people[0]!.id;
    const aggregateId = api.world.nextId();
    const person = await place(headers, { personId, reason: 'Person' });
    expect(person.status).toBe(201);
    const aggregate = await place(headers, {
      aggregateType: 'SERVICE_REQUEST',
      aggregateId,
      reason: 'Aggregate',
    });
    expect(aggregate.status).toBe(201);
    const own = doc('fatura-2026-03.pdf');
    const multi = await place(headers, {
      documentId: own.id,
      personId: api.world.people[1]!.id,
      aggregateType: 'CLAIM',
      aggregateId: api.world.nextId(),
      reason: 'Multiple',
    });
    expect(multi.status).toBe(201);
    expect(multi.value.documentId).toBe(own.id);
    expect(multi.value.personId).toBe(api.world.people[1]!.id);
    for (const placed of [person, aggregate, multi]) {
      expect(
        (await release(placed.value.id!, { ...headers, 'If-Match': placed.etag! })).status,
      ).toBe(200);
    }
    session.app = 'provider';
    session.account.memberships = [
      grant('DEMO_A', [{ type: 'ORGANIZATION', id: own.ownerOrganizationId! }]),
    ];
    const legacy = await place(headers, {
      aggregateType: 'CLAIM',
      aggregateId: api.world.nextId(),
      reason: 'Legacy',
    });
    expect(legacy.status).toBe(201);
    expect((await release(legacy.value.id!, { ...headers, 'If-Match': legacy.etag! })).status).toBe(
      200,
    );
  });

  it('preserves fresh-command If-Match and conflict behavior', async () => {
    const { headers } = context();
    const target = doc('fatura-2026-03.pdf');
    const placed = await place(headers, { documentId: target.id, reason: 'Test hold' });
    expect(placed.status).toBe(201);
    expect((await release(placed.value.id!, headers)).status).toBe(428);
    const stale = await release(placed.value.id!, { ...headers, 'If-Match': '"99"' });
    expect(stale.status).toBe(412);
    expect(stale.value.code).toBe('ETAG_MISMATCH');
    const released = await release(placed.value.id!, { ...headers, 'If-Match': placed.etag! });
    expect(released.status).toBe(200);
    expect(
      (await release(placed.value.id!, { ...headers, 'If-Match': released.etag! })).value.code,
    ).toBe('LEGAL_HOLD_ALREADY_RELEASED');
  });
});
