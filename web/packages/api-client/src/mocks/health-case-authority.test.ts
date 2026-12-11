import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function fixture() {
  const a = api.world.healthCases.find((row) => row.sensitivity === 'STANDARD')!;
  const aEncounter = api.world.encounters.find((row) => row.caseId === a.id)!;
  const providerA = a.providerOrganizationId!;
  const providerB = api.world.relationships.find(
    (row) =>
      row.tenantId === a.tenantId && row.id !== providerA && row.relationshipRole === 'PROVIDER',
  )!.id;
  const b = {
    ...a,
    id: api.world.nextId(),
    providerOrganizationId: providerB,
    personId: api.world.nextId(),
    openedAt: new Date(Date.parse(a.openedAt) + 60_000).toISOString(),
  };
  const bEncounter = { ...aEncounter, id: api.world.nextId(), caseId: b.id, endedAt: null };
  api.world.healthCases.push(b);
  api.world.encounters.push(bEncounter);
  return { a, aEncounter, b, bEncounter, providerA, providerB };
}

type Grant = { permissions: string[]; scopes?: { type: string; id: string | null }[] };
function signIn(grants: Grant[], app: 'backoffice' | 'provider' | 'member' | null = null) {
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  account.memberships = grants.map((grant) => ({ tenantCode: 'DEMO_A', ...grant }));
  api.signIn('provider.a', app);
  return api.session!.activeTenantId!;
}
const grant = (permission: string, type: string, id: string | null): Grant => ({
  permissions: [permission],
  scopes: [{ type, id }],
});

async function call(
  path: string,
  tenantId: string,
  method = 'GET',
  body?: object,
  extra: Record<string, string> = {},
) {
  const headers: Record<string, string> = { 'X-Tenant-ID': tenantId, ...extra };
  if (method !== 'GET') {
    headers['X-CSRF-Token'] = api.session!.csrfToken;
    headers['Idempotency-Key'] = crypto.randomUUID();
    headers['Content-Type'] = 'application/json';
  }
  const response = await fetch(`${base}${path}`, {
    method,
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  return { status: response.status, body: (await response.json()) as Record<string, unknown> };
}

it('limits all four reads by the read grant before paging and user filters', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.case.manage', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  const page = await call('/health-cases?limit=1', tenant);
  expect(page.status).toBe(200);
  expect((page.body['items'] as { id: string }[])[0]!.id).not.toBe(f.b.id);
  const filtered = await call(
    `/health-cases?providerOrganizationId=${f.providerB}&personId=${f.b.personId}`,
    tenant,
  );
  expect(filtered.body['items']).toEqual([]);
  expect(filtered.body['nextCursor']).toBeNull();
  for (const path of [
    `/health-cases/${f.b.id}`,
    `/encounters/${f.bEncounter.id}`,
    `/encounters/${f.bEncounter.id}/diagnoses`,
  ]) {
    expect((await call(path, tenant)).status).toBe(404);
  }
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(200);
  expect((await call(`/encounters/${f.aEncounter.id}`, tenant)).status).toBe(200);
});

it('limits all five commands by manage scope despite read and clinical grants elsewhere', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.manage', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  const create = {
    personId: f.a.personId,
    enrollmentId: f.a.enrollmentId,
    caseType: 'OUTPATIENT',
    providerOrganizationId: f.providerB,
  };
  expect((await call('/health-cases', tenant, 'POST', create)).status).toBe(403);
  const commands: [string, string, object][] = [
    [`/health-cases/${f.b.id}/close`, 'POST', {}],
    [
      `/health-cases/${f.b.id}/encounters`,
      'POST',
      { encounterType: 'OUTPATIENT', startedAt: new Date().toISOString() },
    ],
    [`/encounters/${f.bEncounter.id}/end`, 'POST', { endedAt: new Date().toISOString() }],
    [`/encounters/${f.bEncounter.id}/diagnoses`, 'PUT', { items: [] }],
  ];
  for (const [path, method, body] of commands) {
    expect((await call(path, tenant, method, body, { 'If-Match': '"1"' })).status).toBe(404);
  }
  expect(f.b.rowVersion).toBe(1);
  expect(f.bEncounter.rowVersion).toBe(1);
  expect(api.world.healthCases).toHaveLength(3);
});

it('lets manage-only callers create and close their own financial cases', async () => {
  const f = fixture();
  const tenant = signIn([grant('health.case.manage', 'ORGANIZATION', f.providerA)]);
  const created = await call('/health-cases', tenant, 'POST', {
    personId: f.a.personId,
    enrollmentId: f.a.enrollmentId,
    caseType: 'OUTPATIENT',
    providerOrganizationId: f.providerA,
  });
  expect(created.status).toBe(201);
  const caseId = created.body['id'] as string;
  const closed = await call(
    `/health-cases/${caseId}/close`,
    tenant,
    'POST',
    {},
    { 'If-Match': '"1"' },
  );
  expect(closed.status).toBe(200);
  expect(closed.body['status']).toBe('CLOSED');
  expect((await call(`/health-cases/${caseId}`, tenant)).status).toBe(403);
});

it('keeps the independent clinical prerequisite for scoped encounter and diagnosis commands', async () => {
  const f = fixture();
  const tenant = signIn([grant('health.case.manage', 'ORGANIZATION', f.providerA)]);
  const encounterBody = { encounterType: 'OUTPATIENT', startedAt: '2026-06-15T09:00:00.000Z' };
  expect(
    (await call(`/health-cases/${f.a.id}/encounters`, tenant, 'POST', encounterBody)).status,
  ).toBe(403);
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.clinical.read', 'ORGANIZATION', f.providerA),
  });
  const ownCase = { ...f.a, id: api.world.nextId() };
  api.world.healthCases.push(ownCase);
  const encounter = await call(
    `/health-cases/${ownCase.id}/encounters`,
    tenant,
    'POST',
    encounterBody,
  );
  expect(encounter.status).toBe(201);
  const encounterId = encounter.body['id'] as string;
  const codeValue = api.world.codeValues.find((row) => row.code === 'J06.9')!;
  expect(
    (
      await call(`/encounters/${encounterId}/diagnoses`, tenant, 'PUT', {
        items: [{ codeValueId: codeValue.id, diagnosisType: 'PRIMARY' }],
      })
    ).status,
  ).toBe(200);
  expect(
    (
      await call(
        `/encounters/${encounterId}/end`,
        tenant,
        'POST',
        {
          endedAt: '2026-06-15T09:40:00.000Z',
        },
        { 'If-Match': '"1"' },
      )
    ).status,
  ).toBe(200);
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.case.read', 'ORGANIZATION', f.providerA),
  });
  expect((await call(`/encounters/${encounterId}/diagnoses`, tenant)).status).toBe(200);
});

it('accepts same-permission organization unions and tenant authority without borrowed narrowing', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
    grant('health.case.read', 'PERSON', f.a.personId),
  ]);
  expect((await call(`/health-cases/${f.b.id}`, tenant)).status).toBe(200);
  api.session!.account.memberships = [
    grant('health.case.read', 'TENANT', null),
    grant('health.case.manage', 'ORGANIZATION', f.providerA),
  ].map((row) => ({ tenantCode: 'DEMO_A', ...row }));
  const nil = { ...f.a, id: api.world.nextId(), providerOrganizationId: null };
  api.world.healthCases.push(nil);
  expect((await call(`/health-cases/${nil.id}`, tenant)).status).toBe(200);
  expect((await call(`/health-cases/${f.b.id}`, tenant)).status).toBe(200);
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.clinical.read', 'ORGANIZATION', 'bad-id'),
  });
  expect((await call(`/health-cases/${nil.id}`, tenant)).status).toBe(200);
});

it('rejects unsupported, malformed and cross-app base grants', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'PERSON', f.a.personId),
    grant('health.case.manage', 'ORGANIZATION', f.providerB),
  ]);
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(404);
  for (const bad of [null, '00000000-0000-0000-0000-000000000000', 'bad-id']) {
    api.session!.account.memberships = [
      { tenantCode: 'DEMO_A', ...grant('health.case.read', 'ORGANIZATION', bad) },
    ];
    expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(404);
  }
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'TENANT', f.providerA) },
  ];
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(404);
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'ORGANIZATION', f.providerA) },
  ];
  api.session!.app = 'backoffice';
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(403);
  api.session!.app = 'provider';
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(200);
  api.session!.account.memberships = [
    {
      tenantCode: 'DEMO_A',
      permissions: ['health.case.read'],
      scopes: [{ type: 'PERSON', id: f.a.personId }],
    },
  ];
  api.session!.app = 'member';
  expect((await call(`/health-cases/${f.a.id}`, tenant)).status).toBe(404);
});
