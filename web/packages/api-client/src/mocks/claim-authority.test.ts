import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { claimPermissionScope } from './claim-handlers';
import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const base = 'http://mock.test/api/v1';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

type Grant = {
  permissions: string[];
  scopes?: { type: string; id: string | null }[];
  validTo?: string;
};
const grant = (permission: string, id: string): Grant => ({
  permissions: [permission],
  scopes: [{ type: 'ORGANIZATION', id }],
});
function signIn(grants: Grant[]) {
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  account.memberships = grants.map((item) => ({ tenantCode: 'DEMO_A', ...item }));
  api.signIn('provider.a', null);
  return api.session!.activeTenantId!;
}
async function call(
  path: string,
  tenantId: string,
  method = 'GET',
  body?: object,
  etag?: number,
  extra: Record<string, string> = {},
) {
  const headers: Record<string, string> = { 'X-Tenant-ID': tenantId, ...extra };
  if (method !== 'GET') {
    headers['X-CSRF-Token'] = api.session!.csrfToken;
    headers['Content-Type'] = 'application/json';
    headers['Idempotency-Key'] = crypto.randomUUID();
    if (etag) headers['If-Match'] = `"${etag}"`;
  }
  const response = await fetch(`${base}${path}`, {
    method,
    headers,
    ...(body ? { body: JSON.stringify(body) } : {}),
  });
  return { status: response.status, body: (await response.json()) as Record<string, unknown> };
}

it('keeps read, create and financial adjustment boundaries on their own grants', async () => {
  const a = api.world.claims.find((row) => row.status === 'APPROVED')!;
  const bProvider = api.world.relationships.find(
    (row) =>
      row.tenantId === a.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== a.providerOrganizationId,
  )!.id;
  const b = { ...a, id: api.world.nextId(), providerOrganizationId: bProvider };
  api.world.claims.push(b);
  const tenantId = signIn([
    grant('claim.read', a.providerOrganizationId),
    grant('claim.create', bProvider),
    grant('claim.financial.review', bProvider),
  ]);
  const page = await call('/claims?providerOrganizationId=' + bProvider, tenantId);
  expect(page.status).toBe(200);
  expect(page.body['items']).toEqual([]);
  for (const suffix of ['', '/versions', '/invoice-readiness', '/adjustments'])
    expect((await call(`/claims/${b.id}${suffix}`, tenantId)).status).toBe(404);
  expect((await call(`/claims/${b.id}/versions/1`, tenantId)).status).toBe(404);
  expect((await call(`/providers/${bProvider}/earnings`, tenantId)).status).toBe(403);
  const before = api.world.claimAdjustments.length;
  expect(
    (
      await call(`/claims/${a.id}/adjustments`, tenantId, 'POST', {
        adjustmentType: 'CUT',
        amount: '1',
        payerAmount: '1',
        memberAmount: '0',
        reasonCode: 'CONTRACT_TERMS',
      })
    ).status,
  ).toBe(404);
  expect(api.world.claimAdjustments).toHaveLength(before);
  expect((await call(`/claims/${a.id}`, tenantId)).status).toBe(200);
});

it('binds claim and version clinical reads to the stored provider or person', async () => {
  const claim = api.world.claims.find(
    (row) =>
      row.caseId !== null &&
      api.world.claimLines.some((line) =>
        api.world.claimVersions.some(
          (version) =>
            version.claimId === row.id && version.id === line.versionId && line.description,
        ),
      ),
  )!;
  const healthCase = api.world.healthCases.find((row) => row.id === claim.caseId)!;
  healthCase.sensitivity = 'STANDARD';
  const other = api.world.relationships.find(
    (row) =>
      row.tenantId === claim.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== claim.providerOrganizationId,
  )!.id;
  const versionPath = `/claims/${claim.id}/versions/${claim.currentVersionNo}`;
  const tenantId = signIn([
    grant('claim.read', claim.providerOrganizationId),
    grant('health.clinical.read', other),
    grant('health.sensitive.read', claim.providerOrganizationId),
  ]);
  for (const path of [`/claims/${claim.id}`, versionPath]) {
    const response = await call(path, tenantId);
    expect(response.status).toBe(200);
    expect(response.body['projection']).toBe('FINANCIAL');
    expect((response.body['lines'] as Record<string, unknown>[])[0]!).not.toHaveProperty(
      'description',
    );
  }
  const page = await call(`/claims?personId=${claim.personId}`, tenantId);
  expect(
    (page.body['items'] as Record<string, unknown>[]).find((row) => row['id'] === claim.id)![
      'projection'
    ],
  ).toBe('FINANCIAL');

  signIn([
    grant('claim.read', claim.providerOrganizationId),
    grant('health.clinical.read', claim.providerOrganizationId),
    grant('health.sensitive.read', other),
  ]);
  expect((await call(versionPath, tenantId)).body['projection']).toBe('CLINICAL');
  healthCase.sensitivity = 'SENSITIVE';
  expect(
    (
      await call(versionPath, tenantId, 'GET', undefined, undefined, {
        'X-Access-Purpose': 'TREATMENT',
      })
    ).body['projection'],
  ).toBe('FINANCIAL');
  signIn([
    grant('claim.read', claim.providerOrganizationId),
    { permissions: ['health.clinical.read'], scopes: [{ type: 'PERSON', id: claim.personId }] },
    { permissions: ['health.sensitive.read'], scopes: [{ type: 'PERSON', id: claim.personId }] },
  ]);
  const personBound = await call(versionPath, tenantId, 'GET', undefined, undefined, {
    'X-Access-Purpose': 'TREATMENT',
  });
  expect(personBound.body['projection']).toBe('CLINICAL');
  expect((personBound.body['lines'] as Record<string, unknown>[])[0]!).toHaveProperty(
    'description',
  );
});

it('uses the pending stage provider grant for each review command', async () => {
  const original = api.world.claims.find((row) => row.status === 'PENDING_MEDICAL')!;
  const providerA = original.providerOrganizationId;
  const bProvider = api.world.relationships.find(
    (row) =>
      row.tenantId === original.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== original.providerOrganizationId,
  )!.id;
  original.providerOrganizationId = bProvider;
  const version = api.world.claimVersions.find((row) => row.claimId === original.id)!;
  const line = api.world.claimLines.find((row) => row.versionId === version.id)!;
  const decision = {
    decisions: [
      {
        lineNo: line.lineNo,
        decision: 'APPROVED',
        approvedQuantity: line.quantity,
        approvedAmount: line.lineAmount,
        payerAmount: line.lineAmount,
        memberAmount: '0',
        reasonCode: 'WITHIN_TARIFF',
      },
    ],
  };
  const tenantId = signIn([
    grant('claim.medical.review', providerA),
    grant('claim.financial.review', bProvider),
  ]);
  const before = JSON.stringify({
    claim: original,
    versions: api.world.claimVersions,
    decisions: api.world.claimLineDecisions,
    allocations: api.world.claimLineAllocations,
  });
  for (const route of ['line-decisions', 'approve', 'reject', 'return']) {
    const body = route === 'line-decisions' ? decision : { reasonCode: 'DOCUMENT_MISSING' };
    expect(
      (await call(`/claims/${original.id}/${route}`, tenantId, 'POST', body, original.rowVersion))
        .status,
    ).toBe(404);
  }
  expect(
    JSON.stringify({
      claim: original,
      versions: api.world.claimVersions,
      decisions: api.world.claimLineDecisions,
      allocations: api.world.claimLineAllocations,
    }),
  ).toBe(before);

  const financial = api.world.claims.find((row) => row.status === 'PENDING_FINANCIAL')!;
  financial.providerOrganizationId = bProvider;
  const financialVersion = api.world.claimVersions.find((row) => row.claimId === financial.id)!;
  const financialLine = api.world.claimLines.find((row) => row.versionId === financialVersion.id)!;
  const financialDecision = {
    decisions: [
      {
        lineNo: financialLine.lineNo,
        decision: 'APPROVED',
        approvedQuantity: financialLine.quantity,
        approvedAmount: financialLine.lineAmount,
        payerAmount: financialLine.lineAmount,
        memberAmount: '0',
        reasonCode: 'WITHIN_TARIFF',
      },
    ],
  };
  signIn([grant('claim.medical.review', bProvider), grant('claim.financial.review', providerA)]);
  const financialBefore = JSON.stringify({
    claim: financial,
    versions: api.world.claimVersions,
    decisions: api.world.claimLineDecisions,
    allocations: api.world.claimLineAllocations,
  });
  for (const route of ['line-decisions', 'approve', 'reject', 'return']) {
    const body =
      route === 'line-decisions' ? financialDecision : { reasonCode: 'DOCUMENT_MISSING' };
    expect(
      (await call(`/claims/${financial.id}/${route}`, tenantId, 'POST', body, financial.rowVersion))
        .status,
    ).toBe(404);
  }
  expect(
    JSON.stringify({
      claim: financial,
      versions: api.world.claimVersions,
      decisions: api.world.claimLineDecisions,
      allocations: api.world.claimLineAllocations,
    }),
  ).toBe(financialBefore);
});

it('filters case sources with claim.create even when case read belongs to another provider', async () => {
  const source = api.world.healthCases.find((row) => row.caseType === 'OUTPATIENT')!;
  const other = api.world.relationships.find(
    (row) =>
      row.tenantId === source.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== source.providerOrganizationId,
  )!.id;
  const tenantId = signIn([
    grant('claim.create', other),
    grant('health.case.read', source.providerOrganizationId!),
  ]);
  expect((await call(`/claims/case-sources/${source.id}`, tenantId)).status).toBe(404);
  const before = api.world.claims.length;
  expect(
    (
      await call(
        `/claims/case-sources/${source.id}`,
        tenantId,
        'POST',
        { lines: [] },
        source.rowVersion,
      )
    ).status,
  ).toBe(404);
  expect(api.world.claims).toHaveLength(before);
  const page = await call('/claims/case-sources', tenantId);
  expect(page.status).toBe(200);
  expect((page.body['items'] as { caseId: string }[]).some((row) => row.caseId === source.id)).toBe(
    false,
  );
});

it('uses financial authority for AUTO when medical is outside the provider', async () => {
  const claim = api.world.claims.find((row) => row.status === 'PENDING_FINANCIAL')!;
  const other = api.world.relationships.find(
    (row) =>
      row.tenantId === claim.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== claim.providerOrganizationId,
  )!.id;
  claim.status = 'AUTO_ADJUDICATED';
  const tenantId = signIn([
    grant('claim.medical.review', other),
    grant('claim.financial.review', claim.providerOrganizationId),
  ]);
  const version = api.world.claimVersions.find((row) => row.claimId === claim.id)!;
  const lineIds = api.world.claimLines
    .filter((row) => row.versionId === version.id)
    .map((row) => row.id);
  expect(
    (
      await call(
        `/claims/${claim.id}/reject`,
        tenantId,
        'POST',
        { reasonCode: 'DOCUMENT_MISSING', reviewComment: 'Financial review' },
        claim.rowVersion,
      )
    ).status,
  ).toBe(200);
  expect(
    api.world.claimLineDecisions.filter((row) => lineIds.includes(row.lineId)).at(-1)?.stage,
  ).toBe('FINANCIAL');
  expect(claim.reviewCommentFinancial).toBe('Financial review');
});

it('gives medical priority for AUTO when both stage grants cover the provider', async () => {
  const claim = api.world.claims.find((row) => row.status === 'PENDING_FINANCIAL')!;
  claim.status = 'AUTO_ADJUDICATED';
  const tenantId = signIn([
    grant('claim.medical.review', claim.providerOrganizationId),
    grant('claim.financial.review', claim.providerOrganizationId),
  ]);
  const version = api.world.claimVersions.find((row) => row.claimId === claim.id)!;
  const lineIds = api.world.claimLines
    .filter((row) => row.versionId === version.id)
    .map((row) => row.id);
  expect(
    (
      await call(
        `/claims/${claim.id}/reject`,
        tenantId,
        'POST',
        { reasonCode: 'DOCUMENT_MISSING', reviewComment: 'Medical review' },
        claim.rowVersion,
      )
    ).status,
  ).toBe(200);
  expect(
    api.world.claimLineDecisions.filter((row) => lineIds.includes(row.lineId)).at(-1)?.stage,
  ).toBe('MEDICAL');
  expect(claim.reviewCommentMedical).toBe('Medical review');
});

it('allows a create-only caller to edit its draft without claim.read', async () => {
  const draft = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const other = api.world.relationships.find(
    (row) =>
      row.tenantId === draft.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== draft.providerOrganizationId,
  )!.id;
  const tenantId = signIn([
    grant('claim.create', draft.providerOrganizationId),
    grant('health.clinical.read', other),
  ]);
  expect((await call(`/claims/${draft.id}`, tenantId)).status).toBe(403);
  const patched = await call(
    `/claims/${draft.id}`,
    tenantId,
    'PATCH',
    {
      serviceDateFrom: draft.serviceDateFrom,
      serviceDateTo: draft.serviceDateTo,
      channel: draft.channel,
    },
    draft.rowVersion,
  );
  expect(patched.status).toBe(200);
  expect(patched.body['projection']).toBe('FINANCIAL');
  expect(draft.rowVersion).toBeGreaterThan(1);
});

it('allows a submit-only caller to submit its draft without claim.read or create', async () => {
  const draft = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const tenantId = signIn([grant('claim.submit', draft.providerOrganizationId)]);
  expect((await call(`/claims/${draft.id}`, tenantId)).status).toBe(403);
  expect(
    (await call(`/claims/${draft.id}/submit`, tenantId, 'POST', {}, draft.rowVersion)).status,
  ).toBe(200);
  expect(draft.status).not.toBe('DRAFT');
});

it('allows a cancel-only caller to cancel its draft without claim.read', async () => {
  const draft = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const tenantId = signIn([grant('claim.cancel', draft.providerOrganizationId)]);
  expect((await call(`/claims/${draft.id}`, tenantId)).status).toBe(403);
  expect(
    (
      await call(
        `/claims/${draft.id}/cancel`,
        tenantId,
        'POST',
        { reasonCode: 'ENTERED_IN_ERROR' },
        draft.rowVersion,
      )
    ).status,
  ).toBe(200);
  expect(draft.status).toBe('CANCELLED');
});

it('accepts valid grants beside malformed grants without borrowing other permissions', () => {
  const claim = api.world.claims[0]!;
  const tenantId = signIn([
    grant('claim.read', claim.providerOrganizationId),
    { permissions: ['claim.read'], scopes: [{ type: 'TENANT', id: claim.providerOrganizationId }] },
    { permissions: ['claim.create'], scopes: [{ type: 'PERSON', id: claim.personId }] },
  ]);
  expect(claimPermissionScope(api, api.session!, tenantId, 'claim.read')).toEqual([
    claim.providerOrganizationId,
  ]);
  expect(claimPermissionScope(api, api.session!, tenantId, 'claim.create')).toEqual([]);
});

it('unions valid organizations for one permission while ignoring expired and cross-app grants', () => {
  const claim = api.world.claims[0]!;
  const other = api.world.relationships.find(
    (row) =>
      row.tenantId === claim.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== claim.providerOrganizationId,
  )!.id;
  const tenantId = signIn([
    grant('claim.read', claim.providerOrganizationId),
    grant('claim.read', other),
    {
      permissions: ['claim.read'],
      scopes: [{ type: 'ORGANIZATION', id: crypto.randomUUID() }],
      validTo: '2020-01-01T00:00:00Z',
    },
    { permissions: ['claim.read'], scopes: [{ type: 'PERSON', id: claim.personId }] },
  ]);
  api.session!.app = 'provider';
  expect(new Set(claimPermissionScope(api, api.session!, tenantId, 'claim.read'))).toEqual(
    new Set([claim.providerOrganizationId, other]),
  );
});

it('requires purpose before sensitive creation and honors explicit financial and clinical projections', async () => {
  const seed = api.world.claims.find((row) => row.domainCode === 'HEALTH' && row.caseId !== null)!;
  const healthCase = api.world.healthCases.find((row) => row.id === seed.caseId)!;
  healthCase.sensitivity = 'SENSITIVE';
  const version = api.world.claimVersions.find(
    (row) => row.claimId === seed.id && row.versionNo === seed.currentVersionNo,
  )!;
  const line = api.world.claimLines.find((row) => row.versionId === version.id)!;
  const body = {
    personId: seed.personId,
    programId: seed.programId,
    enrollmentId: seed.enrollmentId,
    providerOrganizationId: seed.providerOrganizationId,
    caseId: seed.caseId,
    serviceDateFrom: seed.serviceDateFrom,
    serviceDateTo: seed.serviceDateTo,
    lines: [
      {
        lineNo: 1,
        serviceDefinitionId: line.serviceDefinitionId,
        unitType: line.unitType,
        quantity: line.quantity,
        lineAmount: line.lineAmount,
        description: 'Sensitive service',
      },
    ],
  };
  const tenantId = signIn([
    grant('claim.create', seed.providerOrganizationId),
    grant('health.clinical.read', seed.providerOrganizationId),
    grant('health.sensitive.read', seed.providerOrganizationId),
  ]);
  const counts = [
    api.world.claims.length,
    api.world.claimVersions.length,
    api.world.claimLines.length,
  ];
  const invalid = await call('/claims', tenantId, 'POST', body, undefined, {
    'X-Access-Projection': 'CLINICAL',
  });
  expect(invalid.status).toBe(400);
  expect([
    api.world.claims.length,
    api.world.claimVersions.length,
    api.world.claimLines.length,
  ]).toEqual(counts);
  const denied = await call('/claims', tenantId, 'POST', body);
  expect(denied.status).toBe(428);
  expect(denied.body['code']).toBe('ACCESS_PURPOSE_REQUIRED');
  expect([
    api.world.claims.length,
    api.world.claimVersions.length,
    api.world.claimLines.length,
  ]).toEqual(counts);
  const financial = await call('/claims', tenantId, 'POST', body, undefined, {
    'X-Access-Projection': 'FINANCIAL',
  });
  expect(financial.status).toBe(201);
  expect(financial.body['projection']).toBe('FINANCIAL');
  expect((financial.body['lines'] as Record<string, unknown>[])[0]!['description']).toBeUndefined();
  const clinical = await call('/claims', tenantId, 'POST', body, undefined, {
    'X-Access-Purpose': 'TREATMENT',
  });
  expect(clinical.status).toBe(201);
  expect(clinical.body['projection']).toBe('CLINICAL');
  expect((clinical.body['lines'] as Record<string, unknown>[])[0]!['description']).toBe(
    'Sensitive service',
  );
  const otherProvider = api.world.relationships.find(
    (row) =>
      row.tenantId === seed.tenantId &&
      row.relationshipRole === 'PROVIDER' &&
      row.id !== seed.providerOrganizationId,
  )!.id;
  signIn([
    grant('claim.create', seed.providerOrganizationId),
    grant('health.clinical.read', otherProvider),
    grant('health.sensitive.read', otherProvider),
  ]);
  const narrowed = await call('/claims', tenantId, 'POST', body, undefined, {
    'X-Access-Purpose': 'TREATMENT',
  });
  expect(narrowed.status).toBe(201);
  expect(narrowed.body['projection']).toBe('FINANCIAL');
  signIn([
    grant('claim.create', seed.providerOrganizationId),
    { permissions: ['health.clinical.read'], scopes: [{ type: 'PERSON', id: seed.personId }] },
    { permissions: ['health.sensitive.read'], scopes: [{ type: 'PERSON', id: seed.personId }] },
  ]);
  const personBound = await call('/claims', tenantId, 'POST', body, undefined, {
    'X-Access-Purpose': 'TREATMENT',
  });
  expect(personBound.status).toBe(201);
  expect(personBound.body['projection']).toBe('CLINICAL');
});

it('honors explicit access headers on submit while retaining financial fallback', async () => {
  const draft = api.world.claims.find((row) => row.status === 'DRAFT' && row.caseId !== null)!;
  api.world.healthCases.find((row) => row.id === draft.caseId)!.sensitivity = 'SENSITIVE';
  const tenantId = signIn([
    grant('claim.submit', draft.providerOrganizationId),
    grant('health.clinical.read', draft.providerOrganizationId),
    grant('health.sensitive.read', draft.providerOrganizationId),
  ]);
  const result = await call(`/claims/${draft.id}/submit`, tenantId, 'POST', {}, draft.rowVersion, {
    'X-Access-Purpose': 'TREATMENT',
  });
  expect(result.status).toBe(200);
  expect(result.body['projection']).toBe('CLINICAL');
  const second = api.world.claims.find((row) => row.status === 'DRAFT' && row.id !== draft.id);
  if (second && second.caseId) {
    api.world.healthCases.find((row) => row.id === second.caseId)!.sensitivity = 'SENSITIVE';
    const fallback = await call(
      `/claims/${second.id}/submit`,
      tenantId,
      'POST',
      {},
      second.rowVersion,
    );
    expect(fallback.status).toBe(200);
    expect(fallback.body['projection']).toBe('FINANCIAL');
  }
});

it('honors explicit financial projection on sensitive line decisions', async () => {
  const claim = api.world.claims.find(
    (row) => row.status === 'PENDING_MEDICAL' && row.caseId !== null,
  )!;
  api.world.healthCases.find((row) => row.id === claim.caseId)!.sensitivity = 'SENSITIVE';
  const version = api.world.claimVersions.find((row) => row.claimId === claim.id)!;
  const line = api.world.claimLines.find((row) => row.versionId === version.id)!;
  const tenantId = signIn([
    grant('claim.medical.review', claim.providerOrganizationId),
    grant('health.clinical.read', claim.providerOrganizationId),
    grant('health.sensitive.read', claim.providerOrganizationId),
  ]);
  const body = {
    decisions: [
      {
        lineNo: line.lineNo,
        decision: 'APPROVED',
        approvedQuantity: line.quantity,
        approvedAmount: line.lineAmount,
        payerAmount: line.lineAmount,
        memberAmount: '0',
        reasonCode: 'WITHIN_TARIFF',
      },
    ],
  };
  const result = await call(
    `/claims/${claim.id}/line-decisions`,
    tenantId,
    'POST',
    body,
    claim.rowVersion,
    { 'X-Access-Projection': 'FINANCIAL' },
  );
  expect(result.status).toBe(200);
  expect(result.body['projection']).toBe('FINANCIAL');
  expect((result.body['lines'] as Record<string, unknown>[])[0]!['description']).toBeUndefined();
});

it('rejects invalid access headers before submit or decision effects', async () => {
  const draft = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const pending = api.world.claims.find((row) => row.status === 'PENDING_MEDICAL')!;
  const tenantId = signIn([
    grant('claim.submit', draft.providerOrganizationId),
    grant('claim.medical.review', pending.providerOrganizationId),
  ]);
  const decisionsBefore = api.world.claimLineDecisions.length;
  expect(
    (
      await call(`/claims/${draft.id}/submit`, tenantId, 'POST', {}, draft.rowVersion, {
        'X-Access-Projection': 'CLINICAL',
      })
    ).status,
  ).toBe(400);
  expect(draft.status).toBe('DRAFT');
  expect(
    (
      await call(
        `/claims/${pending.id}/line-decisions`,
        tenantId,
        'POST',
        { decisions: [] },
        pending.rowVersion,
        { 'X-Access-Projection': 'CLINICAL' },
      )
    ).status,
  ).toBe(400);
  expect(pending.status).toBe('PENDING_MEDICAL');
  expect(api.world.claimLineDecisions).toHaveLength(decisionsBefore);
});
