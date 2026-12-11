import { readFileSync } from 'node:fs';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import {
  HostedActor as Actor,
  origin,
  readCohort,
  recordEvidence,
} from './local-lodging-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const api = '/api/v1/accommodation';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(process.env['E2E_LOCAL_LODGING_ACCEPTANCE'] !== '1', 'explicit isolated local run only');
function micro(value: string | number) {
  const raw = String(value),
    [whole, fraction = ''] = raw.replace(/^-/, '').split('.');
  return (
    (raw.startsWith('-') ? -1n : 1n) *
    (BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0')))
  );
}

test('resume the owned confirmed synthetic stay through desk checkout and claim review', async ({
  browser,
}) => {
  test.setTimeout(180_000);
  const cohort = readCohort(),
    f = cohort.lodging;
  const journal = JSON.parse(
    readFileSync('tmp/local-lodging-acceptance/evidence/lodging-member-hold-2.json', 'utf8'),
  ) as { runId: string; personId: string; bookingId: string; checkIn: string; checkOut: string };
  expect(journal.runId).toBe(cohort.runId);
  expect(journal.personId).toBe(f.personId);
  expect(journal.checkIn).toBe(cohort.today);
  const memberPage = await browser.newPage({
    locale: 'tr-TR',
    timezoneId: 'Europe/Istanbul',
    viewport: { width: 390, height: 844 },
  });
  const deskPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const member = new Actor(memberPage.request, 'member', true);
  const desk = new Actor(deskPage.request, 'provider', true);
  const finance = new Actor(await request.newContext(), 'backoffice', true);
  const booking = async () =>
    (await member.call<S<'Booking'>>('GET', `${api}/bookings/${journal.bookingId}`)).data;
  try {
    memberPage.setDefaultTimeout(15_000);
    deskPage.setDefaultTimeout(15_000);
    await member.login(f.memberUsername);
    await desk.login('reservation.a');
    await finance.login('financial.reviewer');
    const confirmed = await booking();
    expect(confirmed.status).toBe('CONFIRMED');
    expect(confirmed.personId).toBe(f.personId);
    expect(confirmed.checkIn).toBe(cohort.today);
    expect(confirmed.quoteSnapshot.coveredNights).toBe(3);
    expect(micro(confirmed.quoteSnapshot.memberAmount)).toBe(0n);
    const account = async () =>
      (
        await member.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${f.personId}/entitlements?asOf=${cohort.today}`,
        )
      ).data.items.find(
        (item) => item.enrollmentId === f.enrollmentId && item.definition.unitType === 'NIGHT',
      )!;
    const inventory = async () =>
      (
        await desk.call<S<'RoomTypeInventoryRange'>>(
          'GET',
          `${api}/room-types/${f.roomTypeId}/inventory?from=${journal.checkIn}&to=2026-11-12`,
        )
      ).data.days;
    const balanceBefore = await account(),
      inventoryBefore = await inventory();
    expect(inventoryBefore).toHaveLength(3);
    expect(micro(balanceBefore.reserved)).toBeGreaterThanOrEqual(3_000_000n);
    await memberPage.goto(`${origin}/uye/bookings/${journal.bookingId}`);
    await expect(memberPage.getByTestId('booking-status')).toBeVisible();
    await memberPage.getByRole('button', { name: /^Kuponu/ }).click();
    const token = (await memberPage.getByTestId('voucher-token').textContent())!.trim();
    expect(token).toBeTruthy();
    await memberPage.getByRole('button', { name: /^Kodu/ }).click();
    await expect(memberPage.getByTestId('voucher-token')).toHaveCount(0);
    await deskPage.goto(`${origin}/portal/lodging/desk`);
    const arrival = deskPage.getByTestId('arrival-row').filter({ hasText: confirmed.reference });
    await expect(arrival).toBeVisible();
    await arrival.locator(`input[name="token-${journal.bookingId}"]`).fill(token);
    const checkInResponse = deskPage.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === `${api}/bookings/${journal.bookingId}/check-in`,
    );
    await arrival.locator('button[type="submit"]').click();
    expect((await checkInResponse).status()).toBe(200);
    await expect.poll(async () => (await booking()).status).toBe('CHECKED_IN');
    const departure = deskPage
      .getByTestId('departure-row')
      .filter({ hasText: confirmed.reference });
    await expect(departure).toBeVisible();
    const checkOutResponse = deskPage.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === `${api}/bookings/${journal.bookingId}/check-out`,
    );
    await departure.getByRole('button').click();
    expect((await checkOutResponse).status()).toBe(200);
    const completed = await booking();
    expect(completed.status).toBe('COMPLETED');
    expect(completed.actualNights).toBe(1);
    const balanceAfter = await account(),
      inventoryAfter = await inventory();
    expect(micro(balanceAfter.available) - micro(balanceBefore.available)).toBe(2_000_000n);
    expect(micro(balanceAfter.reserved) - micro(balanceBefore.reserved)).toBe(-3_000_000n);
    expect(micro(balanceAfter.consumed) - micro(balanceBefore.consumed)).toBe(1_000_000n);
    expect(inventoryAfter.map((day) => [day.held, day.confirmed, day.available])).toEqual(
      inventoryBefore.map((day, index) => [
        day.held,
        day.confirmed - (index === 0 ? 0 : 1),
        day.available + (index === 0 ? 0 : 1),
      ]),
    );
    const ledger = (
      await member.call<S<'LedgerPage'>>(
        'GET',
        `/api/v1/entitlement-accounts/${balanceAfter.id}/ledger?limit=100`,
      )
    ).data;
    const movements = ledger.items.filter(
      (item) => item.reservationId === confirmed.entitlementReservationId,
    );
    expect(movements.map((item) => item.movementType).sort()).toEqual([
      'CONSUME',
      'RELEASE',
      'RESERVE',
    ]);
    const claims = async () =>
      (
        await finance.call<S<'ClaimPage'>>(
          'GET',
          `/api/v1/claims?personId=${f.personId}&providerOrganizationId=${f.providerOrganizationId}` +
            `&serviceDateFrom=${cohort.today}&serviceDateTo=${cohort.today}&limit=100`,
        )
      ).data.items;
    await expect
      .poll(
        async () =>
          (await claims()).filter(
            (item) => item.sourceType === 'BOOKING' && item.sourceId === journal.bookingId,
          ).length,
        { timeout: 45_000 },
      )
      .toBe(1);
    const claim = (await claims()).find(
      (item) => item.sourceType === 'BOOKING' && item.sourceId === journal.bookingId,
    )!;
    const claimPath = `/api/v1/claims/${claim.id}`;
    let reviewed = await finance.call<S<'Claim'>>('GET', claimPath);
    expect(reviewed.data.status).toBe('PENDING_FINANCIAL');
    expect(reviewed.data.lines).toHaveLength(1);
    expect(reviewed.data.lines[0]!.decision?.decision).toBe('APPROVED');
    reviewed = await finance.call<S<'Claim'>>(
      'POST',
      `${claimPath}/approve`,
      { reasonCode: 'LOCAL_SYNTHETIC_LODGING' },
      { etag: reviewed.etag },
    );
    expect(reviewed.data.status).toBe('APPROVED');
    const readiness = (
      await finance.call<S<'ClaimInvoiceReadiness'>>('GET', `${claimPath}/invoice-readiness`)
    ).data;
    expect(readiness.ready).toBe(true);
    expect(micro(readiness.memberTotal)).toBe(0n);
    recordEvidence('lodging-local-stay', {
      runId: cohort.runId,
      personId: f.personId,
      bookingId: journal.bookingId,
      claimId: claim.id,
      status: completed.status,
      actualNights: completed.actualNights,
      claimStatus: reviewed.data.status,
      invoiceReady: readiness.ready,
    });
  } finally {
    await Promise.allSettled([
      member.close(),
      desk.close(),
      finance.close(),
      memberPage.close(),
      deskPage.close(),
    ]);
  }
});
