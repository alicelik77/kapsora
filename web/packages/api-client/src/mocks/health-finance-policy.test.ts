import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { createMockServer } from './node';

const { api, server } = createMockServer();
const base = 'http://mock.test/api/v1/admin/health-finance-policy';
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function signIn(username: string) {
  api.signIn(username, 'backoffice')!.stepUpExpiresAt = new Date(Date.now() + 60_000).toISOString();
  return api.session!.activeTenantId!;
}
async function call(
  path: string,
  tenantId: string,
  options: { method?: string; body?: object; tag?: string; key?: string } = {},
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
  const response = await fetch(`${base}${path}`, {
    method: options.method ?? 'GET',
    headers,
    ...(options.body ? { body: JSON.stringify(options.body) } : {}),
  });
  return {
    status: response.status,
    tag: response.headers.get('ETag'),
    replayed: response.headers.get('Idempotent-Replayed'),
    body: (await response.json()) as Record<string, unknown>,
  };
}
const reasonCode = 'OPERATING_REQUIREMENT';
const source = {
  sourceId: 'LOCAL-PDF-1',
  title: 'Pilot document',
  revision: '1.9',
  sha256: 'a'.repeat(64),
  locator: 'p. 19',
  sourceRuleId: 'MED-BATCH-001',
  basis: 'INTERPRETATION',
  note: 'Local numeric mapping only',
};

it('reads immutable source coverage and requires source-aware publication of sourced content', async () => {
  const tenant = signIn('policy.author');
  const baseContent = {
    key: 'billing.invoice_requires_image',
    scope: 'tenant',
    payerId: null,
    currency: null,
    value: 'false',
    reasonCode,
  };
  expect(
    (
      await call('/contents', tenant, {
        method: 'POST',
        body: { ...baseContent, sourceEvidence: [source] },
      })
    ).status,
  ).toBe(422);
  const created = await call('/contents', tenant, {
    method: 'POST',
    body: { ...baseContent, sourceEvidence: [source], supportedSourceEvidenceVersion: 1 },
  });
  expect(created.status).toBe(201);
  const contentId = created.body['contentVersionId'] as string;
  expect((await call(`/contents/${contentId}`, tenant)).body).toMatchObject({
    sourceCoverage: 'INTERPRETATION_PRESENT',
    sourceEvidence: [source],
  });
  const submitted = await call('/schedules', tenant, {
    method: 'POST',
    tag: '"none"',
    body: {
      reasonCode,
      entries: [{ contentVersionId: contentId, effectiveFrom: '2026-01-01', effectiveTo: null }],
    },
  });
  expect(submitted.status).toBe(201);
  const scheduleId = submitted.body['scheduleRevisionId'] as string;
  expect((await call(`/schedules/${scheduleId}`, tenant)).body['entries']).toMatchObject([
    { sourceEvidence: [source], sourceCoverage: 'INTERPRETATION_PRESENT' },
  ]);
  signIn('policy.publisher');
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        body: { reasonCode },
      })
    ).status,
  ).toBe(409);
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        body: { reasonCode, supportedSourceEvidenceVersion: 1 },
      })
    ).status,
  ).toBe(200);
});

it('finance readiness survives adding the reviewed mutation fields and replays all three selector kinds', async () => {
  const tenant = signIn('policy.author');
  const created = await call('/schedules', tenant, {
    method: 'POST',
    tag: '"none"',
    body: { entries: [], reasonCode },
  });
  expect(created.status).toBe(201);
  const scheduleId = created.body['scheduleRevisionId'] as string;
  signIn('policy.publisher');
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        body: { reasonCode },
      })
    ).status,
  ).toBe(200);
  for (const [fieldKey, currencySelector] of [
    ['billing.batch_decision_threshold', 'TRY'],
    ['billing.settlement_checker_threshold', 'EUR'],
    ['billing.reimbursement_duplicate_window_days', null],
  ] as const) {
    const tuple = { fieldKey, currencySelector, expectedHeadRevisionId: scheduleId };
    const preview = await call('/finance-activations/preview', tenant, {
      method: 'POST',
      body: tuple,
    });
    expect(preview.status).toBe(200);
    expect(preview.body['ready']).toBe(true);
    const body = { ...tuple, reviewFingerprint: preview.body['reviewFingerprint'], reasonCode };
    const key = crypto.randomUUID();
    const activated = await call('/finance-activations', tenant, {
      method: 'POST',
      body,
      tag: `"${scheduleId}"`,
      key,
    });
    expect(activated.status).toBe(201);
    const replay = await call('/finance-activations', tenant, {
      method: 'POST',
      body,
      tag: `"${scheduleId}"`,
      key,
    });
    expect(replay.status).toBe(201);
    expect(replay.replayed).toBe('true');
    expect(replay.body).toEqual(activated.body);
    expect(
      (
        await call('/finance-activations', tenant, {
          method: 'POST',
          body: { ...body, reasonCode: 'CORRECT_CONFIGURATION' },
          tag: `"${scheduleId}"`,
          key,
        })
      ).status,
    ).toBe(409);
  }
  expect((await call('/finance-activations', tenant)).body['items']).toHaveLength(3);
});

it('requires read and publish grants for grouped batch count activation', async () => {
  const tenant = signIn('policy.reader');
  expect((await call('/batch-count-activation', tenant)).body).toEqual({
    active: false,
    activation: null,
  });
  const missing = await call('/batch-count-activation/preview', tenant, {
    method: 'POST',
    body: { expectedHeadRevisionId: crypto.randomUUID() },
  });
  expect(missing.status).toBe(412);
  const denied = await call('/batch-count-activation', tenant, {
    method: 'POST',
    tag: '"none"',
    body: {
      expectedHeadRevisionId: crypto.randomUUID(),
      reviewFingerprint: 'a'.repeat(64),
      reasonCode,
    },
  });
  expect(denied.status).toBe(403);
  expect(denied.body['code']).toBe('PERMISSION_DENIED');
});

it('previews both count defaults and activates only after distinct publication and explicit command', async () => {
  const tenant = signIn('policy.author');
  const submitted = await call('/schedules', tenant, {
    method: 'POST',
    tag: '"none"',
    body: { entries: [], reasonCode },
  });
  expect(submitted.status).toBe(201);
  const scheduleId = submitted.body['scheduleRevisionId'] as string;
  signIn('policy.publisher');
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        body: { reasonCode },
      })
    ).status,
  ).toBe(200);
  expect((await call('/batch-count-activation', tenant)).body['active']).toBe(false);
  const preview = await call('/batch-count-activation/preview', tenant, {
    method: 'POST',
    body: { expectedHeadRevisionId: scheduleId },
  });
  expect(preview.body).toMatchObject({
    ready: true,
    countPredicateParityProven: true,
    legacyMinimum: 1,
    legacyMaximum: 500,
    coverageDatePartitions: 1,
    coveragePayerContexts: 1,
  });
  const key = crypto.randomUUID();
  const command = {
    method: 'POST',
    tag: `"${scheduleId}"`,
    key,
    body: {
      expectedHeadRevisionId: scheduleId,
      reviewFingerprint: preview.body['reviewFingerprint'],
      reasonCode,
    },
  };
  const activated = await call('/batch-count-activation', tenant, command);
  expect(activated.status).toBe(201);
  expect((await call('/batch-count-activation', tenant, command)).replayed).toBe('true');
  expect((await call('/batch-count-activation', tenant)).body).toMatchObject({
    active: true,
    activation: {
      activationId: activated.body['activationId'],
      checkedScheduleRevisionId: scheduleId,
    },
  });
});

it('keeps head empty, separates author and publisher, and replays exact publication', async () => {
  const tenant = signIn('policy.author');
  const head = await call('/head', tenant);
  expect(head).toMatchObject({
    status: 200,
    tag: '"none"',
    body: { headRevisionId: null, schedule: null },
  });
  const created = await call('/contents', tenant, {
    method: 'POST',
    body: {
      key: 'health.inpatient.backdate_days',
      scope: 'tenant',
      payerId: null,
      currency: null,
      value: '5',
      reasonCode,
    },
  });
  expect(created.status).toBe(201);
  const contentId = created.body['contentVersionId'];
  const submitted = await call('/schedules', tenant, {
    method: 'POST',
    tag: head.tag!,
    body: {
      entries: [{ contentVersionId: contentId, effectiveFrom: '2026-01-01', effectiveTo: null }],
      reasonCode,
    },
  });
  expect(submitted.status).toBe(201);
  const scheduleId = submitted.body['scheduleRevisionId'];
  expect(
    (await call(`/schedules/${scheduleId}/preview?businessDate=2026-02-01&currency=TRY`, tenant))
      .body['decisions'],
  ).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        key: 'health.inpatient.backdate_days',
        value: '5',
        origin: 'configured',
      }),
    ]),
  );
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        body: { reasonCode },
      })
    ).body['code'],
  ).toBe('PERMISSION_DENIED');
  signIn('policy.publisher');
  const key = crypto.randomUUID();
  const published = await call(`/schedules/${scheduleId}/publish`, tenant, {
    method: 'POST',
    tag: '"none"',
    key,
    body: { reasonCode },
  });
  expect(published.status).toBe(200);
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: '"none"',
        key,
        body: { reasonCode },
      })
    ).replayed,
  ).toBe('true');
  expect((await call('/head', tenant)).tag).toBe(`"${scheduleId}"`);
  expect(
    (
      await call(`/schedules/${scheduleId}/publish`, tenant, {
        method: 'POST',
        tag: `"${scheduleId}"`,
        body: { reasonCode },
      })
    ).status,
  ).toBe(409);
});

it('isolates tenant inventory and enforces independent policy permissions', async () => {
  const tenantA = signIn('policy.reader');
  expect((await call('/registry', tenantA)).body['fields']).toHaveLength(9);
  expect(
    (
      await call('/contents', tenantA, {
        method: 'POST',
        body: {
          key: 'billing.invoice_requires_image',
          scope: 'tenant',
          payerId: null,
          currency: null,
          value: 'false',
          reasonCode,
        },
      })
    ).status,
  ).toBe(403);
  signIn('policy.author');
  await call('/contents', tenantA, {
    method: 'POST',
    body: {
      key: 'billing.invoice_requires_image',
      scope: 'tenant',
      payerId: null,
      currency: null,
      value: 'false',
      reasonCode,
    },
  });
  const tenantB = signIn('policy.author.b');
  expect((await call('/contents', tenantB)).body['items']).toEqual([]);
  expect((await call('/contents', tenantA)).status).toBe(403);
});

it('continues content pages without treating the first fifty as the full inventory', async () => {
  const tenant = signIn('policy.author');
  for (let index = 0; index < 52; index += 1) {
    expect(
      (
        await call('/contents', tenant, {
          method: 'POST',
          body: {
            key: 'health.inpatient.backdate_days',
            scope: 'tenant',
            payerId: null,
            currency: null,
            value: String(index),
            reasonCode,
          },
        })
      ).status,
    ).toBe(201);
  }
  const first = await call('/contents?limit=50', tenant);
  expect(first.body['items'] as unknown[]).toHaveLength(50);
  expect(first.body['nextCursor']).toBeTruthy();
  const second = await call(`/contents?limit=50&cursor=${first.body['nextCursor']}`, tenant);
  expect(second.body['items'] as unknown[]).toHaveLength(2);
  expect(second.body['nextCursor']).toBeNull();
});

it('rejects a draft grant without a valid tenant-scoped read grant', async () => {
  const tenant = signIn('policy.author');
  const account = api.session!.account;
  account.memberships[0]!.permissions = ['health_finance_policy.read'];
  account.memberships[0]!.scopes = [{ type: 'ORGANIZATION', id: crypto.randomUUID() }];
  account.memberships.push({
    tenantCode: 'DEMO_A',
    permissions: ['health_finance_policy.draft'],
    scopes: [{ type: 'TENANT', id: null }],
  });
  expect(
    (
      await call('/contents', tenant, {
        method: 'POST',
        body: {
          key: 'billing.invoice_requires_image',
          scope: 'tenant',
          payerId: null,
          currency: null,
          value: 'false',
          reasonCode,
        },
      })
    ).status,
  ).toBe(403);
});
