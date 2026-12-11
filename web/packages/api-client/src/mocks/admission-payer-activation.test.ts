import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { createMockServer } from './node';

const { api, server } = createMockServer();
const base = 'http://mock.test/api/v1/admin/health-finance-policy';
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function signIn(name: string) {
  api.signIn(name, 'backoffice')!.stepUpExpiresAt = new Date(Date.now() + 60_000).toISOString();
  return api.session!.activeTenantId!;
}
async function call(path: string, tenant: string, body?: object, tag?: string, key?: string) {
  const headers: Record<string, string> = { 'X-Kapsora-App': 'backoffice', 'X-Tenant-ID': tenant };
  if (body) {
    headers['Content-Type'] = 'application/json';
    headers['X-CSRF-Token'] = api.session!.csrfToken;
    headers['Idempotency-Key'] = key ?? crypto.randomUUID();
    if (tag) headers['If-Match'] = tag;
  }
  const response = await fetch(`${base}${path}`, {
    method: body ? 'POST' : 'GET',
    headers,
    ...(body ? { body: JSON.stringify(body) } : {}),
  });
  return {
    status: response.status,
    replayed: response.headers.get('Idempotent-Replayed'),
    body: (await response.json()) as Record<string, unknown>,
  };
}

it('requires a separate capability and explicit writer acknowledgment before publishing payer admission values', async () => {
  const tenant = signIn('policy.author');
  const payer = (await call('/payers', tenant)).body['items'] as { payerId: string }[];
  expect(payer.length).toBeGreaterThan(0);
  async function content(
    key: string,
    value: string,
    scope: 'payer' | 'tenant',
    payerId: string | null,
  ) {
    const result = await call('/contents', tenant, {
      key,
      value,
      scope,
      payerId,
      currency: null,
      reasonCode: 'OPERATING_REQUIREMENT',
      supportedAdmissionContextVersion: 1,
    });
    expect(result.status).toBe(201);
    return result.body['contentVersionId'] as string;
  }
  const back = await content('health.inpatient.backdate_days', '3', 'tenant', null);
  const future = await content('health.inpatient.future_days', '30', 'tenant', null);
  const baseEntries = [back, future].map((contentVersionId) => ({
    contentVersionId,
    effectiveFrom: '2026-01-01',
    effectiveTo: null,
  }));
  const submitted = await call(
    '/schedules',
    tenant,
    { entries: baseEntries, reasonCode: 'OPERATING_REQUIREMENT' },
    '"none"',
  );
  expect(submitted.status).toBe(201);
  const head = submitted.body['scheduleRevisionId'] as string;
  signIn('policy.publisher');
  expect(
    (
      await call(
        `/schedules/${head}/publish`,
        tenant,
        { reasonCode: 'OPERATING_REQUIREMENT' },
        '"none"',
      )
    ).status,
  ).toBe(200);
  const basePreview = await call('/admission-activation/preview', tenant, {
    expectedHeadRevisionId: head,
  });
  expect(basePreview.body['ready']).toBe(true);
  expect(
    (
      await call(
        '/admission-activation',
        tenant,
        {
          expectedHeadRevisionId: head,
          reviewFingerprint: basePreview.body['reviewFingerprint'],
          tenantZone: 'UTC',
          dateBasis: 'tenant_calendar_day',
          dateTransitionAck: 'utc_to_tenant_calendar_day_v1',
          reasonCode: 'OPERATING_REQUIREMENT',
        },
        `"${head}"`,
      )
    ).status,
  ).toBe(201);
  const capPreview = await call('/admission-payer-activation/preview', tenant, {
    expectedHeadRevisionId: head,
  });
  expect(capPreview.body).toMatchObject({
    ready: true,
    outcomeParityProven: false,
    lineageValidation: 'per_case_at_command',
    errorOrderChange: 'payer_context_before_window_decision',
  });
  signIn('policy.author');
  const payerBack = await content(
    'health.inpatient.backdate_days',
    '10',
    'payer',
    payer[0]!.payerId,
  );
  const entries = [
    ...baseEntries,
    { contentVersionId: payerBack, effectiveFrom: '2026-01-01', effectiveTo: null },
  ];
  expect(
    (
      await call(
        '/schedules',
        tenant,
        { entries, reasonCode: 'OPERATING_REQUIREMENT' },
        `"${head}"`,
      )
    ).status,
  ).toBe(422);
  const next = await call(
    '/schedules',
    tenant,
    { entries, reasonCode: 'OPERATING_REQUIREMENT', supportedAdmissionContextVersion: 1 },
    `"${head}"`,
  );
  expect(next.status).toBe(201);
  const schedule = next.body['scheduleRevisionId'] as string;
  signIn('policy.publisher');
  expect(
    (
      await call(
        `/schedules/${schedule}/publish`,
        tenant,
        { reasonCode: 'OPERATING_REQUIREMENT', supportedAdmissionContextVersion: 1 },
        `"${head}"`,
      )
    ).body['code'],
  ).toBe('ADMISSION_PAYER_ACTIVATION_BLOCKED');
  const activated = await call(
    '/admission-payer-activation',
    tenant,
    {
      expectedHeadRevisionId: head,
      reviewFingerprint: capPreview.body['reviewFingerprint'],
      tenantZone: 'UTC',
      contextVersion: 'admission-payer-context-v1',
      reasonCode: 'OPERATING_REQUIREMENT',
    },
    `"${head}"`,
    'payer-activation-command',
  );
  expect(activated.status).toBe(201);
  expect(
    (
      await call(
        `/schedules/${schedule}/publish`,
        tenant,
        { reasonCode: 'OPERATING_REQUIREMENT' },
        `"${head}"`,
      )
    ).status,
  ).toBe(422);
  expect(
    (
      await call(
        `/schedules/${schedule}/publish`,
        tenant,
        { reasonCode: 'OPERATING_REQUIREMENT', supportedAdmissionContextVersion: 1 },
        `"${head}"`,
      )
    ).status,
  ).toBe(200);
  const state = await call('/admission-payer-activation', tenant);
  expect(state.body['active']).toBe(true);
});
