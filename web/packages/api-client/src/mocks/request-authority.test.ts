import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { currentVersionOf, type StoredServiceRequest } from './data';
import { mockAuthorizations } from './authorization-handlers';
import { createMockServer } from './node';
import { requestAuthorityAllows } from './request-authority';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());
type Grant = {
  permissions: string[];
  scopes?: { type: string; id: string | null }[];
  validTo?: string;
};
const grant = (permission: string, type: string, id: string | null): Grant => ({
  permissions: [permission],
  scopes: [{ type, id }],
});
function signIn(grants: Grant[]) {
  api.world.accounts.find((a) => a.username === 'provider.a')!.memberships = grants.map((g) => ({
    tenantCode: 'DEMO_A',
    ...g,
  }));
  api.signIn('provider.a', null);
}
function fixture() {
  api.signIn('doctor.a');
  const tenantId = api.session!.activeTenantId!;
  const a = api.world.serviceRequests.find(
    (r) => r.tenantId === tenantId && r.status === 'APPROVED',
  )!;
  const bProvider = api.world.relationships.find(
    (r) =>
      r.tenantId === tenantId &&
      r.relationshipRole === 'PROVIDER' &&
      r.id !== a.providerOrganizationId,
  )!.id;
  const b = {
    ...a,
    id: api.world.nextId(),
    providerOrganizationId: bProvider,
    personId: api.world.nextId(),
  };
  api.world.serviceRequests.push(b);
  return { tenantId, a, b };
}
async function call(
  path: string,
  tenantId: string,
  method = 'GET',
  body?: object,
  etag = 1,
  key = crypto.randomUUID(),
) {
  const response = await fetch('http://mock.test/api/v1' + path, {
    method,
    headers: {
      'X-Tenant-ID': tenantId,
      'X-CSRF-Token': api.session!.csrfToken,
      'Content-Type': method === 'PATCH' ? 'application/merge-patch+json' : 'application/json',
      'If-Match': `"${etag}"`,
      'Idempotency-Key': key,
    },
    ...(body ? { body: JSON.stringify(body) } : {}),
  });
  const text = await response.text();
  return {
    status: response.status,
    body: JSON.parse(text) as Record<string, unknown>,
    text,
    etag: response.headers.get('ETag'),
  };
}
function effects() {
  return JSON.stringify({
    requests: api.world.serviceRequests,
    versions: api.world.serviceRequestVersions,
    accounts: api.world.entitlementAccounts,
    ledger: api.world.ledgerEntries,
    work: api.world.workItems,
    authorizations: mockAuthorizations(api.world),
  });
}
function input(row: StoredServiceRequest) {
  const line = currentVersionOf(api.world, row)!.items[0]!;
  return {
    requestType: 'DIRECT_SERVICE',
    channel: 'PROVIDER_PORTAL',
    personId: row.personId,
    enrollmentId: row.enrollmentId,
    providerOrganizationId: row.providerOrganizationId,
    serviceDate: row.serviceDate,
    items: [
      {
        serviceDefinitionId: line.serviceDefinitionId,
        unitType: line.unitType,
        requestedQuantity: '1',
        requestedAmount: '1',
        currencyCode: 'TRY',
      },
    ],
  };
}

it('filters request pages and versions by read provenance before pagination', async () => {
  const { tenantId, a, b } = fixture();
  signIn([
    grant('service_request.read', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.create', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  expect((await call(`/service-requests/${a.id}`, tenantId)).status).toBe(200);
  for (const suffix of ['', '/versions', '/versions/1'])
    expect((await call(`/service-requests/${b.id}${suffix}`, tenantId)).status).toBe(404);
  expect(
    (
      await call(
        `/service-requests?providerOrganizationId=${b.providerOrganizationId}&limit=1`,
        tenantId,
      )
    ).body['items'],
  ).toEqual([]);
});

it.each([
  ['PATCH', '', 'service_request.create', {}],
  ['PUT', '/items', 'service_request.create', { items: [] }],
  ['POST', '/submit', 'service_request.submit', {}],
  ['POST', '/return', 'service_request.review', { reasonCode: 'REVIEW_TEST' }],
  ['POST', '/reject', 'service_request.review', { reasonCode: 'REVIEW_TEST' }],
  ['POST', '/approve', 'service_request.review', { reasonCode: 'REVIEW_TEST' }],
  [
    'POST',
    '/partially-approve',
    'service_request.review',
    { reasonCode: 'REVIEW_TEST', items: [{ lineNo: 1, status: 'REJECTED' }] },
  ],
  ['POST', '/cancel', 'service_request.cancel', { reasonCode: 'REVIEW_TEST' }],
] as const)('uses the own command grant for %s %s', async (method, suffix, permission, body) => {
  const { tenantId, a, b } = fixture();
  signIn([
    grant(permission, 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.read', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  const before = effects();
  expect(
    (await call(`/service-requests/${b.id}${suffix}`, tenantId, method, body, b.rowVersion)).status,
  ).toBe(404);
  expect(effects()).toBe(before);
});

it('allows only scoped old and new provider assignments including nil provider', async () => {
  const { tenantId, a, b } = fixture();
  signIn([
    grant('service_request.create', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.read', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  const created = await call('/service-requests', tenantId, 'POST', input(a));
  expect(created.status).toBe(201);
  const id = created.body['id'] as string;
  const before = effects();
  for (const providerOrganizationId of [b.providerOrganizationId, null]) {
    expect(
      (await call(`/service-requests/${id}`, tenantId, 'PATCH', { providerOrganizationId })).status,
    ).toBe(403);
    expect(effects()).toBe(before);
  }
  signIn([
    grant('service_request.create', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.create', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  expect(
    (
      await call(`/service-requests/${id}`, tenantId, 'PATCH', {
        providerOrganizationId: b.providerOrganizationId,
      })
    ).status,
  ).toBe(200);
});

it('does not inspect a superseded source through an unrelated read grant', async () => {
  const { tenantId, a, b } = fixture();
  b.status = 'REJECTED';
  signIn([
    grant('service_request.create', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.read', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  const before = effects();
  expect(
    (await call('/service-requests', tenantId, 'POST', { ...input(a), supersedesRequestId: b.id }))
      .status,
  ).toBe(422);
  expect(effects()).toBe(before);
});

it('combines real permission alternatives without making their person/provider cross-product unrestricted', () => {
  const { tenantId, a, b } = fixture();
  signIn([
    grant('service_request.read', 'PERSON', a.personId),
    grant('authorization.manage', 'ORGANIZATION', a.providerOrganizationId!),
    grant('voucher.redeem', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  const permissions = ['service_request.read', 'authorization.manage', 'fulfilment.record'];
  const allowed = (person: string, provider: string | null) =>
    requestAuthorityAllows(api, api.session!, tenantId, permissions, person, provider);
  expect(allowed(a.personId, b.providerOrganizationId)).toBe(true);
  expect(allowed(b.personId, a.providerOrganizationId!)).toBe(true);
  expect(allowed(b.personId, b.providerOrganizationId)).toBe(false);
  expect(allowed(b.personId, null)).toBe(false);
  expect(allowed(a.personId, null)).toBe(true);
});

it('keeps member access bound and rejects absent, ambiguous, expired, zero and unsupported grants', () => {
  const { tenantId, a, b } = fixture();
  signIn([
    grant('service_request.read', 'PERSON', a.personId),
    grant('service_request.create', 'PERSON', a.personId),
    grant('service_request.read', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  api.session!.app = 'member';
  const allows = (person: string, provider: string | null) =>
    requestAuthorityAllows(api, api.session!, tenantId, ['service_request.read'], person, provider);
  expect(allows(a.personId, null)).toBe(true);
  expect(allows(b.personId, b.providerOrganizationId)).toBe(false);
  signIn([
    grant('service_request.read', 'PERSON', a.personId),
    grant('service_request.read', 'PERSON', b.personId),
  ]);
  api.session!.app = 'member';
  expect(allows(a.personId, null)).toBe(false);
  signIn([
    grant('service_request.read', 'ORGANIZATION', '00000000-0000-0000-0000-000000000000'),
    grant('service_request.read', 'PROVIDER_LOCATION', b.providerOrganizationId),
    {
      ...grant('service_request.read', 'ORGANIZATION', a.providerOrganizationId!),
      validTo: '2020-01-01',
    },
  ]);
  expect(allows(a.personId, a.providerOrganizationId!)).toBe(false);
  signIn([
    grant('service_request.read', 'TENANT', null),
    grant('service_request.create', 'ORGANIZATION', b.providerOrganizationId),
    grant('service_request.read', 'ORGANIZATION', 'bad-id'),
  ]);
  expect(allows(a.personId, null)).toBe(true);
  api.session!.app = 'provider';
  expect(allows(a.personId, null)).toBe(false);
});

it('permits bound member create/submit/cancel without borrowing provider management', async () => {
  const { tenantId, a, b } = fixture();
  signIn(
    ['create', 'submit', 'cancel'].map((p) => grant('service_request.' + p, 'PERSON', a.personId)),
  );
  api.session!.app = 'member';
  const created = await call('/service-requests', tenantId, 'POST', input(a));
  expect(created.status).toBe(201);
  const id = created.body['id'] as string;
  const submittedDraft = await call('/service-requests', tenantId, 'POST', input(a));
  expect(submittedDraft.status).toBe(201);
  expect(
    (await call(`/service-requests/${submittedDraft.body['id']}/submit`, tenantId, 'POST', {}))
      .status,
  ).toBe(200);
  // Cancel is a real own-person command; no read grant is required for its response.
  expect(
    (
      await call(`/service-requests/${id}/cancel`, tenantId, 'POST', {
        reasonCode: 'MEMBER_CANCEL',
      })
    ).status,
  ).toBe(200);
  const before = effects();
  expect(
    (await call(`/service-requests/${b.id}/submit`, tenantId, 'POST', {}, b.rowVersion)).status,
  ).toBe(404);
  expect(effects()).toBe(before);
});

it.each(['authorization.manage', 'fulfilment.record', 'service_request.read'])(
  'accepts only the independently scoped authorization read alternative %s',
  async (permission) => {
    const { tenantId, a, b } = fixture();
    const created = await call('/authorizations', tenantId, 'POST', {
      requestId: a.id,
      validTo: new Date(Date.now() + 86400000).toISOString(),
    });
    expect(created.status).toBe(201);
    signIn([
      grant(permission, 'ORGANIZATION', a.providerOrganizationId!),
      grant('voucher.redeem', 'ORGANIZATION', b.providerOrganizationId),
    ]);
    expect((await call(`/authorizations?requestId=${a.id}`, tenantId)).body['items']).toHaveLength(
      1,
    );
    a.providerOrganizationId = b.providerOrganizationId;
    expect((await call(`/authorizations?requestId=${a.id}`, tenantId)).body['items']).toEqual([]);
  },
);

it('rechecks authorization create receipts before returning cached data and never reserves twice', async () => {
  const { tenantId, a, b } = fixture();
  const grants = [
    grant('authorization.manage', 'ORGANIZATION', a.providerOrganizationId!),
    grant('authorization.manage', 'ORGANIZATION', b.providerOrganizationId),
    grant('service_request.read', 'ORGANIZATION', a.providerOrganizationId!),
  ];
  signIn(grants);
  const body = { requestId: a.id, validTo: new Date(Date.now() + 86400000).toISOString() },
    key = crypto.randomUUID();
  const first = await call('/authorizations', tenantId, 'POST', body, 1, key);
  expect(first.status).toBe(201);
  const before = effects();
  signIn(grants.slice(1));
  expect((await call('/authorizations', tenantId, 'POST', body, 1, key)).status).toBe(404);
  expect(effects()).toBe(before);
  signIn(grants);
  const replay = await call('/authorizations', tenantId, 'POST', body, 1, key);
  expect(replay.text).toBe(first.text);
  expect(replay.etag).toBe(first.etag);
  expect(effects()).toBe(before);
  expect(
    (await call('/authorizations', tenantId, 'POST', { ...body, requestId: b.id }, 1, key)).status,
  ).toBe(409);
  expect(effects()).toBe(before);
});

it('checks both original and current provider before replaying a returned request', async () => {
  const { tenantId, a, b } = fixture();
  a.status = 'PENDING_REVIEW';
  const grants = [
    grant('service_request.review', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.review', 'ORGANIZATION', b.providerOrganizationId),
  ];
  signIn(grants);
  const body = { reasonCode: 'MISSING_INFO' },
    key = crypto.randomUUID();
  const first = await call(
    `/service-requests/${a.id}/return`,
    tenantId,
    'POST',
    body,
    a.rowVersion,
    key,
  );
  expect(first.status).toBe(200);
  a.providerOrganizationId = b.providerOrganizationId;
  const before = effects();
  signIn([grants[1]!]);
  expect(
    (await call(`/service-requests/${a.id}/return`, tenantId, 'POST', body, 1, key)).status,
  ).toBe(404);
  expect(effects()).toBe(before);
  signIn(grants);
  const replay = await call(`/service-requests/${a.id}/return`, tenantId, 'POST', body, 1, key);
  expect(replay.text).toBe(first.text);
  expect(replay.etag).toBe(first.etag);
  expect(effects()).toBe(before);
});

it('applies scoped authorization alternatives before pagination', async () => {
  const { tenantId, a, b } = fixture();
  const created = await call('/authorizations', tenantId, 'POST', {
    requestId: a.id,
    validTo: new Date(Date.now() + 86400000).toISOString(),
  });
  expect(created.status).toBe(201);
  const rows = mockAuthorizations(api.world),
    first = rows[0]!;
  rows.push({ ...first, id: api.world.nextId() });
  rows.unshift({ ...first, id: api.world.nextId(), requestId: b.id });
  signIn([
    grant('fulfilment.record', 'ORGANIZATION', a.providerOrganizationId!),
    grant('voucher.redeem', 'ORGANIZATION', b.providerOrganizationId),
  ]);
  const seen: string[] = [];
  let cursor = '';
  do {
    const page = await call(
      '/authorizations?limit=1' + (cursor ? '&cursor=' + encodeURIComponent(cursor) : ''),
      tenantId,
    );
    expect(page.status).toBe(200);
    const items = page.body['items'] as { id: string; requestId: string }[];
    expect(items).toHaveLength(1);
    expect(items[0]!.requestId).toBe(a.id);
    seen.push(items[0]!.id);
    cursor = (page.body['nextCursor'] as string | null) ?? '';
    expect(seen.length).toBeLessThanOrEqual(2);
  } while (cursor);
  expect(new Set(seen).size).toBe(2);
});

it('keeps valid same-operation grants despite malformed siblings and respects each app', () => {
  const { tenantId, a, b } = fixture();
  signIn([
    {
      permissions: ['service_request.read'],
      scopes: [
        { type: 'TENANT', id: null },
        { type: 'ORGANIZATION', id: 'bad-id' },
      ],
    },
  ]);
  expect(
    requestAuthorityAllows(api, api.session!, tenantId, ['service_request.read'], b.personId, null),
  ).toBe(true);
  api.session!.app = 'provider';
  expect(
    requestAuthorityAllows(api, api.session!, tenantId, ['service_request.read'], b.personId, null),
  ).toBe(false);
  signIn([
    grant('service_request.read', 'ORGANIZATION', a.providerOrganizationId!),
    grant('service_request.read', 'TENANT', a.providerOrganizationId!),
  ]);
  expect(
    requestAuthorityAllows(
      api,
      api.session!,
      tenantId,
      ['service_request.read'],
      a.personId,
      a.providerOrganizationId,
    ),
  ).toBe(true);
  expect(
    requestAuthorityAllows(
      api,
      api.session!,
      tenantId,
      ['service_request.read'],
      b.personId,
      b.providerOrganizationId,
    ),
  ).toBe(false);
});

it('replays a successful reason command without requiring the original If-Match again', async () => {
  const { tenantId, a } = fixture();
  a.status = 'PENDING_REVIEW';
  signIn([grant('service_request.review', 'ORGANIZATION', a.providerOrganizationId!)]);
  const key = crypto.randomUUID(),
    body = { reasonCode: 'REVIEW_RETURN' };
  const first = await call(
    `/service-requests/${a.id}/return`,
    tenantId,
    'POST',
    body,
    a.rowVersion,
    key,
  );
  expect(first.status).toBe(200);
  const before = effects();
  const replay = await fetch(`http://mock.test/api/v1/service-requests/${a.id}/return`, {
    method: 'POST',
    headers: {
      'X-Tenant-ID': tenantId,
      'X-CSRF-Token': api.session!.csrfToken,
      'Content-Type': 'application/json',
      'Idempotency-Key': key,
    },
    body: JSON.stringify(body),
  });
  expect(replay.status).toBe(first.status);
  expect(await replay.text()).toBe(first.text);
  expect(replay.headers.get('ETag')).toBe(first.etag);
  expect(effects()).toBe(before);
});
