/**
 * "Rapor tarihi gelecekte olamaz" counted on the tenant's calendar, as the Go rule counts it.
 * At 21:30 UTC on 10 December it is 00:30 on 11 December in Istanbul: a report issued on the
 * 11th is issued today there, while a tenant counting in UTC is still on the 10th.
 */
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { createKapsoraClient, randomId, type KapsoraClient } from '../client';
import { createOperations } from '../operations';
import { ApiError, unwrap, type Problem } from '../problem';
import { createMockServer } from './node';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const BASE = 'http://mock.test';
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-12-10T21:30:00.000Z'));
});
afterEach(() => {
  vi.useRealTimers();
  api.reset();
});
afterAll(() => server.close());

async function signIn(username: string): Promise<{ c: KapsoraClient; tenantId: string }> {
  const c = createKapsoraClient({
    baseUrl: BASE,
    csrfToken: () => api.session?.csrfToken ?? null,
  });
  const o = createOperations(c);
  await o.session.login(username, PASSWORD);
  const session = await o.session.get();
  const tenantId = session.activeTenantId ?? (await o.session.tenants())[0]!.id;
  if (!session.activeTenantId) await o.session.switchTenant(tenantId);
  return { c, tenantId };
}

async function create(issuedAt: string): Promise<{ status: number; problem?: Problem }> {
  const s = await signIn('provider.a');
  const draft = api.world.medicalReports.find((r) => r.status === 'DRAFT' && r.versionNo === 1)!;
  try {
    const result = await unwrap(
      s.c.POST('/api/v1/medical-reports', {
        params: { header: { 'X-Tenant-ID': s.tenantId, 'Idempotency-Key': `mock-${randomId()}` } },
        body: {
          personId: draft.personId,
          reportType: 'FIZIK_TEDAVI',
          issuingProviderOrganizationId: draft.issuingProviderOrganizationId,
          issuedAt,
          validFrom: issuedAt,
          validTo: '2027-01-31',
        },
      }),
    );
    return { status: result.response.status };
  } catch (error) {
    if (error instanceof ApiError) return { status: error.problem.status, problem: error.problem };
    throw error;
  }
}

const issuedRange = (problem?: Problem) =>
  problem?.errors?.some((e) => e.field === 'issuedAt' && e.code === 'RANGE') ?? false;

function setTenantZone(zone: string): void {
  for (const tenant of api.world.tenants) tenant.defaultTimeZone = zone;
}

describe('the issue date of a treatment report', () => {
  it('may be the Istanbul day that has begun while UTC is still on the day before', async () => {
    setTenantZone('Europe/Istanbul');
    const today = await create('2026-12-11');
    expect(today.problem).toBeUndefined();
    expect(today.status).toBe(201);

    const tomorrow = await create('2026-12-12');
    expect(tomorrow.status).toBe(422);
    expect(issuedRange(tomorrow.problem)).toBe(true);
  });

  it('may not be the 11th for a tenant counting in UTC at the same moment', async () => {
    setTenantZone('UTC');
    const result = await create('2026-12-11');
    expect(result.status).toBe(422);
    expect(issuedRange(result.problem)).toBe(true);
  });
});
