import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { HostedActor, origin, readCohort, recordEvidence } from './hosted-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const enabled = process.env['KAPSORA_HOSTED_WRITE'] === '1';
test.skip(!enabled, 'explicit hosted acceptance opt-in required');
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

function units(value: number | string): bigint {
  const text = String(value);
  expect(text).toMatch(/^-?\d+(?:\.\d{1,6})?$/);
  const [whole, fraction = ''] = text.replace(/^-/, '').split('.');
  const magnitude = BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
  return text.startsWith('-') ? -magnitude : magnitude;
}

test('owned cohort balances reconcile to every ledger movement and ordinary read burst', async () => {
  test.setTimeout(120_000);
  const cohort = readCohort();
  const context = await request.newContext();
  const actor = new HostedActor(context, 'backoffice');
  const summary: Array<Record<string, unknown>> = [];
  try {
    await actor.login('admin.a');
    for (const kind of ['health', 'lodging', 'reimbursement', 'foreign'] as const) {
      const fixture = cohort[kind] as {
        personId: string;
        initialEntitlements: S<'EntitlementAccount'>[];
      };
      expect(fixture.personId).toBeTruthy();
      const accounts = (
        await actor.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${fixture.personId}/entitlements`,
        )
      ).data.items;
      expect(accounts.map((row) => row.id).sort()).toEqual(
        fixture.initialEntitlements.map((row) => row.id).sort(),
      );
      for (const account of accounts) {
        const ledger = (
          await actor.call<S<'LedgerPage'>>(
            'GET',
            `/api/v1/entitlement-accounts/${account.id}/ledger?limit=100`,
          )
        ).data.items;
        expect(ledger.length).toBeLessThan(100);
        for (const [field, delta] of [
          ['totalGranted', 'deltaTotal'],
          ['available', 'deltaAvailable'],
          ['reserved', 'deltaReserved'],
          ['consumed', 'deltaConsumed'],
          ['expired', 'deltaExpired'],
        ] as const) {
          expect(units(account[field]), `${kind} ${account.definition.code} ${field}`).toBe(
            ledger.reduce((sum, entry) => sum + units(entry[delta]), 0n),
          );
          if (kind === 'foreign') {
            const initial = fixture.initialEntitlements.find((row) => row.id === account.id)!;
            expect(account[field]).toBe(initial[field]);
          }
        }
        expect(units(account.totalGranted)).toBe(
          units(account.available) +
            units(account.reserved) +
            units(account.consumed) +
            units(account.expired),
        );
        if (kind === 'lodging' && account.definition.unitType === 'NIGHT') {
          expect(units(account.consumed)).toBe(units(1));
          expect(units(account.reserved)).toBe(0n);
        }
        if (kind === 'reimbursement' && account.definition.code === 'HEALTH_MONEY') {
          expect(units(account.consumed)).toBe(units('125.50'));
          expect(units(account.reserved)).toBe(0n);
        }
        summary.push({
          kind,
          accountId: account.id,
          code: account.definition.code,
          granted: account.totalGranted,
          available: account.available,
          reserved: account.reserved,
          consumed: account.consumed,
          expired: account.expired,
          ledgerRows: ledger.length,
        });
      }
    }
    // No helper retries here: this observes the real admission response to a small read burst.
    const statuses = await Promise.all(
      Array.from({ length: 12 }, async () => {
        try {
          const response = await context.get(
            origin + `/api/v1/people/${cohort.health.personId}/entitlements`,
            {
              headers: { 'X-Tenant-ID': cohort.tenantId, 'X-Kapsora-App': 'backoffice' },
              timeout: 15_000,
            },
          );
          return response.status();
        } catch {
          throw new Error('Owned-cohort burst transport failed');
        }
      }),
    );
    await recordEvidence('hosted-ledger-closeout', {
      runId: cohort.runId,
      summary,
      burstStatuses: statuses,
      retryCount: 0,
      capacityCertification: false,
    });
    expect(statuses).toEqual(Array.from({ length: 12 }, () => 200));
  } finally {
    await actor.close();
  }
});
