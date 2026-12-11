import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import type { StoredMedicalReport } from './data';
import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/medical-reports';
const purpose = { 'X-Access-Purpose': 'MEDICAL_REVIEW' };

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

type Grant = { permissions: string[]; scopes?: { type: string; id: string | null }[] };
type Page = {
  items: { id: string; projection: string; reportType?: string }[];
  nextCursor: string | null;
};

function tenant(): string {
  return api.world.tenants.find((row) => row.code === 'DEMO_A')!.id;
}

function signIn(username: string, grants?: Grant[], app: 'backoffice' | 'provider' | null = null) {
  if (grants) {
    api.world.accounts.find((row) => row.username === username)!.memberships = grants.map(
      (row) => ({
        tenantCode: 'DEMO_A',
        ...row,
      }),
    );
  }
  api.signIn(username, app);
}

function grant(permission: string, type: string, id: string | null): Grant {
  return { permissions: [permission], scopes: [{ type, id }] };
}

async function list(
  query: Record<string, string> = {},
  headers: Record<string, string> = {},
): Promise<{ status: number; body: Page & { code?: string } }> {
  const url = new URL(base);
  for (const [key, value] of Object.entries(query)) url.searchParams.set(key, value);
  const response = await fetch(url, { headers: { 'X-Tenant-ID': tenant(), ...headers } });
  return { status: response.status, body: (await response.json()) as Page & { code?: string } };
}

function fixture() {
  const source = api.world.medicalReports.find((row) => row.status === 'DRAFT')!;
  const providerA = source.issuingProviderOrganizationId!;
  const providerB = api.world.relationships.find(
    (row) =>
      row.tenantId === source.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== providerA,
  )!.id;
  const sensitiveCase = api.world.healthCases.find(
    (row) => row.tenantId === source.tenantId && row.sensitivity === 'SENSITIVE',
  )!;
  const add = (
    idTail: number,
    type: string,
    provider: string | null = providerA,
    caseId: string | null = null,
    createdAt = '2026-01-01T00:00:00.000Z',
  ): StoredMedicalReport => {
    const id = `00000000-0000-0000-0000-${String(idTail).padStart(12, '0')}`;
    const row: StoredMedicalReport = {
      ...source,
      id,
      rootReportId: id,
      reportType: type,
      personId: caseId === sensitiveCase.id ? sensitiveCase.personId : source.personId,
      caseId,
      issuingProviderOrganizationId: provider,
      createdAt,
    };
    api.world.medicalReports.push(row);
    return row;
  };
  return { source, providerA, providerB, sensitiveCase, add };
}

it('keeps sponsor ordinary financial lists but gives no type-dependent membership or audit', async () => {
  const f = fixture();
  signIn('sponsor.hr');
  const before = api.world.healthAccessEvents.length;
  const ordinary = await list({ personId: f.source.personId });
  expect(ordinary.status).toBe(200);
  expect(ordinary.body.items.some((row) => row.id === f.source.id)).toBe(true);
  expect(ordinary.body.items.every((row) => row.projection === 'FINANCIAL')).toBe(true);
  for (const reportType of [f.source.reportType, 'OTHER', 'UNKNOWN']) {
    const filtered = await list({ personId: f.source.personId, reportType });
    expect(filtered).toMatchObject({ status: 200, body: { items: [], nextCursor: null } });
  }
  expect(api.world.healthAccessEvents).toHaveLength(before);
  const emptyFilter = await list({ personId: f.source.personId, reportType: '   ' });
  expect(emptyFilter.body).toEqual(ordinary.body);
});

it('requires the report provider clinical grant and keeps the base case-read boundary', async () => {
  const f = fixture();
  const own = f.add(1, 'OWN');
  const other = f.add(2, 'OWN', f.providerB);
  signIn('provider.a', [
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.clinical.read', 'ORGANIZATION', f.providerA),
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerB),
  ]);
  let result = await list({ reportType: 'OWN' });
  expect(result.body.items.map((row) => row.id)).toEqual([own.id]);
  expect(result.body.items[0]).toMatchObject({ projection: 'CLINICAL', reportType: 'OWN' });
  expect(await list({ reportType: 'OWN', providerOrganizationId: f.providerB })).toMatchObject({
    status: 200,
    body: { items: [], nextCursor: null },
  });
  expect(
    api.world.healthAccessEvents
      .filter((event) => event.accessType === 'SEARCH')
      .map((event) => event.resourceId),
  ).toEqual([own.id]);

  // The broader base grant cannot substitute for a clinical grant on B.
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.case.read', 'ORGANIZATION', f.providerB),
  });
  result = await list({ reportType: 'OWN' });
  expect(result.body.items.map((row) => row.id)).toEqual([own.id]);
  expect(result.body.items).not.toContainEqual(expect.objectContaining({ id: other.id }));
});

it('uses separate clinical and sensitive provenance plus purpose for each sensitive row', async () => {
  const f = fixture();
  const eventCount = api.world.healthAccessEvents.length;
  const standard = f.add(1, 'MIXED');
  const sensitiveA = f.add(2, 'MIXED', f.providerA, f.sensitiveCase.id);
  const sensitiveB = f.add(3, 'MIXED', f.providerB, f.sensitiveCase.id);
  signIn('provider.a', [
    grant('health.case.read', 'TENANT', null),
    grant('health.clinical.read', 'ORGANIZATION', f.providerA),
    grant('health.sensitive.read', 'ORGANIZATION', f.providerB),
  ]);
  for (const headers of [{}, purpose]) {
    const result = await list({ reportType: 'MIXED' }, headers);
    expect(result.body.items.map((row) => row.id)).toEqual([standard.id]);
    expect(result.body.items).not.toContainEqual(expect.objectContaining({ id: sensitiveA.id }));
    expect(result.body.items).not.toContainEqual(expect.objectContaining({ id: sensitiveB.id }));
  }
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.sensitive.read', 'ORGANIZATION', f.providerA),
  });
  const missingPurpose = await list({ reportType: 'MIXED' });
  expect(missingPurpose.body.items.map((row) => row.id)).toEqual([standard.id]);
  const allowed = await list({ reportType: 'MIXED' }, purpose);
  expect(allowed.body.items.map((row) => row.id)).toEqual([sensitiveA.id, standard.id]);
  expect(allowed.body.items.every((row) => row.projection === 'CLINICAL')).toBe(true);
  const newEvents = api.world.healthAccessEvents.slice(eventCount);
  expect(newEvents.some((event) => event.resourceId === sensitiveB.id)).toBe(false);
  expect(newEvents.some((event) => event.outcome === 'DENIED')).toBe(false);
});

it('FinancialOnly and invalid access headers are independent of candidate type', async () => {
  const f = fixture();
  signIn('doctor.a');
  for (const reportType of [f.source.reportType, 'UNKNOWN']) {
    expect(await list({ reportType }, { 'X-Access-Projection': 'FINANCIAL' })).toMatchObject({
      status: 200,
      body: { items: [], nextCursor: null },
    });
    expect((await list({ reportType }, { 'X-Access-Purpose': 'UNKNOWN' })).status).toBe(422);
    expect((await list({ reportType }, { 'X-Access-Projection': 'CLINICAL' })).status).toBe(400);
  }
  expect(api.world.healthAccessEvents.filter((event) => event.accessType === 'SEARCH')).toEqual([]);
});

it('binds PERSON clinical grants to the exact person and still requires base read access', async () => {
  const f = fixture();
  const own = f.add(1, 'PERSON', null);
  const other = f.add(2, 'PERSON', null);
  other.personId = api.world.nextId();
  signIn('provider.a', [
    grant('health.case.read', 'TENANT', null),
    grant('health.clinical.read', 'PERSON', own.personId),
  ]);
  expect((await list({ reportType: 'PERSON' })).body.items.map((row) => row.id)).toEqual([own.id]);
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'PERSON', own.personId) },
    { tenantCode: 'DEMO_A', ...grant('health.clinical.read', 'PERSON', own.personId) },
  ];
  expect(await list({ reportType: 'PERSON' })).toMatchObject({
    status: 200,
    body: { items: [], nextCursor: null },
  });
});

it('ignores wrong, malformed and unrelated clinical provenance', async () => {
  const f = fixture();
  const own = f.add(1, 'PROVENANCE');
  signIn('provider.a', [
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', 'bad-id'),
    grant('health.clinical.read', 'ORGANIZATION', '00000000-0000-0000-0000-000000000000'),
    grant('health.clinical.read', 'TENANT', f.providerA),
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerA),
  ]);
  expect((await list({ reportType: 'PROVENANCE' })).body.items).toEqual([]);
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.clinical.read', 'ORGANIZATION', f.providerA),
  });
  expect((await list({ reportType: 'PROVENANCE' })).body.items.map((row) => row.id)).toEqual([
    own.id,
  ]);
});

it('filters before paging, emits SEARCH only for returned rows, and ignores hidden type changes', async () => {
  const f = fixture();
  api.world.medicalReports = [];
  const time = '2026-10-01T00:00:00.000Z';
  const visible = [
    f.add(2, 'PAGE', f.providerA, null, time),
    f.add(4, 'PAGE', f.providerA, null, time),
    f.add(6, 'PAGE', f.providerA, null, time),
  ];
  const hidden = [
    f.add(3, 'PAGE', f.providerB, null, time),
    f.add(5, 'PAGE', f.providerB, null, time),
    f.add(7, 'PAGE', f.providerB, null, time),
  ];
  signIn('provider.a', [
    grant('health.case.read', 'TENANT', null),
    grant('health.clinical.read', 'ORGANIZATION', f.providerA),
  ]);
  const traverse = async () => {
    const pages: { ids: string[]; cursor: string | null; status: number }[] = [];
    let cursor: string | null = null;
    do {
      const result = await list({ reportType: 'PAGE', limit: '1', ...(cursor ? { cursor } : {}) });
      pages.push({
        ids: result.body.items.map((row) => row.id),
        cursor: result.body.nextCursor,
        status: result.status,
      });
      cursor = result.body.nextCursor;
    } while (cursor !== null);
    return pages;
  };
  const before = JSON.stringify({
    reports: api.world.medicalReports,
    usages: api.world.medicalReportUsages,
    links: api.world.documentLinks,
  });
  const first = await traverse();
  expect(first.map((page) => page.ids[0])).toEqual([...visible].reverse().map((row) => row.id));
  expect(first.map((page) => page.status)).toEqual([200, 200, 200]);
  expect(first[0]!.cursor).toBeTruthy();
  expect(first.at(-1)!.cursor).toBeNull();
  expect(
    api.world.healthAccessEvents
      .filter((event) => event.accessType === 'SEARCH')
      .map((event) => event.resourceId),
  ).toEqual([...visible].reverse().map((row) => row.id));
  api.world.healthAccessEvents = [];
  for (const row of hidden) row.reportType = 'CHANGED';
  const second = await traverse();
  expect(second).toEqual(first);
  expect(
    api.world.healthAccessEvents
      .filter((event) => event.accessType === 'SEARCH')
      .map((event) => event.resourceId),
  ).toEqual([...visible].reverse().map((row) => row.id));
  expect(
    api.world.healthAccessEvents.some((event) => hidden.some((row) => row.id === event.resourceId)),
  ).toBe(false);
  expect(await list({ reportType: 'CHANGED', limit: '1' })).toMatchObject({
    status: 200,
    body: { items: [], nextCursor: null },
  });
  expect(
    JSON.stringify({
      reports: api.world.medicalReports.map((row) => ({ ...row, reportType: 'PAGE' })),
      usages: api.world.medicalReportUsages,
      links: api.world.documentLinks,
    }),
  ).toBe(before);
});

it('keeps a hidden sensitive row out of person and root probes and their page boundary', async () => {
  const f = fixture();
  api.world.medicalReports = [];
  const time = '2026-10-01T00:00:00.000Z';
  const first = f.add(1, 'ROOT', f.providerA, null, time);
  const second = f.add(2, 'ROOT', f.providerA, null, time);
  const hidden = f.add(3, 'ROOT', f.providerA, f.sensitiveCase.id, time);
  for (const row of [first, second, hidden]) {
    row.personId = f.sensitiveCase.personId;
    row.rootReportId = first.id;
  }
  signIn('provider.a', [
    grant('health.case.read', 'TENANT', null),
    grant('health.clinical.read', 'ORGANIZATION', f.providerA),
  ]);
  const query = {
    reportType: 'ROOT',
    rootReportId: first.id,
    personId: first.personId,
    limit: '1',
  };
  const page = await list(query, purpose);
  expect(page.body.items.map((row) => row.id)).toEqual([second.id]);
  expect(page.body.nextCursor).toBeTruthy();
  const next = await list({ ...query, cursor: page.body.nextCursor! }, purpose);
  expect(next.body.items.map((row) => row.id)).toEqual([first.id]);
  expect(next.body.nextCursor).toBeNull();
  expect(
    api.world.healthAccessEvents
      .filter((event) => event.accessType === 'SEARCH')
      .map((event) => event.resourceId),
  ).toEqual([second.id, first.id]);
  hidden.reportType = 'CHANGED';
  api.world.healthAccessEvents = [];
  expect(await list(query, purpose)).toEqual(page);
  expect(await list({ ...query, cursor: page.body.nextCursor! }, purpose)).toEqual(next);
  expect(await list({ ...query, reportType: 'CHANGED' }, purpose)).toMatchObject({
    status: 200,
    body: { items: [], nextCursor: null },
  });
  expect(api.world.healthAccessEvents.some((event) => event.resourceId === hidden.id)).toBe(false);
});
