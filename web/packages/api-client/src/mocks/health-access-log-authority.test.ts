import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer();
const base = 'http://mock.test/api/v1/health-access-log';
const nil = '00000000-0000-0000-0000-000000000000';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

type Grant = {
  tenantCode?: string;
  permissions: string[];
  scopes?: { type: string; id: string | null }[];
  membershipOnly?: boolean;
  validityEmpty?: boolean;
  validFrom?: string | null;
  validTo?: string | null;
};
type Result = {
  status: number;
  body: {
    code?: string;
    detail?: string;
    items?: { id: string; personId: string | null }[];
    nextCursor?: string | null;
  };
};

function tenant(code = 'DEMO_A') {
  return api.world.tenants.find((row) => row.code === code)!.id;
}

function grant(permission: string, type: string, id: string | null): Grant {
  return { permissions: [permission], scopes: [{ type, id }] };
}

function signIn(grants: Grant[], app: 'backoffice' | 'provider' | 'member' | null = null) {
  api.world.accounts.find((row) => row.username === 'provider.a')!.memberships = grants.map(
    (row) => ({ tenantCode: 'DEMO_A', ...row }),
  );
  api.signIn('provider.a', app);
}

async function list(query: Record<string, string> = {}, tenantId = tenant()): Promise<Result> {
  const url = new URL(base);
  for (const [key, value] of Object.entries(query)) url.searchParams.set(key, value);
  const response = await fetch(url, { headers: { 'X-Tenant-ID': tenantId } });
  return { status: response.status, body: (await response.json()) as Result['body'] };
}

function refused(result: Result) {
  expect(result.status).toBe(403);
  expect(result.body.code).toBe('PERMISSION_DENIED');
  expect(result.body.detail).toBe('audit.read');
  expect(result.body).not.toHaveProperty('items');
  expect(result.body).not.toHaveProperty('nextCursor');
}

it('keeps a tenant audit reader independent of clinical and member permissions', async () => {
  signIn([grant('audit.read', 'TENANT', null)], 'backoffice');
  const before = structuredClone(api.world.healthAccessEvents);
  const result = await list();
  expect(result.status).toBe(200);
  expect(result.body.items?.map((row) => row.id)).toEqual(
    [...before]
      .sort((a, b) => b.occurredAt.localeCompare(a.occurredAt) || b.id.localeCompare(a.id))
      .map((row) => row.id),
  );
  expect(api.world.healthAccessEvents).toEqual(before);
  expect(api.session!.account.memberships[0]!.permissions).toEqual(['audit.read']);
});

it('preserves standard staff access and refuses standard clinical, sponsor, provider, and member roles', async () => {
  api.signIn('admin.a', 'backoffice');
  expect((await list()).status).toBe(200);
  for (const [username, app] of [
    ['sponsor.hr', 'backoffice'],
    ['doctor.a', 'backoffice'],
    ['provider.a', 'provider'],
    ['member.a', 'member'],
  ] as const) {
    api.signIn(username, app);
    const result = await list();
    expect(result.status).toBe(403);
    expect(result.body).not.toHaveProperty('items');
  }
});

it('refuses separate scoped audit alternatives even with an unrelated tenant grant', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  for (const type of [
    'ORGANIZATION',
    'PERSON',
    'PROGRAM',
    'PROVIDER_LOCATION',
    'WORK_QUEUE',
    'UNKNOWN',
  ]) {
    signIn([grant('audit.read', type, personId), grant('health.case.read', 'TENANT', null)]);
    refused(await list({ personId }));
    refused(await list({ personId, cursor: 'bad-cursor', limit: 'invalid' }));
  }
  signIn([grant('health.case.read', 'TENANT', null)]);
  refused(await list());

  signIn([grant('audit.read', 'ORGANIZATION', personId)]);
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_B',
    ...grant('audit.read', 'TENANT', null),
  });
  refused(await list({ personId }));
});

it('ignores malformed tenant grants individually and accepts a valid separate alternative', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const malformed = [
    grant('audit.read', 'TENANT', nil),
    grant('audit.read', 'TENANT', personId),
    {
      permissions: ['audit.read'],
      scopes: [
        { type: 'TENANT', id: null },
        { type: 'ORGANIZATION', id: personId },
      ],
    },
  ];
  for (const bad of malformed) {
    signIn([bad]);
    refused(await list());
  }
  // The mock has no native representation for two scopes on one grant. Only
  // separate eligible grants are treated as independent alternatives.
  signIn([...malformed, grant('audit.read', 'TENANT', null)]);
  expect((await list()).status).toBe(200);
});

it('treats scope-free seed grants as tenant grants but does not borrow another permission', async () => {
  signIn([{ permissions: ['audit.read'] }], 'backoffice');
  expect((await list()).status).toBe(200);
  signIn([{ permissions: ['health.case.read'] }, grant('audit.read', 'ORGANIZATION', tenant())]);
  refused(await list());
});

it('uses the request app and current grant validity on each read', async () => {
  const audit = grant('audit.read', 'TENANT', null);
  signIn([audit], 'provider');
  refused(await list());
  api.session!.app = 'member';
  refused(await list());
  api.session!.app = null; // AppAny retains the eligible tenant grant.
  expect((await list()).status).toBe(200);
  api.session!.app = 'backoffice';
  expect((await list()).status).toBe(200);

  api.session!.account.memberships[0]!.validTo = new Date(Date.now() - 60_000).toISOString();
  refused(await list());
  api.session!.account.memberships[0]!.validTo = null;
  api.session!.account.memberships[0]!.validFrom = new Date(Date.now() + 60_000).toISOString();
  refused(await list());
  api.session!.account.memberships[0]!.validFrom = null;
  api.session!.account.memberships[0]!.validityEmpty = true;
  refused(await list());
  api.session!.account.memberships[0]!.validityEmpty = false;
  api.session!.account.memberships[0]!.membershipOnly = true;
  refused(await list());
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'TENANT', null) },
  ]; // The active membership remains after the audit grant is revoked.
  refused(await list());
});

it('keeps tenant and person narrowing after authority, including empty probes', async () => {
  signIn([grant('audit.read', 'TENANT', null)]);
  const before = structuredClone(api.world.healthAccessEvents);
  const selected = before[0]!;
  const foreign = { ...selected, id: api.world.nextId(), tenantId: tenant('DEMO_B') };
  api.world.healthAccessEvents.push(foreign);
  const page = await list({ personId: selected.personId! });
  expect(page.status).toBe(200);
  expect(page.body.items?.every((row) => row.personId === selected.personId)).toBe(true);
  expect(page.body.items?.some((row) => row.id === foreign.id)).toBe(false);
  expect(await list({ personId: api.world.nextId() })).toMatchObject({
    status: 200,
    body: { items: [], nextCursor: null },
  });
  expect((await list({ cursor: 'bad-cursor' })).status).toBe(400);
  expect(api.world.healthAccessEvents).toHaveLength(before.length + 1);
  signIn([grant('audit.read', 'ORGANIZATION', tenant())]);
  refused(await list({ personId: 'not-a-uuid', cursor: 'bad-cursor' }));
});
