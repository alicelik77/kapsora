import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

type Grant = { permissions: string[]; scopes?: { type: string; id: string | null }[] };
const grant = (permission: string, type: string, id: string | null): Grant => ({
  permissions: [permission],
  scopes: [{ type, id }],
});

function signIn(grants: Grant[], app: 'backoffice' | 'provider' | 'member' | null = null) {
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  account.memberships = grants.map((row) => ({ tenantCode: 'DEMO_A', ...row }));
  api.signIn('provider.a', app);
  return api.session!.activeTenantId!;
}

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

function fixture() {
  const aReport = api.world.medicalReports.find((row) => row.status === 'DRAFT')!;
  const aStay = api.world.inpatientStays[0]!;
  const providerA = aReport.issuingProviderOrganizationId!;
  const providerB = api.world.relationships.find(
    (row) =>
      row.tenantId === aReport.tenantId &&
      row.id !== providerA &&
      row.relationshipRole === 'PROVIDER',
  )!.id;
  const bReport = {
    ...aReport,
    id: api.world.nextId(),
    rootReportId: api.world.nextId(),
    issuingProviderOrganizationId: providerB,
    createdAt: new Date(Date.parse(aReport.createdAt) + 60_000).toISOString(),
  };
  const bStay = {
    ...aStay,
    id: api.world.nextId(),
    providerOrganizationId: providerB,
    admissionAt: new Date(Date.parse(aStay.admissionAt) + 60_000).toISOString(),
  };
  api.world.medicalReports.push(bReport);
  api.world.inpatientStays.push(bStay);
  return { aReport, bReport, aStay, bStay, providerA, providerB };
}

it('keeps all report and stay reads within the read grant before paging', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.case.manage', 'ORGANIZATION', f.providerB),
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerB),
    grant('health.medical_report.review', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  for (const path of [
    `/medical-reports/${f.bReport.id}`,
    `/medical-reports/${f.bReport.id}/usages`,
    `/inpatient-stays/${f.bStay.id}`,
    `/inpatient-stays/${f.bStay.id}/reconciliation`,
  ])
    expect((await call(path, tenant)).status).toBe(404);
  for (const path of [`/medical-reports?limit=1`, `/inpatient-stays?limit=1`]) {
    const result = await call(path, tenant);
    expect(result.status).toBe(200);
    expect((result.body['items'] as { id: string }[])[0]!.id).not.toBe(
      path.includes('medical') ? f.bReport.id : f.bStay.id,
    );
  }
  expect(
    (await call(`/medical-reports?providerOrganizationId=${f.providerB}`, tenant)).body['items'],
  ).toEqual([]);
  expect(
    (await call(`/inpatient-stays?providerOrganizationId=${f.providerB}`, tenant)).body['items'],
  ).toEqual([]);
});

it('uses manage and review scopes separately for report commands', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerA),
    grant('health.medical_report.review', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  const before = JSON.stringify(f.bReport);
  const commands: [string, string, object][] = [
    [`/medical-reports/${f.bReport.id}`, 'PATCH', {}],
    [`/medical-reports/${f.bReport.id}/services`, 'PUT', { items: [] }],
    ...['submit', 'start-review', 'approve', 'reject', 'cancel'].map(
      (op) => [`/medical-reports/${f.bReport.id}/${op}`, 'POST', {}] as [string, string, object],
    ),
  ];
  for (const [path, method, body] of commands) {
    expect((await call(path, tenant, method, body, { 'If-Match': '"1"' })).status).toBe(404);
  }
  expect(JSON.stringify(f.bReport)).toBe(before);
  const today = new Date().toISOString().slice(0, 10);
  const createBody = {
    personId: f.aReport.personId,
    reportType: f.aReport.reportType,
    issuedAt: today,
    validFrom: today,
    validTo: today,
    issuingProviderOrganizationId: f.providerB,
  };
  expect((await call('/medical-reports', tenant, 'POST', createBody)).status).toBe(403);
  const foreignCorrection = await call('/medical-reports', tenant, 'POST', {
    ...createBody,
    supersedesReportId: f.bReport.id,
  });
  expect(foreignCorrection.status).toBe(422);
  expect(foreignCorrection.body['code']).toBe('MEDICAL_REPORT_SUPERSEDES_INVALID');
  expect(
    (
      await call(`/medical-reports/${f.aReport.id}`, tenant, 'PATCH', createBody, {
        'If-Match': '"1"',
      })
    ).status,
  ).toBe(403);
});

it('uses manage scope for stay commands and both admission providers', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.manage', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  const before = JSON.stringify(f.bStay);
  const commands: [string, string, object][] = [
    [`/inpatient-stays/${f.bStay.id}/extensions`, 'POST', {}],
    [`/inpatient-stays/${f.bStay.id}/segments`, 'PUT', { items: [] }],
    [`/inpatient-stays/${f.bStay.id}/discharge`, 'POST', {}],
    [`/inpatient-stays/${f.bStay.id}/cancel`, 'POST', {}],
  ];
  for (const [path, method, body] of commands) {
    expect((await call(path, tenant, method, body, { 'If-Match': '"4"' })).status).toBe(404);
  }
  expect(JSON.stringify(f.bStay)).toBe(before);
  const admission = {
    caseId: f.aStay.caseId,
    providerOrganizationId: f.providerB,
    admissionAt: new Date().toISOString(),
    estimatedDays: 1,
  };
  expect((await call('/inpatient-stays', tenant, 'POST', admission)).status).toBe(403);
});

it('accepts only valid same-permission provider unions and tenant grants', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
    grant('health.case.read', 'PERSON', f.aReport.personId),
    grant('health.case.read', 'ORGANIZATION', 'bad-id'),
  ]);
  expect((await call(`/medical-reports/${f.bReport.id}`, tenant)).status).toBe(200);
  expect((await call(`/inpatient-stays/${f.bStay.id}`, tenant)).status).toBe(200);
  const nil = {
    ...f.aReport,
    id: api.world.nextId(),
    rootReportId: api.world.nextId(),
    issuingProviderOrganizationId: null,
  };
  api.world.medicalReports.push(nil);
  expect((await call(`/medical-reports/${nil.id}`, tenant)).status).toBe(404);
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'TENANT', null) },
    { tenantCode: 'DEMO_A', ...grant('health.case.manage', 'ORGANIZATION', f.providerA) },
  ];
  expect((await call(`/medical-reports/${nil.id}`, tenant)).status).toBe(200);
  expect((await call(`/inpatient-stays/${f.bStay.id}`, tenant)).status).toBe(200);
});

it('rejects missing, malformed, person-only, cross-app and cross-tenant read provenance', async () => {
  const f = fixture();
  const tenant = signIn([grant('health.case.read', 'PERSON', f.aReport.personId)]);
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).status).toBe(404);
  expect((await call(`/inpatient-stays/${f.aStay.id}`, tenant)).status).toBe(404);
  for (const bad of [null, '00000000-0000-0000-0000-000000000000', 'bad-id']) {
    api.session!.account.memberships = [
      { tenantCode: 'DEMO_A', ...grant('health.case.read', 'ORGANIZATION', bad) },
    ];
    expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).status).toBe(404);
  }
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'TENANT', f.providerA) },
  ];
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).status).toBe(404);
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'ORGANIZATION', f.providerA) },
  ];
  api.session!.app = 'backoffice';
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).status).toBe(403);
  api.session!.app = 'provider';
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).status).toBe(200);
  const otherTenant = api.world.tenants.find((row) => row.id !== tenant)!.id;
  expect((await call(`/medical-reports/${f.aReport.id}`, otherTenant)).status).toBe(403);
});

it('keeps command responses available to manage-only and review-only callers', async () => {
  const f = fixture();
  const tenant = signIn([grant('health.medical_report.manage', 'ORGANIZATION', f.providerA)]);
  const today = new Date().toISOString().slice(0, 10);
  const body = {
    personId: f.aReport.personId,
    reportType: f.aReport.reportType,
    issuedAt: today,
    validFrom: today,
    validTo: today,
    issuingProviderOrganizationId: f.providerA,
  };
  const created = await call('/medical-reports', tenant, 'POST', body);
  expect(created.status).toBe(201);
  expect(created.body['projection']).toBe('FINANCIAL');
  f.bReport.status = 'UNDER_REVIEW';
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.medical_report.review', 'ORGANIZATION', f.providerB) },
  ];
  const reviewed = await call(
    `/medical-reports/${f.bReport.id}/approve`,
    tenant,
    'POST',
    {},
    { 'If-Match': '"1"' },
  );
  expect(reviewed.status).toBe(200);
  expect(reviewed.body['projection']).toBe('FINANCIAL');
  expect(f.bReport.status).toBe('APPROVED');
});

it('checks correction source and destination providers without imposing chain equality', async () => {
  const f = fixture();
  f.aReport.status = 'APPROVED';
  const tenant = signIn([
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerA),
    grant('health.case.read', 'ORGANIZATION', f.providerB),
  ]);
  const correction = {
    supersedesReportId: f.aReport.id,
    issuingProviderOrganizationId: f.providerB,
  };
  expect((await call('/medical-reports', tenant, 'POST', correction)).status).toBe(403);
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.medical_report.manage', 'ORGANIZATION', f.providerB) },
  ];
  const foreignSource = await call('/medical-reports', tenant, 'POST', correction);
  expect(foreignSource.status).toBe(422);
  expect(foreignSource.body['code']).toBe('MEDICAL_REPORT_SUPERSEDES_INVALID');
  api.session!.account.memberships.push({
    tenantCode: 'DEMO_A',
    ...grant('health.medical_report.manage', 'ORGANIZATION', f.providerA),
  });
  const created = await call('/medical-reports', tenant, 'POST', correction);
  expect(created.status).toBe(201);
  expect(created.body['issuingProviderOrganizationId']).toBe(f.providerB);
  expect(created.body['supersedesReportId']).toBe(f.aReport.id);
});

it('does not borrow manage or clinical scope for a review decision', async () => {
  const f = fixture();
  f.bReport.status = 'UNDER_REVIEW';
  const tenant = signIn([
    grant('health.medical_report.review', 'ORGANIZATION', f.providerA),
    grant('health.medical_report.manage', 'ORGANIZATION', f.providerB),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  const before = JSON.stringify(f.bReport);
  for (const decision of ['approve', 'reject']) {
    expect(
      (
        await call(
          `/medical-reports/${f.bReport.id}/${decision}`,
          tenant,
          'POST',
          {},
          { 'If-Match': '"1"' },
        )
      ).status,
    ).toBe(404);
  }
  expect(JSON.stringify(f.bReport)).toBe(before);
});

it('requires stay manage scope over the parent case for admission and extension', async () => {
  const f = fixture();
  const parent = api.world.healthCases.find((row) => row.id === f.aStay.caseId)!;
  parent.providerOrganizationId = f.providerB;
  const tenant = signIn([grant('health.case.manage', 'ORGANIZATION', f.providerA)]);
  const admission = {
    caseId: parent.id,
    providerOrganizationId: f.providerA,
    admissionAt: new Date().toISOString(),
    estimatedDays: 1,
  };
  expect((await call('/inpatient-stays', tenant, 'POST', admission)).status).toBe(404);
  const before = JSON.stringify(f.aStay);
  expect(
    (
      await call(
        `/inpatient-stays/${f.aStay.id}/extensions`,
        tenant,
        'POST',
        { additionalDays: 1, reasonCode: 'NEED' },
        { 'If-Match': '"4"' },
      )
    ).status,
  ).toBe(404);
  expect(JSON.stringify(f.aStay)).toBe(before);
});

it('keeps clinical and sensitive projection grants on the actual provider', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.clinical.read', 'ORGANIZATION', f.providerB),
  ]);
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).body['projection']).toBe(
    'FINANCIAL',
  );
  expect((await call(`/inpatient-stays/${f.aStay.id}`, tenant)).body['projection']).toBe(
    'FINANCIAL',
  );
  const episode = api.world.healthCases.find((row) => row.id === f.aStay.caseId)!;
  episode.sensitivity = 'SENSITIVE';
  f.aReport.caseId = episode.id;
  api.session!.account.memberships = [
    { tenantCode: 'DEMO_A', ...grant('health.case.read', 'ORGANIZATION', f.providerA) },
    { tenantCode: 'DEMO_A', ...grant('health.clinical.read', 'ORGANIZATION', f.providerA) },
    { tenantCode: 'DEMO_A', ...grant('health.sensitive.read', 'ORGANIZATION', f.providerB) },
  ];
  const report = await call(`/medical-reports/${f.aReport.id}`, tenant);
  expect(report.status).toBe(200);
  expect(report.body['projection']).toBe('FINANCIAL');
  const stay = await call(`/inpatient-stays/${f.aStay.id}`, tenant);
  expect(stay.status).toBe(200);
  expect(stay.body['projection']).toBe('FINANCIAL');
});

it('allows tenant manage authority to create an unassigned report', async () => {
  const f = fixture();
  const tenant = signIn([grant('health.medical_report.manage', 'TENANT', null)]);
  const today = new Date().toISOString().slice(0, 10);
  const created = await call('/medical-reports', tenant, 'POST', {
    personId: f.aReport.personId,
    reportType: f.aReport.reportType,
    issuedAt: today,
    validFrom: today,
    validTo: today,
  });
  expect(created.status).toBe(201);
  expect(created.body['issuingProviderOrganizationId']).toBeNull();
  expect(created.body['projection']).toBe('FINANCIAL');
});

it('accepts exact bound PERSON clinical grants without lending them to another person', async () => {
  const f = fixture();
  const tenant = signIn([
    grant('health.case.read', 'ORGANIZATION', f.providerA),
    grant('health.clinical.read', 'PERSON', f.aReport.personId),
  ]);
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).body['projection']).toBe(
    'CLINICAL',
  );
  expect((await call(`/inpatient-stays/${f.aStay.id}`, tenant)).body['projection']).toBe(
    'CLINICAL',
  );
  api.session!.account.memberships.unshift({
    tenantCode: 'DEMO_A',
    ...grant('member.read', 'PERSON', api.world.nextId()),
  });
  expect((await call(`/medical-reports/${f.aReport.id}`, tenant)).body['projection']).toBe(
    'FINANCIAL',
  );
  expect((await call(`/inpatient-stays/${f.aStay.id}`, tenant)).body['projection']).toBe(
    'FINANCIAL',
  );
});
