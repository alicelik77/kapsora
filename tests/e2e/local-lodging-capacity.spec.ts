import { readFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';
import { readCohort, recordEvidence } from './local-lodging-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const api = '/api/v1/accommodation';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_LODGING_CAPACITY'] !== '1',
  'explicit isolated local capacity run only',
);
function day(offset: number) {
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
  const raw = String(value),
    [whole, fraction = ''] = raw.replace(/^-/, '').split('.');
  return (
    (raw.startsWith('-') ? -1n : 1n) *
    (BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0')))
  );
}

test('one room admits one concurrent hold, then naturally offers its freed room to the waitlist', async () => {
  test.setTimeout(480_000);
  const cohort = readCohort(),
    f = cohort.lodging;
  const first = JSON.parse(readFileSync('tmp/local-lodging-acceptance/cohort.json', 'utf8')) as {
    runId: string;
    personId: string;
  };
  const second = JSON.parse(
    readFileSync('tmp/local-lodging-acceptance/reimbursement-cohort.json', 'utf8'),
  ) as { runId: string; personId: string };
  expect(first.runId).toMatch(/^ACCEPT_LOCAL_/);
  expect(second.runId).toMatch(/^ACCEPT_LOCAL_/);
  expect(first.personId).not.toBe(second.personId);
  expect(first.personId).not.toBe(f.personId);
  const checkIn = day(60),
    checkOut = day(62),
    lastNight = day(61);
  const desk = new Actor(await request.newContext(), 'provider', true);
  const doctor = new Actor(await request.newContext(), 'backoffice', true);
  let capacityBefore = 0,
    capacityChanged = false,
    holdId = '',
    waitlistId = '',
    offerId = '';
  try {
    await desk.login('reservation.a');
    await doctor.login('doctor.a');
    const inventory = async () =>
      (
        await desk.call<S<'RoomTypeInventoryRange'>>(
          'GET',
          `${api}/room-types/${f.roomTypeId}/inventory?from=${checkIn}&to=${lastNight}`,
        )
      ).data.days;
    const original = await inventory();
    expect(original).toHaveLength(2);
    expect(original.map((item) => [item.capacity, item.held, item.confirmed])).toEqual([
      [original[0]!.capacity, 0, 0],
      [original[0]!.capacity, 0, 0],
    ]);
    capacityBefore = original[0]!.capacity;
    expect(capacityBefore).toBeGreaterThan(1);
    await desk.call('PUT', `${api}/room-types/${f.roomTypeId}/inventory`, {
      from: checkIn,
      to: lastNight,
      capacity: 1,
    });
    capacityChanged = true;
    expect((await inventory()).map((item) => item.available)).toEqual([1, 1]);
    const search = async (personId: string) =>
      (
        await desk.call<S<'AvailabilitySearchResult'>>('POST', `${api}/availability/search`, {
          personId,
          propertyId: f.propertyId,
          checkIn,
          checkOut,
          adults: 2,
          children: 0,
        })
      ).data;
    for (const personId of [first.personId, second.personId]) {
      const result = await search(personId);
      const room = result.results.find((item) => item.roomType.id === f.roomTypeId);
      expect(result.eligible).toBe(true);
      expect(room?.available).toBe(1);
      expect(micro(room!.quote!.memberAmount)).toBe(0n);
    }
    const hold = (personId: string) =>
      desk.call<S<'Booking'> | S<'Problem'>>(
        'POST',
        `${api}/holds`,
        {
          personId,
          roomTypeId: f.roomTypeId,
          checkIn,
          checkOut,
          adults: 2,
          children: 0,
          channel: 'PROVIDER_PORTAL',
        },
        { expected: [201, 409], key: randomUUID() },
      );
    const outcomes = await Promise.all([hold(first.personId), hold(second.personId)]);
    expect(outcomes.map((item) => item.status).sort()).toEqual([201, 409]);
    const winnerIndex = outcomes.findIndex((item) => item.status === 201),
      loserIndex = 1 - winnerIndex;
    const winner = [first.personId, second.personId][winnerIndex]!;
    const loser = [first.personId, second.personId][loserIndex]!;
    const held = outcomes[winnerIndex]!.data as S<'Booking'>;
    holdId = held.id;
    recordEvidence('lodging-capacity', {
      runId: cohort.runId,
      checkIn,
      checkOut,
      holdId,
      winnerPersonId: winner,
      loserPersonId: loser,
      phase: 'HOLD',
    });
    expect((outcomes[loserIndex]!.data as S<'Problem'>).code).toBe('ROOM_UNAVAILABLE');
    expect((await inventory()).map((item) => [item.held, item.available])).toEqual([
      [1, 0],
      [1, 0],
    ]);
    const joined = (
      await desk.call<S<'WaitlistEntry'>>(
        'POST',
        `${api}/waitlist`,
        {
          personId: loser,
          propertyId: f.propertyId,
          roomTypeId: f.roomTypeId,
          checkIn,
          checkOut,
          adults: 2,
          children: 0,
        },
        { expected: 201 },
      )
    ).data;
    waitlistId = joined.id;
    recordEvidence('lodging-capacity', {
      runId: cohort.runId,
      checkIn,
      checkOut,
      holdId,
      waitlistId,
      winnerPersonId: winner,
      loserPersonId: loser,
      phase: 'WAITING',
    });
    expect(joined.status).toBe('WAITING');
    await desk.call('POST', `${api}/bookings/${holdId}/release`);
    expect((await inventory()).map((item) => [item.held, item.available])).toEqual([
      [0, 1],
      [0, 1],
    ]);
    const entry = async () =>
      (
        await desk.call<S<'WaitlistEntryList'>>(
          'GET',
          `${api}/waitlist?propertyId=${f.propertyId}&limit=100`,
        )
      ).data.items.find((item) => item.id === waitlistId);
    await expect
      .poll(async () => (await entry())?.status, { timeout: 360_000, intervals: [5_000] })
      .toBe('OFFERED');
    const offered = (await entry())!;
    offerId = offered.offeredBookingId!;
    expect(offered.offer?.status).toBe('HOLD');
    expect(offered.offer?.personId).toBe(loser);
    expect((await inventory()).map((item) => [item.held, item.available])).toEqual([
      [1, 0],
      [1, 0],
    ]);
    recordEvidence('lodging-capacity', {
      runId: cohort.runId,
      checkIn,
      checkOut,
      holdId,
      waitlistId,
      offerId,
      winnerPersonId: winner,
      loserPersonId: loser,
      phase: 'OFFERED',
    });
    const accepted = (
      await desk.call<S<'WaitlistEntry'>>('POST', `${api}/waitlist/${waitlistId}/accept`)
    ).data;
    expect(accepted.status).toBe('ACCEPTED');
    expect(accepted.offer?.status).toBe('PENDING_APPROVAL');
    const booking = async () =>
      (await desk.call<S<'Booking'>>('GET', `${api}/bookings/${offerId}`)).data;
    await expect.poll(async () => (await booking()).serviceRequestId).toBeTruthy();
    const current = await booking();
    const requestPath = `/api/v1/service-requests/${current.serviceRequestId}`;
    const review = await doctor.call<S<'ServiceRequest'>>('GET', requestPath);
    await doctor.call(
      'POST',
      `${requestPath}/approve`,
      { reasonCode: 'LOCAL_WAITLIST_REVIEW' },
      { etag: review.etag },
    );
    await expect.poll(async () => (await booking()).status, { timeout: 45_000 }).toBe('CONFIRMED');
    expect((await inventory()).map((item) => [item.confirmed, item.available])).toEqual([
      [1, 0],
      [1, 0],
    ]);
    const preview = (
      await desk.call<S<'CancellationPreview'>>(
        'POST',
        `${api}/bookings/${offerId}/cancellation-preview`,
      )
    ).data;
    expect(preview.quote.free).toBe(true);
    await desk.call('POST', `${api}/bookings/${offerId}/cancel`);
    expect((await booking()).status).toBe('CANCELLED');
    expect((await inventory()).map((item) => [item.held, item.confirmed, item.available])).toEqual([
      [0, 0, 1],
      [0, 0, 1],
    ]);
    recordEvidence('lodging-capacity', {
      runId: cohort.runId,
      checkIn,
      checkOut,
      holdId,
      waitlistId,
      offerId,
      winnerPersonId: winner,
      loserPersonId: loser,
      phase: 'CANCELLED',
      concurrentStatuses: [201, 409],
      naturalOffer: true,
      releasedNights: preview.quote.releasedNights,
    });
  } finally {
    if (offerId) {
      try {
        const current = (await desk.call<S<'Booking'>>('GET', `${api}/bookings/${offerId}`)).data;
        if (current.status === 'HOLD' || current.status === 'PENDING_APPROVAL')
          await desk.call('POST', `${api}/bookings/${offerId}/release`);
        else if (current.status === 'CONFIRMED') {
          const preview = (
            await desk.call<S<'CancellationPreview'>>(
              'POST',
              `${api}/bookings/${offerId}/cancellation-preview`,
            )
          ).data;
          if (preview.quote.free) await desk.call('POST', `${api}/bookings/${offerId}/cancel`);
        }
      } catch {
        /* Preserve the primary failure and journaled ID. */
      }
    }
    if (waitlistId) {
      try {
        await desk.call('POST', `${api}/waitlist/${waitlistId}/cancel`, undefined, {
          expected: [200, 409],
        });
      } catch {
        /* Entry may already be accepted. */
      }
    }
    if (holdId) {
      try {
        const current = (await desk.call<S<'Booking'>>('GET', `${api}/bookings/${holdId}`)).data;
        if (current.status === 'HOLD') await desk.call('POST', `${api}/bookings/${holdId}/release`);
      } catch {
        /* Preserve the primary failure. */
      }
    }
    if (capacityChanged) {
      try {
        await desk.call('PUT', `${api}/room-types/${f.roomTypeId}/inventory`, {
          from: checkIn,
          to: lastNight,
          capacity: capacityBefore,
        });
      } catch {
        /* Leave the isolated fixture for exact resume. */
      }
    }
    await Promise.allSettled([desk.close(), doctor.close()]);
  }
});
