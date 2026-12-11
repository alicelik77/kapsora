import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { createMockServer } from './node';
import { MONTHLY_ORDINARY_STATUSES } from '../batch-eligibility';

const { api, server } = createMockServer();
const base = 'http://mock.test/api/v1/admin/health-finance-policy/batch-eligibility';
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

const monthlyWriter = {
  supportedSchemaVersion: 2,
  supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1',
};
const source = {
  sourceId: 'LOCAL-PDF-1',
  title: 'Pilot document',
  revision: '1.9',
  sha256: 'a'.repeat(64),
  locator: 'p. 19',
  sourceRuleId: 'MED-BATCH-001',
  basis: 'PROJECT_BASELINE',
};

it('remaps provisional rule references and permits an explicit source-free replacement', async () => {
  const tenant = signIn('policy.author');
  const provisional = crypto.randomUUID();
  const rule = {
    ruleId: provisional,
    payerId: null,
    effectiveFrom: '2026-01-01',
    effectiveTo: null,
    grouping: 'NONE',
    carryOvers: [],
  };
  const body = {
    expectedHeadId: null,
    reasonCode: 'OPERATING_REQUIREMENT',
    rules: [rule],
    sourceEvidence: [{ ...source, ruleId: provisional }],
    supportedSourceEvidenceVersion: 1,
  };
  const created = await call('/schedules', tenant, { tag: '"none"', body });
  expect(created.status).toBe(201);
  const firstId = created.body['scheduleId'] as string;
  const first = (await call(`/schedules/${firstId}`, tenant)).body;
  const storedRule = (first['rules'] as { ruleId: string }[])[0]!.ruleId;
  expect(storedRule).not.toBe(provisional);
  expect(first).toMatchObject({
    sourceCoverage: 'REFERENCED',
    sourceEvidence: [{ sourceId: source.sourceId, ruleId: storedRule }],
  });
  signIn('policy.publisher');
  expect(
    (
      await call(`/schedules/${firstId}/publish`, tenant, {
        tag: '"none"',
        body: { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT' },
      })
    ).status,
  ).toBe(409);
  const published = await call(`/schedules/${firstId}/publish`, tenant, {
    tag: '"none"',
    body: {
      expectedHeadId: null,
      reasonCode: 'OPERATING_REQUIREMENT',
      supportedSourceEvidenceVersion: 1,
    },
  });
  expect(published.status).toBe(201);
  const headId = published.body['publicationId'] as string;
  signIn('policy.author');
  expect(
    (
      await call('/schedules', tenant, {
        tag: `"${headId}"`,
        body: { expectedHeadId: headId, reasonCode: 'OPERATING_REQUIREMENT', rules: [] },
      })
    ).status,
  ).toBe(409);
  const replacement = await call('/schedules', tenant, {
    tag: `"${headId}"`,
    body: {
      expectedHeadId: headId,
      reasonCode: 'OPERATING_REQUIREMENT',
      rules: [],
      supportedSourceEvidenceVersion: 1,
    },
  });
  expect(replacement.status).toBe(201);
  expect((await call(`/schedules/${replacement.body['scheduleId']}`, tenant)).body).toMatchObject({
    sourceEvidence: [],
    sourceCoverage: 'UNREFERENCED',
  });
});

function signIn(username: string) {
  api.signIn(username, 'backoffice')!.stepUpExpiresAt = new Date(Date.now() + 60_000).toISOString();
  return api.session!.activeTenantId!;
}
async function call(
  path: string,
  tenantId: string,
  options: { body?: object; tag?: string; key?: string } = {},
) {
  const headers: Record<string, string> = {
    'X-Kapsora-App': 'backoffice',
    'X-Tenant-ID': tenantId,
  };
  if (options.body) {
    headers['Content-Type'] = 'application/json';
    headers['X-CSRF-Token'] = api.session!.csrfToken;
    headers['Idempotency-Key'] = options.key ?? crypto.randomUUID();
    if (options.tag) headers['If-Match'] = options.tag;
  }
  const r = await fetch(`${base}${path}`, {
    method: options.body ? 'POST' : 'GET',
    headers,
    ...(options.body ? { body: JSON.stringify(options.body) } : {}),
  });
  return {
    status: r.status,
    tag: r.headers.get('ETag'),
    body: (await r.json()) as Record<string, unknown>,
  };
}

it('keeps the typed family separate and enforces author, publisher and activation acknowledgement', async () => {
  const tenant = signIn('policy.author');
  const head = await call('/head', tenant);
  expect(head.body).toMatchObject({ publicationId: null, active: false });
  const rule = {
    payerId: null,
    effectiveFrom: '2026-01-01',
    effectiveTo: null,
    grouping: 'NONE',
    carryOvers: [
      {
        sourceFrom: '2025-12-01',
        sourceTo: '2025-12-31',
        targetFrom: '2026-01-01',
        targetTo: '2026-01-31',
      },
    ],
  };
  const created = await call('/schedules', tenant, {
    tag: head.tag!,
    body: { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT', rules: [rule] },
  });
  expect(created.status).toBe(201);
  const scheduleId = created.body['scheduleId'];
  expect((await call(`/schedules/${scheduleId}`, tenant)).body).toMatchObject({
    authorId: api.session!.account.actorId,
    published: false,
    rules: [rule],
  });
  const selfPublish = await call(`/schedules/${scheduleId}/publish`, tenant, {
    tag: head.tag!,
    body: { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT' },
  });
  expect(selfPublish.status).toBe(403);
  signIn('policy.publisher');
  const published = await call(`/schedules/${scheduleId}/publish`, tenant, {
    tag: head.tag!,
    body: { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT' },
  });
  expect(published.status).toBe(201);
  const publicationId = published.body['publicationId'];
  const preview = await call('/activation/preview', tenant, {
    body: { expectedPublicationId: publicationId },
  });
  expect(preview.body).toMatchObject({
    ready: true,
    impactUnavailable: true,
    newGateAcknowledgementCode: 'enforce_batch_period_and_configured_grouping_v1',
  });
  const denied = await call('/activation', tenant, {
    tag: `"${publicationId}"`,
    body: {
      expectedPublicationId: publicationId,
      reviewFingerprint: preview.body['reviewFingerprint'],
      acknowledgementCode: 'legacy_parity',
      reasonCode: 'OPERATING_REQUIREMENT',
    },
  });
  expect(denied.status).toBe(422);
  const activated = await call('/activation', tenant, {
    tag: `"${publicationId}"`,
    body: {
      expectedPublicationId: publicationId,
      reviewFingerprint: preview.body['reviewFingerprint'],
      acknowledgementCode: 'enforce_batch_period_and_configured_grouping_v1',
      reasonCode: 'OPERATING_REQUIREMENT',
    },
  });
  expect(activated.status).toBe(201);
  expect((await call('/head', tenant)).body).toMatchObject({ active: true, publicationId });
});

it('keeps readers read-only and rejects stale or reused command context', async () => {
  const tenant = signIn('policy.reader');
  expect((await call('/head', tenant)).status).toBe(200);
  expect(
    (
      await call('/schedules', tenant, {
        tag: '"none"',
        body: { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT', rules: [] },
      })
    ).status,
  ).toBe(403);
  signIn('policy.author');
  const key = crypto.randomUUID();
  const body = { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT', rules: [] };
  const created = await call('/schedules', tenant, { tag: '"none"', key, body });
  expect(created.status).toBe(201);
  expect((await call('/schedules', tenant, { tag: '"none"', key, body })).body).toEqual(
    created.body,
  );
  expect(
    (
      await call('/schedules', tenant, {
        tag: '"none"',
        key,
        body: { ...body, reasonCode: 'CORRECT_CONFIGURATION' },
      })
    ).status,
  ).toBe(409);
  expect((await call('/schedules', tenant, { tag: '"wrong"', body })).status).toBe(409);
});

it('blocks unaware writers and publishers while preserving intentional removal and legacy replay', async () => {
  const tenant = signIn('policy.author');
  const legacyBody = { expectedHeadId: null, reasonCode: 'CORRECT_CONFIGURATION', rules: [] };
  const legacyKey = crypto.randomUUID();
  for (const capabilities of [
    {
      supportedSchemaVersion: 1,
      supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1',
    },
    { supportedSchemaVersion: 2 },
    { supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1' },
    { supportedSchemaVersion: 3 },
  ]) {
    expect(
      (
        await call('/schedules', tenant, {
          tag: '"none"',
          body: { ...legacyBody, ...capabilities },
        })
      ).status,
    ).toBe(422);
  }
  const legacyCreated = await call('/schedules', tenant, {
    tag: '"none"',
    key: legacyKey,
    body: legacyBody,
  });
  expect(legacyCreated.status).toBe(201);
  const body = {
    ...legacyBody,
    rules: [
      {
        payerId: null,
        effectiveFrom: '2026-01-01',
        effectiveTo: null,
        grouping: 'NONE',
        carryOvers: [],
        monthlyCountException: {
          definitionVersion: 'monthly-invoice-count-v1',
          dateBasis: 'INVOICE_DATE',
          cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY',
          populationGrouping: 'NONE',
          statuses: [...MONTHLY_ORDINARY_STATUSES],
          countMode: 'INVOICE_ROWS',
          populationTiming: 'COMMAND_SNAPSHOT',
          sourceRelation: 'PREVIOUS_CALENDAR_MONTH',
          memberMode: 'ALL_MEMBERS_SOURCE_MONTH',
          thresholdExclusive: 50,
          waive: 'BOTH',
        },
      },
    ],
  };
  expect((await call('/schedules', tenant, { tag: '"none"', body })).body).toMatchObject({
    code: 'BATCH_ELIGIBILITY_WRITER_UNSUPPORTED',
  });
  const created = await call('/schedules', tenant, {
    tag: '"none"',
    body: { ...body, ...monthlyWriter },
  });
  expect(created.status).toBe(201);
  signIn('policy.publisher');
  const publish = { expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT' };
  expect(
    (
      await call(`/schedules/${created.body['scheduleId']}/publish`, tenant, {
        tag: '"none"',
        body: publish,
      })
    ).status,
  ).toBe(409);
  const published = await call(`/schedules/${created.body['scheduleId']}/publish`, tenant, {
    tag: '"none"',
    body: { ...publish, ...monthlyWriter },
  });
  expect(published.status).toBe(201);
  const head = published.body['publicationId'];
  signIn('policy.author');
  expect(
    (
      await call('/schedules', tenant, {
        tag: '"none"',
        key: legacyKey,
        body: legacyBody,
      })
    ).body,
  ).toEqual(legacyCreated.body);
  expect(
    (
      await call('/schedules', tenant, {
        tag: '"none"',
        key: legacyKey,
        body: { ...legacyBody, ...monthlyWriter },
      })
    ).status,
  ).toBe(409);
  const removal = { ...legacyBody, expectedHeadId: head };
  expect((await call('/schedules', tenant, { tag: `"${head}"`, body: removal })).status).toBe(409);
  const removed = await call('/schedules', tenant, {
    tag: `"${head}"`,
    body: { ...removal, ...monthlyWriter },
  });
  expect(removed.status).toBe(201);
  signIn('policy.publisher');
  const removalPublish = { expectedHeadId: head, reasonCode: 'CORRECT_CONFIGURATION' };
  expect(
    (
      await call(`/schedules/${removed.body['scheduleId']}/publish`, tenant, {
        tag: `"${head}"`,
        body: removalPublish,
      })
    ).status,
  ).toBe(409);
  expect(
    (
      await call(`/schedules/${removed.body['scheduleId']}/publish`, tenant, {
        tag: `"${head}"`,
        body: { ...removalPublish, ...monthlyWriter },
      })
    ).status,
  ).toBe(201);
});
