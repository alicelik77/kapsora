import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
test.skip(
  process.env['E2E_HOSTED_OWNED_RECONCILIATION'] !== '1' ||
    origin !== 'https://bioindex.net' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

function read<T>(path: string): T {
  return JSON.parse(readFileSync(path, 'utf8').replace(/^\uFEFF/, '')) as T;
}

function units(value: number | string): bigint {
  const text = String(value);
  expect(text).toMatch(/^-?\d+(?:\.\d{1,6})?$/);
  const [whole, fraction = ''] = text.replace(/^-/, '').split('.');
  const amount = BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
  return text.startsWith('-') ? -amount : amount;
}

test('owned supplement balances and released room slice reconcile', async () => {
  test.setTimeout(120_000);
  const outpatient = read<{
    runId: string;
    phase: string;
    personId: string;
    enrollmentId: string;
    accountId: string;
  }>('tmp/hosted-standard-outpatient-supplement/receipt.json');
  const clinical = read<{
    runId: string;
    phase: string;
    personId: string;
    enrollmentId: string;
    entitlementCode: string;
  }>('tmp/hosted-clinical-plan-supplement/plan-maker-checker-receipt.json');
  const money = read<{
    runId: string;
    phase: string;
    personId: string;
    enrollmentId: string;
    entitlementCode: string;
  }>('tmp/hosted-plan-supplement/plan-maker-checker-receipt.json');
  const inpatient = read<{
    runId: string;
    phase: string;
    personId: string;
    enrollmentId: string;
    entitlementCode: string;
    ledgerFinal: number[];
  }>('tmp/hosted-owned-inpatient/receipt.json');
  const room = read<{
    phase: string;
    from: string;
    until: string;
    propertyId: string;
    roomTypeId: string;
    firstBookingId: string;
    waitlistId: string;
  }>('tmp/full-acceptance-20261110/owned-room-contention.json');
  for (const fixture of [outpatient, clinical, money, inpatient, room])
    expect(fixture.phase).toMatch(/^(PASS|ENROLLED)$/);
  expect(new Set([outpatient.runId, clinical.runId, money.runId, inpatient.runId]).size).toBe(1);
  const admin = new Actor(await request.newContext(), 'backoffice', true);
  const desk = new Actor(await request.newContext(), 'provider', true);
  const receipt: Record<string, unknown> = { runId: outpatient.runId, phase: 'START' };
  const save = () => {
    mkdirSync('tmp/hosted-owned-supplement-reconciliation', { recursive: true });
    writeFileSync(
      'tmp/hosted-owned-supplement-reconciliation/receipt.json',
      JSON.stringify(receipt, null, 2),
    );
  };
  try {
    await Promise.all([admin.login('admin.a'), desk.login('reservation.a')]);
    const cases = [
      { kind: 'outpatient', ...outpatient, expected: [20, 19, 0, 1] },
      { kind: 'clinicalPlan', ...clinical, expected: [20, 20, 0, 0] },
      { kind: 'moneyPlan', ...money, expected: ['1234.5', '1234.5', 0, 0] },
      { kind: 'inpatient', ...inpatient, expected: [20, 18, 0, 2] },
    ];
    const accountsSummary: Record<string, unknown>[] = [];
    for (const fixture of cases) {
      const accounts = (
        await admin.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${fixture.personId}/entitlements`,
        )
      ).data.items;
      const matching = accounts.filter((row) => row.enrollmentId === fixture.enrollmentId);
      expect(matching, `${fixture.kind} enrollment accounts`).toHaveLength(1);
      const account = matching[0]!;
      if (fixture.kind === 'outpatient') expect(account.id).toBe(outpatient.accountId);
      if ('entitlementCode' in fixture)
        expect(account.definition.code).toBe(fixture.entitlementCode);
      const ledger = (
        await admin.call<S<'LedgerPage'>>(
          'GET',
          `/api/v1/entitlement-accounts/${account.id}/ledger?limit=100`,
        )
      ).data.items;
      expect(ledger.length).toBeGreaterThan(0);
      expect(ledger.length).toBeLessThan(100);
      for (const [field, delta] of [
        ['totalGranted', 'deltaTotal'],
        ['available', 'deltaAvailable'],
        ['reserved', 'deltaReserved'],
        ['consumed', 'deltaConsumed'],
        ['expired', 'deltaExpired'],
      ] as const) {
        expect(units(account[field]), `${fixture.kind} ${field}`).toBe(
          ledger.reduce((sum, entry) => sum + units(entry[delta]), 0n),
        );
      }
      const expected = fixture.expected.map(units);
      expect(
        [account.totalGranted, account.available, account.reserved, account.consumed].map(units),
      ).toEqual(expected);
      expect(units(account.expired)).toBe(0n);
      expect(units(account.totalGranted)).toBe(
        units(account.available) + units(account.reserved) + units(account.consumed),
      );
      accountsSummary.push({
        kind: fixture.kind,
        personId: fixture.personId,
        accountId: account.id,
        granted: account.totalGranted,
        available: account.available,
        reserved: account.reserved,
        consumed: account.consumed,
        expired: account.expired,
        ledgerRows: ledger.length,
      });
    }
    expect(inpatient.ledgerFinal.map(units)).toEqual([18, 0, 2].map(units));
    const root = '/api/v1/accommodation';
    const booking = (
      await desk.call<S<'Booking'>>('GET', `${root}/bookings/${room.firstBookingId}`)
    ).data;
    expect(booking.status).toBe('CANCELLED');
    const waiting = (
      await desk.call<S<'WaitlistEntryList'>>(
        'GET',
        `${root}/waitlist?propertyId=${room.propertyId}&limit=100`,
      )
    ).data.items.find((entry) => entry.id === room.waitlistId);
    expect(waiting?.status).toBe('CANCELLED');
    const inventory = (
      await desk.call<S<'RoomTypeInventoryRange'>>(
        'GET',
        `${root}/room-types/${room.roomTypeId}/inventory?from=${room.from}&to=${room.until}`,
      )
    ).data.days;
    // The inventory API includes its `to` date; the booking's `until` is exclusive.
    expect(inventory).toHaveLength(3);
    const nights = inventory.filter(
      (day) => day.stayDate >= room.from && day.stayDate < room.until,
    );
    expect(nights).toHaveLength(2);
    for (const day of nights) expect([day.capacity, day.held, day.available]).toEqual([1, 0, 1]);
    const boundary = inventory.find((day) => day.stayDate === room.until);
    expect(boundary).toBeTruthy();
    expect([boundary!.capacity, boundary!.held, boundary!.available]).toEqual([0, 0, 0]);
    receipt.accounts = accountsSummary;
    receipt.room = {
      roomTypeId: room.roomTypeId,
      bookingStatus: booking.status,
      waitlistStatus: waiting?.status,
      days: nights.map((day) => ({
        date: day.stayDate,
        capacity: day.capacity,
        held: day.held,
        available: day.available,
      })),
      exclusiveUntil: room.until,
    };
    receipt.phase = 'PASS';
    save();
  } catch (error) {
    receipt.phase = 'FAILED';
    receipt.failure = error instanceof Error ? error.message : String(error);
    save();
    throw error;
  } finally {
    await Promise.allSettled([admin.close(), desk.close()]);
  }
});
