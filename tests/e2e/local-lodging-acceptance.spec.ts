import { randomUUID } from 'node:crypto';
import { expect, request, test, type Page } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import {
  HostedActor,
  origin,
  readCohort,
  recordEvidence,
} from './local-lodging-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const api = '/api/v1/accommodation';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_LODGING_ACCEPTANCE'] !== '1' || !process.env['E2E_LOCAL_LODGING_COHORT'],
  'requires explicit isolated local real stack and synthetic cohort',
);

function date(offset: number) {
  const today = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Europe/Istanbul',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(new Date());
  return new Date(Date.parse(`${today}T12:00:00Z`) + offset * 86_400_000)
    .toISOString()
    .slice(0, 10);
}
function micro(value: string | number) {
  const raw = String(value);
  expect(raw).toMatch(/^-?\d+(?:\.\d{1,6})?$/);
  const [whole, fraction = ''] = raw.replace(/^-/, '').split('.');
  return (
    (raw.startsWith('-') ? -1n : 1n) *
    (BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0')))
  );
}
const balances = (account: S<'EntitlementAccount'>) => [
  micro(account.available),
  micro(account.reserved),
  micro(account.consumed),
];
const counts = (days: S<'InventoryDay'>[]) =>
  days.map((day) => [day.stayDate, day.capacity, day.held, day.confirmed, day.available]);

async function searchInUI(
  page: Page,
  propertyId: string,
  roomName: string,
  checkIn: string,
  checkOut: string,
) {
  await page.goto(`${origin}/uye/search`);
  await page.locator('input[name="checkIn"]').fill(checkIn);
  await page.locator('input[name="checkOut"]').fill(checkOut);
  await page.locator('select[name="where"]').selectOption(`property:${propertyId}`);
  const result = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === `${api}/availability/search` &&
      response.request().method() === 'POST',
  );
  await page.locator('form button[type="submit"]').click();
  expect((await result).status()).toBe(200);
  process.stdout.write('[local lodging] search response accepted\n');
  const row = page.getByTestId('room-row').filter({ hasText: roomName });
  await expect(row).toBeVisible();
  process.stdout.write('[local lodging] room row visible\n');
  return row;
}

test('provider desk reserves and releases a new person without a member login', async () => {
  test.setTimeout(90_000);
  const cohort = readCohort();
  const f = cohort.lodging;
  expect(cohort.today).toBe(date(0));
  expect(f.personId).not.toBe(cohort.health.personId);
  const desk = new HostedActor(await request.newContext(), 'provider');
  const office = new HostedActor(await request.newContext(), 'backoffice');
  let bookingId = '';
  let waitlistId = '';
  let waitlistClosed = false;
  const checkIn = date(40),
    checkOut = date(43);
  try {
    await desk.login('reservation.a');
    await office.login('admin.a');
    const account = async () =>
      (
        await office.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${f.personId}/entitlements?asOf=${checkIn}`,
        )
      ).data.items.find(
        (item) => item.enrollmentId === f.enrollmentId && item.definition.unitType === 'NIGHT',
      );
    const inventory = async () =>
      (
        await desk.call<S<'RoomTypeInventoryRange'>>(
          'GET',
          `${api}/room-types/${f.roomTypeId}/inventory?from=${checkIn}&to=${date(42)}`,
        )
      ).data.days;
    const search = (
      await desk.call<S<'AvailabilitySearchResult'>>('POST', `${api}/availability/search`, {
        personId: f.personId,
        propertyId: f.propertyId,
        checkIn,
        checkOut,
        adults: 2,
        children: 0,
      })
    ).data;
    expect(search.personId).toBe(f.personId);
    expect(search.eligible).toBe(true);
    const room = search.results.find((item) => item.roomType.id === f.roomTypeId);
    expect(room?.available).toBeGreaterThan(0);
    expect(micro(room!.quote!.memberAmount)).toBe(0n);
    const before = await account();
    expect(before).toBeDefined();
    expect(micro(before!.available)).toBeGreaterThanOrEqual(3_000_000n);
    const nights = await inventory();
    expect(nights).toHaveLength(3);
    const held = (
      await desk.call<S<'Booking'>>(
        'POST',
        `${api}/holds`,
        {
          personId: f.personId,
          roomTypeId: f.roomTypeId,
          checkIn,
          checkOut,
          adults: 2,
          children: 0,
          channel: 'PROVIDER_PORTAL',
        },
        { expected: 201 },
      )
    ).data;
    bookingId = held.id;
    recordEvidence('lodging-provider-hold', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      bookingId,
      status: 'HOLD',
    });
    expect(held.personId).toBe(f.personId);
    expect(held.status).toBe('HOLD');
    expect(held.quoteSnapshot.coveredNights).toBe(3);
    expect(balances((await account())!)).toEqual([
      micro(before!.available) - 3_000_000n,
      micro(before!.reserved) + 3_000_000n,
      micro(before!.consumed),
    ]);
    expect(counts(await inventory())).toEqual(
      nights.map((day) => [
        day.stayDate,
        day.capacity,
        day.held + 1,
        day.confirmed,
        day.available - 1,
      ]),
    );
    const released = (await desk.call<S<'Booking'>>('POST', `${api}/bookings/${bookingId}/release`))
      .data;
    expect(released.status).toBe('CANCELLED');
    expect(balances((await account())!)).toEqual(balances(before!));
    expect(counts(await inventory())).toEqual(counts(nights));
    const waitKey = randomUUID();
    const waitBody = {
      personId: f.personId,
      propertyId: f.propertyId,
      roomTypeId: f.roomTypeId,
      checkIn,
      checkOut,
      adults: 2,
      children: 0,
    };
    const joined = (
      await desk.call<S<'WaitlistEntry'>>('POST', `${api}/waitlist`, waitBody, {
        expected: 201,
        key: waitKey,
      })
    ).data;
    waitlistId = joined.id;
    recordEvidence('lodging-provider-waitlist', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      waitlistId,
      status: joined.status,
    });
    expect(joined.enrollmentId).toBe(f.enrollmentId);
    expect(['WAITING', 'OFFERED']).toContain(joined.status);
    expect(
      (
        await desk.call<S<'WaitlistEntry'>>('POST', `${api}/waitlist`, waitBody, {
          expected: 201,
          key: waitKey,
        })
      ).data,
    ).toEqual(joined);
    const cancelledWait = (
      await desk.call<S<'WaitlistEntry'>>('POST', `${api}/waitlist/${waitlistId}/cancel`)
    ).data;
    waitlistClosed = true;
    expect(cancelledWait.status).toBe('CANCELLED');
    recordEvidence('lodging-provider-waitlist', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      waitlistId,
      status: cancelledWait.status,
    });
    expect(balances((await account())!)).toEqual(balances(before!));
    expect(counts(await inventory())).toEqual(counts(nights));
    recordEvidence('lodging-provider-hold', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      bookingId,
      status: 'CANCELLED',
      reservedNights: 3,
      releasedNights: 3,
      waitlistId,
      waitlistStatus: cancelledWait.status,
    });
  } finally {
    if (waitlistId && !waitlistClosed) {
      try {
        await desk.call('POST', `${api}/waitlist/${waitlistId}/cancel`, undefined, {
          expected: [200, 409],
        });
      } catch {
        /* Preserve the primary failure. */
      }
    }
    if (bookingId) {
      try {
        const current = (await desk.call<S<'Booking'>>('GET', `${api}/bookings/${bookingId}`)).data;
        if (current.status === 'HOLD')
          await desk.call('POST', `${api}/bookings/${bookingId}/release`);
      } catch {
        /* Keep the original failure; the run-specific booking ID remains in the test. */
      }
    }
    await Promise.allSettled([desk.close(), office.close()]);
  }
});

test('sponsor HR sees the synthetic night balance but cannot reserve a room', async () => {
  test.setTimeout(45_000);
  const cohort = readCohort();
  const f = cohort.lodging;
  const hr = new HostedActor(await request.newContext(), 'backoffice');
  try {
    await hr.login('sponsor.hr');
    const wallet = (
      await hr.call<{ items: S<'EntitlementAccount'>[] }>(
        'GET',
        `/api/v1/people/${f.personId}/entitlements?asOf=${date(50)}`,
      )
    ).data.items;
    const account = wallet.find(
      (item) => item.enrollmentId === f.enrollmentId && item.definition.unitType === 'NIGHT',
    );
    expect(account).toBeDefined();
    const before = balances(account!);
    await hr.call(
      'POST',
      `${api}/holds`,
      {
        personId: f.personId,
        roomTypeId: f.roomTypeId,
        checkIn: date(50),
        checkOut: date(53),
        adults: 2,
        children: 0,
        channel: 'BACKOFFICE',
      },
      { expected: 403 },
    );
    const after = (
      await hr.call<{ items: S<'EntitlementAccount'>[] }>(
        'GET',
        `/api/v1/people/${f.personId}/entitlements?asOf=${date(50)}`,
      )
    ).data.items.find((item) => item.id === account!.id);
    expect(after).toBeDefined();
    expect(balances(after!)).toEqual(before);
    recordEvidence('lodging-hr-boundary', {
      runId: cohort.runId,
      personId: f.personId,
      accountId: account!.id,
      reservationAttemptStatus: 403,
      balanceUnchanged: true,
    });
  } finally {
    await hr.close();
  }
});

test('dual-role staff member keeps member and backoffice lenses separate', async () => {
  test.setTimeout(45_000);
  const cohort = readCohort();
  const context = await request.newContext();
  const member = new HostedActor(context, 'member');
  try {
    await member.login('staff.member');
    const own = (await member.call<S<'MyPerson'>>('GET', '/api/v1/me/person')).data;
    expect(own.person.id).toBeTruthy();
    expect(own.person.id).not.toBe(cohort.lodging.personId);
    const memberView = (
      await member.call<{ tenants: { permissions: string[] }[] }>('GET', '/api/v1/me')
    ).data;
    const memberPermissions = memberView.tenants[0]!.permissions;
    expect(memberPermissions).toContain('accommodation.booking.create');
    expect(memberPermissions).not.toContain('health.medical_report.review');
    const foreignWallet = await member.call(
      'GET',
      `/api/v1/people/${cohort.lodging.personId}/entitlements`,
      undefined,
      { expected: 404 },
    );
    const backoffice = await context.get(`${origin}/api/v1/me`, {
      headers: {
        'X-Kapsora-App': 'backoffice',
        'X-Tenant-ID': cohort.tenantId,
      },
    });
    expect(backoffice.status()).toBe(200);
    const staffView = (await backoffice.json()) as { tenants: { permissions: string[] }[] };
    const staffPermissions = staffView.tenants[0]!.permissions;
    expect(staffPermissions).toContain('health.medical_report.review');
    expect(staffPermissions).not.toContain('accommodation.booking.create');
    recordEvidence('lodging-dual-role-boundary', {
      runId: cohort.runId,
      ownPersonId: own.person.id,
      foreignPersonId: cohort.lodging.personId,
      memberForeignWalletStatus: foreignWallet.status,
      memberBookingCreate: true,
      backofficeMedicalReview: true,
      backofficeBookingCreate: false,
    });
  } finally {
    await member.close();
  }
});

test('fresh member books, cancels, stays and conserves nights through member and desk UIs', async ({
  browser,
}) => {
  test.setTimeout(420_000);
  const cohort = await readCohort();
  const f = cohort.lodging;
  expect(cohort.today).toBe(date(0));
  expect(f.memberUsername, 'a new synthetic member login is required').toBeTruthy();
  expect(f.memberUsername).not.toBe('member.a');
  expect(f.personId).not.toBe(cohort.health.personId);

  const memberPage = await browser.newPage({
    locale: 'tr-TR',
    timezoneId: 'Europe/Istanbul',
    viewport: { width: 390, height: 844 },
  });
  const deskPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  memberPage.setDefaultTimeout(15_000);
  deskPage.setDefaultTimeout(15_000);
  const member = new HostedActor(memberPage.request, 'member', true);
  const desk = new HostedActor(deskPage.request, 'provider', true);
  const reviewer = new HostedActor(await request.newContext(), 'backoffice', true);
  const finance = new HostedActor(await request.newContext(), 'backoffice', true);
  const created: string[] = [];
  try {
    await member.login(f.memberUsername!);
    await desk.login('reservation.a');
    await reviewer.login('doctor.a');
    await finance.login('financial.reviewer');
    const me = (await member.call<S<'MyPerson'>>('GET', '/api/v1/me/person')).data;
    expect(me.person.id).toBe(f.personId);
    const foreignSearch = await member.call<{ code: string }>(
      'POST',
      `${api}/availability/search`,
      {
        personId: cohort.health.personId,
        propertyId: f.propertyId,
        checkIn: date(30),
        checkOut: date(33),
        adults: 2,
        children: 0,
      },
      { expected: 403 },
    );
    expect(foreignSearch.data.code).toBe('PERSON_SCOPE');
    await member.call('GET', `/api/v1/people/${cohort.health.personId}/entitlements`, undefined, {
      expected: 404,
    });
    const property = (
      await member.call<S<'PropertyPage'>>('GET', `${api}/properties?status=ACTIVE&limit=100`)
    ).data.items.find((item) => item.id === f.propertyId);
    expect(property).toBeDefined();

    const accountAt = async (at: string) =>
      (
        await member.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${f.personId}/entitlements?asOf=${at}`,
        )
      ).data.items.find(
        (account) =>
          account.enrollmentId === f.enrollmentId && account.definition.unitType === 'NIGHT',
      );
    const inventoryAt = async (checkIn: string, checkOut: string) =>
      (
        await desk.call<S<'RoomTypeInventoryRange'>>(
          'GET',
          `${api}/room-types/${f.roomTypeId}/inventory?from=${checkIn}&to=${date(
            Math.round(
              (Date.parse(`${checkOut}T12:00:00Z`) - Date.parse(`${cohort.today}T12:00:00Z`)) /
                86_400_000,
            ) - 1,
          )}`,
        )
      ).data.days;
    const booking = async (id: string) =>
      (await member.call<S<'Booking'>>('GET', `${api}/bookings/${id}`)).data;
    const approve = async (id: string) => {
      await expect.poll(async () => (await booking(id)).serviceRequestId).toBeTruthy();
      const current = await booking(id);
      expect(current.status).toBe('PENDING_APPROVAL');
      const path = `/api/v1/service-requests/${current.serviceRequestId}`;
      const review = await reviewer.call<S<'ServiceRequest'>>('GET', path);
      expect(review.data.status).toBe('PENDING_REVIEW');
      await reviewer.call(
        'POST',
        `${path}/approve`,
        { reasonCode: 'HOSTED_SYNTHETIC_LODGING' },
        { etag: review.etag },
      );
      await expect
        .poll(async () => (await booking(id)).status, { timeout: 45_000 })
        .toBe('CONFIRMED');
    };
    const reserve = async (checkIn: string, checkOut: string) => {
      const search = (
        await member.call<S<'AvailabilitySearchResult'>>('POST', `${api}/availability/search`, {
          propertyId: f.propertyId,
          checkIn,
          checkOut,
          adults: 2,
          children: 0,
        })
      ).data;
      expect(search.personId).toBe(f.personId);
      expect(search.nights).toBe(3);
      expect(search.eligible).toBe(true);
      const room = search.results.find((item) => item.roomType.id === f.roomTypeId);
      expect(room?.quote).toBeTruthy();
      expect(room!.available).toBeGreaterThan(0);
      expect(
        micro(room!.quote!.memberAmount),
        'hosted acceptance must not create a member payment',
      ).toBe(0n);
      expect(micro(room!.quote!.payerAmount) + micro(room!.quote!.memberAmount)).toBe(
        micro(room!.quote!.totalAmount),
      );
      const beforeAccount = await accountAt(checkIn);
      expect(beforeAccount).toBeDefined();
      expect(micro(beforeAccount!.available)).toBeGreaterThanOrEqual(3_000_000n);
      const beforeInventory = await inventoryAt(checkIn, checkOut);
      expect(beforeInventory).toHaveLength(3);
      const row = await searchInUI(
        memberPage,
        f.propertyId,
        room!.roomType.name,
        checkIn,
        checkOut,
      );
      const displayedAmount = (await row.getByTestId('room-member-amount').textContent())!.trim();
      await row.getByRole('button').last().click({ timeout: 15_000 });
      process.stdout.write('[local lodging] room selected\n');
      await expect(memberPage.getByTestId('receipt-member-amount')).toHaveText(displayedAmount);
      await memberPage.screenshot({
        path: 'tmp/local-lodging-acceptance/selected-room.png',
        fullPage: true,
      });
      process.stdout.write('[local lodging] receipt amount matched\n');
      const holdResponse = memberPage.waitForResponse(
        (response) =>
          new URL(response.url()).pathname === `${api}/holds` &&
          response.request().method() === 'POST',
      );
      await memberPage.getByRole('button', { name: /^Oday/ }).click();
      const heldResponse = await holdResponse;
      expect(heldResponse.status()).toBe(201);
      const held = (await heldResponse.json()) as S<'Booking'>;
      created.push(held.id);
      recordEvidence(`lodging-member-hold-${created.length}`, {
        runId: cohort.runId,
        personId: f.personId,
        propertyId: f.propertyId,
        bookingId: held.id,
        checkIn,
        checkOut,
        status: held.status,
      });
      expect(held.personId).toBe(f.personId);
      expect(held.roomTypeId).toBe(f.roomTypeId);
      expect(held.status).toBe('HOLD');
      expect(held.quoteSnapshot.coveredNights).toBe(3);
      expect(balances((await accountAt(checkIn))!)).toEqual([
        micro(beforeAccount!.available) - 3_000_000n,
        micro(beforeAccount!.reserved) + 3_000_000n,
        micro(beforeAccount!.consumed),
      ]);
      expect(counts(await inventoryAt(checkIn, checkOut))).toEqual(
        beforeInventory.map((day) => [
          day.stayDate,
          day.capacity,
          day.held + 1,
          day.confirmed,
          day.available - 1,
        ]),
      );
      await expect(memberPage.getByTestId('booking-status')).toBeVisible();
      const confirmation = memberPage.waitForResponse(
        (response) =>
          new URL(response.url()).pathname === `${api}/bookings/${held.id}/confirm` &&
          response.request().method() === 'POST',
      );
      await memberPage.getByTestId('confirm-button').click();
      const confirmedResponse = await confirmation;
      if (confirmedResponse.status() === 403) {
        const error = await confirmedResponse.json();
        expect(error.code).toBe('STEP_UP_REQUIRED');
        const dialog = memberPage.getByRole('dialog');
        await expect(dialog).toBeVisible();
        await dialog
          .locator('input[type="password"]')
          .fill(process.env['KAPSORA_CHECK_DEMO_PASSWORD']!);
        await dialog.getByRole('button', { name: /doÄŸrula/i }).click();
        await expect(dialog).toBeHidden();
      } else expect(confirmedResponse.status()).toBe(200);
      await approve(held.id);
      expect(counts(await inventoryAt(checkIn, checkOut))).toEqual(
        beforeInventory.map((day) => [
          day.stayDate,
          day.capacity,
          day.held,
          day.confirmed + 1,
          day.available - 1,
        ]),
      );
      return {
        id: held.id,
        beforeAccount: beforeAccount!,
        beforeInventory,
        reservationId: held.entitlementReservationId!,
      };
    };

    // Future cancellation proves that all three held nights and occupied room nights return.
    const futureIn = date(30),
      futureOut = date(33);
    const cancelled = await reserve(futureIn, futureOut);
    const preview = (
      await member.call<S<'CancellationPreview'>>(
        'POST',
        `${api}/bookings/${cancelled.id}/cancellation-preview`,
      )
    ).data;
    expect(preview.quote.free).toBe(true);
    expect(micro(preview.quote.feeAmount)).toBe(0n);
    expect(preview.quote.releasedNights).toBe(3);
    const result = (
      await member.call<S<'CancellationResult'>>('POST', `${api}/bookings/${cancelled.id}/cancel`)
    ).data;
    expect(result.booking.status).toBe('CANCELLED');
    expect(balances((await accountAt(futureIn))!)).toEqual(balances(cancelled.beforeAccount));
    expect(counts(await inventoryAt(futureIn, futureOut))).toEqual(
      counts(cancelled.beforeInventory),
    );
    const ledger = (
      await member.call<S<'LedgerPage'>>(
        'GET',
        `/api/v1/entitlement-accounts/${cancelled.beforeAccount.id}/ledger?limit=100`,
      )
    ).data;
    const movements = ledger.items.filter((item) => item.reservationId === cancelled.reservationId);
    expect(movements.map((item) => item.movementType).sort()).toEqual(['RELEASE', 'RESERVE']);
    expect(movements.reduce((sum, item) => sum + micro(item.deltaAvailable), 0n)).toBe(0n);
    expect(movements.reduce((sum, item) => sum + micro(item.deltaReserved), 0n)).toBe(0n);
    await recordEvidence('lodging-cancel', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      bookingId: cancelled.id,
      status: 'CANCELLED',
      ledgerMovementTypes: movements.map((item) => item.movementType).sort(),
    });

    // Same-day checkout has a real one-night minimum; the other two nights return.
    const arrived = await reserve(date(0), date(3));
    const current = await booking(arrived.id);
    expect(current.checkIn).toBe(cohort.today);
    await memberPage.goto(`${origin}/uye/bookings/${arrived.id}`);
    await memberPage.getByRole('button', { name: /kuponu gÃ¶ster/i }).click();
    const token = (await memberPage.getByTestId('voucher-token').textContent())!.trim();
    expect(token).toBeTruthy();
    await memberPage.getByRole('button', { name: /kodu gizle/i }).click();
    await expect(memberPage.getByTestId('voucher-token')).toHaveCount(0);
    await deskPage.goto(`${origin}/portal/lodging/desk`);
    const arrival = deskPage.getByTestId('arrival-row').filter({ hasText: current.reference });
    await expect(arrival).toBeVisible();
    await arrival.locator(`input[name="token-${arrived.id}"]`).fill(token);
    const checkInResponse = deskPage.waitForResponse(
      (response) => new URL(response.url()).pathname === `${api}/bookings/${arrived.id}/check-in`,
    );
    await arrival.locator('button[type="submit"]').click();
    expect((await checkInResponse).status()).toBe(200);
    await expect.poll(async () => (await booking(arrived.id)).status).toBe('CHECKED_IN');
    const departure = deskPage.getByTestId('departure-row').filter({ hasText: current.reference });
    await expect(departure).toBeVisible();
    const checkOutResponse = deskPage.waitForResponse(
      (response) => new URL(response.url()).pathname === `${api}/bookings/${arrived.id}/check-out`,
    );
    await departure.getByRole('button').click();
    expect((await checkOutResponse).status()).toBe(200);
    const completed = await booking(arrived.id);
    expect(completed.status).toBe('COMPLETED');
    expect(completed.actualNights).toBe(1);
    const after = (await accountAt(date(0)))!;
    expect(balances(after)).toEqual([
      micro(arrived.beforeAccount.available) - 1_000_000n,
      micro(arrived.beforeAccount.reserved),
      micro(arrived.beforeAccount.consumed) + 1_000_000n,
    ]);
    expect(counts(await inventoryAt(date(0), date(3)))).toEqual(
      arrived.beforeInventory.map((day, i) => [
        day.stayDate,
        day.capacity,
        day.held,
        day.confirmed + (i === 0 ? 1 : 0),
        day.available - (i === 0 ? 1 : 0),
      ]),
    );
    const claims = () =>
      finance.call<S<'ClaimPage'>>(
        'GET',
        `/api/v1/claims?personId=${f.personId}&providerOrganizationId=${f.providerOrganizationId}` +
          `&serviceDateFrom=${cohort.today}&serviceDateTo=${cohort.today}&limit=100`,
      );
    await expect
      .poll(
        async () =>
          (await claims()).data.items.filter(
            (claim) => claim.sourceType === 'BOOKING' && claim.sourceId === arrived.id,
          ).length,
        { timeout: 45_000 },
      )
      .toBe(1);
    const claim = (await claims()).data.items.find(
      (item) => item.sourceType === 'BOOKING' && item.sourceId === arrived.id,
    )!;
    const claimPath = `/api/v1/claims/${claim.id}`;
    let reviewed = await finance.call<S<'Claim'>>('GET', claimPath);
    expect(reviewed.data.status).toBe('PENDING_FINANCIAL');
    expect(reviewed.data.lines).toHaveLength(1);
    expect(reviewed.data.lines[0]!.decision?.decision).toBe('APPROVED');
    reviewed = await finance.call<S<'Claim'>>(
      'POST',
      `${claimPath}/approve`,
      { reasonCode: 'HOSTED_SYNTHETIC_LODGING' },
      { etag: reviewed.etag },
    );
    expect(reviewed.data.status).toBe('APPROVED');
    const readiness = (
      await finance.call<S<'ClaimInvoiceReadiness'>>('GET', `${claimPath}/invoice-readiness`)
    ).data;
    expect(readiness.ready).toBe(true);
    expect(micro(readiness.memberTotal)).toBe(0n);
    await recordEvidence('lodging-stay', {
      runId: cohort.runId,
      personId: f.personId,
      propertyId: f.propertyId,
      bookingId: arrived.id,
      claimId: claim.id,
      status: completed.status,
      actualNights: completed.actualNights,
      claimStatus: reviewed.data.status,
      invoiceReady: readiness.ready,
      reservedNightDelta: '-3+2',
      consumedNightDelta: '+1',
    });
  } finally {
    // A completed stay is retained as auditable evidence. A failed unfinished hold is
    // released only when it belongs to this run; no financial compensation is invented.
    for (const id of created) {
      try {
        const current = (await member.call<S<'Booking'>>('GET', `${api}/bookings/${id}`)).data;
        if (['HOLD', 'PENDING_APPROVAL'].includes(current.status))
          await member.call('POST', `${api}/bookings/${id}/release`);
      } catch {
        /* Preserve the primary failure and run-specific IDs in test output. */
      }
    }
    await Promise.allSettled([
      member.close(),
      desk.close(),
      reviewer.close(),
      finance.close(),
      memberPage.close(),
      deskPage.close(),
    ]);
  }
});
