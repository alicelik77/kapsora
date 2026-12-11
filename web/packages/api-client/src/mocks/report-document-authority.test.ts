import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1/documents';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function fixture() {
  const report = api.world.medicalReports.find((row) => row.status === 'DRAFT')!;
  const providerId = report.issuingProviderOrganizationId!;
  const source = api.world.documents.find((row) => row.ownerOrganizationId === providerId)!;
  const document = {
    ...source,
    id: api.world.nextId(),
    originalFilename: 'clinical-attachment.pdf',
    sha256: 'a'.repeat(64),
    scanStatus: 'CLEAN' as const,
    bucket: 'secure' as const,
    duplicateOfDocumentId: null,
    createdAt: new Date(Date.now() + 60_000).toISOString(),
  };
  api.world.documents.push(document);
  const link = {
    ...api.world.documentLinks[0]!,
    id: api.world.nextId(),
    documentId: document.id,
    aggregateType: 'MEDICAL_REPORT',
    aggregateId: report.id,
    documentTypeCode: 'MEDICAL_REPORT',
    requiredPermission: null,
  };
  api.world.documentLinks.push(link);
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  account.memberships = [
    {
      tenantCode: 'DEMO_A',
      permissions: [
        'document.read',
        'document.upload',
        'document.link',
        'health.case.read',
        'health.clinical.read',
        'health.medical_report.manage',
      ],
      scopes: [{ type: 'ORGANIZATION', id: providerId }],
    },
  ];
  api.signIn('provider.a', 'provider');
  const tenantId = api.session!.activeTenantId!;
  const headers = {
    'X-Tenant-ID': tenantId,
    'X-CSRF-Token': api.session!.csrfToken,
    'Idempotency-Key': crypto.randomUUID(),
    'Content-Type': 'application/json',
  };
  return { report, document, link, account, providerId, headers };
}

async function call(path: string, headers: Record<string, string>, method = 'GET', body?: object) {
  const response = await fetch(`${base}${path}`, {
    method,
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  return {
    status: response.status,
    body: (await response.json().catch(() => null)) as Record<string, unknown> | null,
  };
}

it('requires report case and clinical provenance for metadata and filters before paging', async () => {
  const f = fixture();
  const permitted = await call(`/${f.document.id}`, f.headers);
  expect(permitted.status).toBe(200);
  f.account.memberships[0]!.permissions = ['document.read'];
  expect((await call(`/${f.document.id}`, f.headers)).status).toBe(404);
  const page = await call('?limit=1', f.headers);
  expect(page.status).toBe(200);
  expect((page.body!['items'] as { id: string }[]).map((row) => row.id)).not.toContain(
    f.document.id,
  );
  expect(
    (await call(`?aggregateType=MEDICAL_REPORT&aggregateId=${f.report.id}`, f.headers)).body![
      'items'
    ],
  ).toEqual([]);
});

it('requires purpose for a sensitive report and omits it from a list without purpose', async () => {
  const f = fixture();
  const healthCase = api.world.healthCases.find((row) => row.tenantId === f.report.tenantId)!;
  healthCase.sensitivity = 'SENSITIVE';
  f.report.caseId = healthCase.id;
  f.account.memberships[0]!.permissions.push('health.sensitive.read');
  expect((await call(`/${f.document.id}`, f.headers)).status).toBe(428);
  expect(
    (await call(`?aggregateType=MEDICAL_REPORT&aggregateId=${f.report.id}`, f.headers)).body![
      'items'
    ],
  ).toEqual([]);
  expect(
    (await call(`/${f.document.id}`, { ...f.headers, 'X-Access-Purpose': 'TREATMENT' })).status,
  ).toBe(200);
  expect(
    (await call(`/${f.document.id}`, { ...f.headers, 'X-Access-Projection': 'FINANCIAL' })).status,
  ).toBe(404);
});

it('retains report protection after unlink and refuses edits once the report leaves DRAFT', async () => {
  const f = fixture();
  const removed = await call(`/${f.document.id}/links/${f.link.id}`, f.headers, 'DELETE');
  expect(removed.status).toBe(204);
  f.account.memberships[0]!.permissions = ['document.read'];
  expect((await call(`/${f.document.id}`, f.headers)).status).toBe(404);
  f.account.memberships[0]!.permissions = ['document.link', 'health.medical_report.manage'];
  f.report.status = 'SUBMITTED';
  const added = await call(`/${f.document.id}/links`, f.headers, 'POST', {
    aggregateType: 'MEDICAL_REPORT',
    aggregateId: f.report.id,
    documentTypeCode: 'MEDICAL_REPORT',
  });
  expect(added.status).toBe(409);
  expect(added.body!['code']).toBe('MEDICAL_REPORT_IMMUTABLE');
});

it('treats a protected digest candidate without disclosure as a fresh logical upload', async () => {
  const f = fixture();
  f.account.memberships[0]!.permissions = ['document.upload'];
  const before = api.world.documents.length;
  const reserved = await call('', f.headers, 'POST', {
    originalFilename: 'independent.pdf',
    contentType: 'application/pdf',
    byteSize: 100,
    ownerOrganizationId: f.providerId,
    sha256: f.document.sha256,
  });
  expect(reserved.status).toBe(201);
  expect((reserved.body!['document'] as { id: string }).id).not.toBe(f.document.id);
  expect(api.world.documents).toHaveLength(before + 1);
});

it('keeps a multi-report object hidden through an otherwise readable report projection', async () => {
  const f = fixture();
  const foreignProvider = api.world.relationships.find(
    (row) =>
      row.tenantId === f.report.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== f.providerId,
  )!.id;
  const foreignReport = {
    ...f.report,
    id: api.world.nextId(),
    rootReportId: api.world.nextId(),
    issuingProviderOrganizationId: foreignProvider,
  };
  api.world.medicalReports.push(foreignReport);
  api.world.documentLinks.push({
    ...f.link,
    id: api.world.nextId(),
    aggregateId: foreignReport.id,
  });
  expect((await call(`/${f.document.id}`, f.headers)).status).toBe(404);
  const page = await call(`?aggregateType=MEDICAL_REPORT&aggregateId=${f.report.id}`, f.headers);
  expect((page.body!['items'] as { id: string }[]).map((row) => row.id)).not.toContain(
    f.document.id,
  );
  const response = await fetch(`http://mock.test/api/v1/medical-reports/${f.report.id}`, {
    headers: f.headers,
  });
  expect(response.status).toBe(200);
  const report = (await response.json()) as {
    projection: string;
    documents: { objectId: string }[];
  };
  expect(report.projection).toBe('CLINICAL');
  expect(report.documents.map((row) => row.objectId)).not.toContain(f.document.id);
});
