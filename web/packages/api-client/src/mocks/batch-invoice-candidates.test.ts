import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { createMockServer } from './node';

const { api, server } = createMockServer();
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function provider() {
  api.signIn('billing.a', 'provider');
  return api.world.batches.find((b) => b.status === 'DRAFT')!;
}
async function candidates(batchId: string, cursor?: string) {
  const r = await fetch(
    `http://mock.test/api/v1/batches/${batchId}/invoice-candidates?pageSize=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`,
    {
      headers: { 'X-Kapsora-App': 'provider', 'X-Tenant-ID': api.session!.activeTenantId! },
    },
  );
  return { status: r.status, body: (await r.json()) as Record<string, unknown> };
}

it('pages more than 100 scoped rows, includes saved members and rejects changed ETag or epoch', async () => {
  const batch = provider();
  const original = api.world.invoices.find(
    (i) => i.id === api.world.batchInvoices.find((m) => m.batchId === batch.id)!.invoiceId,
  )!;
  for (let n = 0; n < 120; n += 1)
    api.world.invoices.push({
      ...original,
      id: crypto.randomUUID(),
      invoiceNumber: `HF-CAND-${n}`,
      createdAt: new Date(Date.UTC(2026, 2, 1, 0, n)).toISOString(),
      batchId: null,
    });
  const first = await candidates(batch.id);
  expect(first.status).toBe(200);
  expect((first.body['items'] as unknown[]).length).toBe(100);
  expect(first.body['nextCursor']).toBeTruthy();
  const second = await candidates(batch.id, first.body['nextCursor'] as string);
  expect(second.status).toBe(200);
  const ids = [
    ...(first.body['items'] as { invoiceId: string }[]),
    ...(second.body['items'] as { invoiceId: string }[]),
  ].map((i) => i.invoiceId);
  expect(new Set(ids).size).toBe(ids.length);
  expect(ids).toContain(original.id);
  expect((first.body['eligibilityEpoch'] as { active: boolean }).active).toBe(false);
  batch.rowVersion += 1;
  expect((await candidates(batch.id, first.body['nextCursor'] as string)).status).toBe(409);
  batch.rowVersion -= 1;
  api.signIn('policy.author', 'backoffice')!.stepUpExpiresAt = new Date(
    Date.now() + 60_000,
  ).toISOString();
  const tenant = api.session!.activeTenantId!;
  const created = await fetch(
    'http://mock.test/api/v1/admin/health-finance-policy/batch-eligibility/schedules',
    {
      method: 'POST',
      headers: {
        'X-Kapsora-App': 'backoffice',
        'X-Tenant-ID': tenant,
        'X-CSRF-Token': api.session!.csrfToken,
        'Idempotency-Key': crypto.randomUUID(),
        'If-Match': '"none"',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        expectedHeadId: null,
        reasonCode: 'OPERATING_REQUIREMENT',
        rules: [],
      }),
    },
  );
  const scheduleId = ((await created.json()) as { scheduleId: string }).scheduleId;
  api.signIn('policy.publisher', 'backoffice')!.stepUpExpiresAt = new Date(
    Date.now() + 60_000,
  ).toISOString();
  const published = await fetch(
    `http://mock.test/api/v1/admin/health-finance-policy/batch-eligibility/schedules/${scheduleId}/publish`,
    {
      method: 'POST',
      headers: {
        'X-Kapsora-App': 'backoffice',
        'X-Tenant-ID': tenant,
        'X-CSRF-Token': api.session!.csrfToken,
        'Idempotency-Key': crypto.randomUUID(),
        'If-Match': '"none"',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ expectedHeadId: null, reasonCode: 'OPERATING_REQUIREMENT' }),
    },
  );
  expect(published.status).toBe(201);
  provider();
  const stale = await candidates(batch.id, first.body['nextCursor'] as string);
  expect(stale.status).toBe(409);
  expect(stale.body['code']).toBe('BATCH_CANDIDATE_CURSOR_STALE');
  const restarted = await candidates(batch.id);
  expect(
    (restarted.body['eligibilityEpoch'] as { publicationId: string }).publicationId,
  ).toBeTruthy();
  const publicationId = (restarted.body['eligibilityEpoch'] as { publicationId: string })
    .publicationId;
  api.signIn('policy.publisher', 'backoffice')!.stepUpExpiresAt = new Date(
    Date.now() + 60_000,
  ).toISOString();
  const headers = {
    'X-Kapsora-App': 'backoffice',
    'X-Tenant-ID': tenant,
    'X-CSRF-Token': api.session!.csrfToken,
    'Content-Type': 'application/json',
  };
  const readiness = await fetch(
    'http://mock.test/api/v1/admin/health-finance-policy/batch-eligibility/activation/preview',
    {
      method: 'POST',
      headers,
      body: JSON.stringify({ expectedPublicationId: publicationId }),
    },
  );
  const fingerprint = ((await readiness.json()) as { reviewFingerprint: string }).reviewFingerprint;
  const activated = await fetch(
    'http://mock.test/api/v1/admin/health-finance-policy/batch-eligibility/activation',
    {
      method: 'POST',
      headers: {
        ...headers,
        'If-Match': `"${publicationId}"`,
        'Idempotency-Key': crypto.randomUUID(),
      },
      body: JSON.stringify({
        expectedPublicationId: publicationId,
        reviewFingerprint: fingerprint,
        acknowledgementCode: 'enforce_batch_period_and_configured_grouping_v1',
        reasonCode: 'OPERATING_REQUIREMENT',
      }),
    },
  );
  expect(activated.status).toBe(201);
  provider();
  expect((await candidates(batch.id, restarted.body['nextCursor'] as string)).body['code']).toBe(
    'BATCH_CANDIDATE_CURSOR_STALE',
  );
  const active = await candidates(batch.id);
  expect((active.body['eligibilityEpoch'] as { active: boolean }).active).toBe(true);
});
