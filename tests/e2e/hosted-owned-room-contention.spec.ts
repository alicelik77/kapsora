import { randomUUID } from 'node:crypto';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { HostedActor, readCohort, recordEvidence } from './hosted-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const root = '/api/v1/accommodation';
test.skip(process.env['KAPSORA_HOSTED_WRITE'] !== '1' || !process.env['KAPSORA_HOSTED_COHORT']);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

function date(offset: number) {
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
    new Date(),
  );
  return new Date(Date.parse(`${today}T12:00:00Z`) + offset * 86_400_000)
    .toISOString()
    .slice(0, 10);
}

test('owned one-room allotment refuses a concurrent second hold and keeps queue scoped', async () => {
  test.setTimeout(180_000);
  const cohort = readCohort();
  const desk = new HostedActor(await request.newContext(), 'provider');
  const suffix = randomUUID().replaceAll('-', '').slice(0, 12).toUpperCase();
  const from = date(40),
    until = date(42);
  const receipt: Record<string, unknown> = { phase: 'STARTED', from, until };
  try {
    await desk.login('reservation.a');
    const source = (
      await desk.call<{ items: S<'RoomType'>[] }>(
        'GET',
        `${root}/properties/${cohort.lodging.propertyId}/room-types`,
      )
    ).data.items.find((item) => item.id === cohort.lodging.roomTypeId);
    expect(source).toBeDefined();
    const property = (
      await desk.call<S<'Property'>>(
        'POST',
        `${root}/properties`,
        {
          code: `ACROOM_${suffix}`,
          name: `Acceptance isolated room ${suffix}`,
          providerOrganizationId: cohort.lodging.providerOrganizationId,
          propertyType: 'HOTEL',
          timezone: 'Europe/Istanbul',
        } satisfies S<'CreateProperty'>,
        { expected: 201 },
      )
    ).data;
    receipt.propertyId = property.id;
    const room = (
      await desk.call<S<'RoomType'>>(
        'POST',
        `${root}/properties/${property.id}/room-types`,
        {
          code: `ONE_${suffix}`,
          name: `One room ${suffix}`,
          maxAdults: 2,
          maxOccupancy: 2,
          serviceDefinitionId: source!.serviceDefinitionId,
        } satisfies S<'CreateRoomType'>,
        { expected: 201 },
      )
    ).data;
    receipt.roomTypeId = room.id;
    await desk.call('PUT', `${root}/room-types/${room.id}/inventory`, {
      from,
      to: date(41),
      capacity: 1,
    });
    const search = async (personId: string) =>
      (
        await desk.call<S<'AvailabilitySearchResult'>>('POST', `${root}/availability/search`, {
          personId,
          propertyId: property.id,
          checkIn: from,
          checkOut: until,
          adults: 2,
          children: 0,
        })
      ).data;
    const first = await search(cohort.lodging.personId);
    const alternate = cohort.foreign as { personId: string };
    const second = await search(alternate.personId);
    expect(first.results.find((x) => x.roomType.id === room.id)?.quote).toBeTruthy();
    expect(second.results.find((x) => x.roomType.id === room.id)?.quote).toBeTruthy();
    receipt.phase = 'PREPARED';
    recordEvidence('owned-room-contention', receipt);
    const holdInput = (personId: string) => ({
      personId,
      roomTypeId: room.id,
      checkIn: from,
      checkOut: until,
      adults: 2,
      children: 0,
      channel: 'PROVIDER_PORTAL' as const,
    });
    const held = (
      await desk.call<S<'Booking'>>('POST', `${root}/holds`, holdInput(cohort.lodging.personId), {
        expected: 201,
      })
    ).data;
    receipt.firstBookingId = held.id;
    const rejected = await desk.call<{ code: string }>(
      'POST',
      `${root}/holds`,
      holdInput(alternate.personId),
      { expected: 409 },
    );
    expect(rejected.data.code).toBe('ROOM_UNAVAILABLE');
    receipt.secondHoldCode = rejected.data.code;
    const inventory = (
      await desk.call<S<'RoomTypeInventoryRange'>>(
        'GET',
        `${root}/room-types/${room.id}/inventory?from=${from}&to=${date(41)}`,
      )
    ).data.days;
    expect(inventory).toHaveLength(2);
    for (const row of inventory) expect([row.capacity, row.held, row.available]).toEqual([1, 1, 0]);
    const joined = (
      await desk.call<S<'WaitlistEntry'>>(
        'POST',
        `${root}/waitlist`,
        {
          personId: alternate.personId,
          propertyId: property.id,
          roomTypeId: room.id,
          checkIn: from,
          checkOut: until,
          adults: 2,
          children: 0,
        } satisfies S<'JoinWaitlistRequest'>,
        { expected: 201 },
      )
    ).data;
    receipt.waitlistId = joined.id;
    expect(joined.status).toBe('WAITING');
    const listed = (
      await desk.call<S<'WaitlistEntryList'>>(
        'GET',
        `${root}/waitlist?propertyId=${property.id}&limit=100`,
      )
    ).data.items;
    expect(listed.filter((x) => x.id === joined.id)).toHaveLength(1);
    const cancelled = (
      await desk.call<S<'WaitlistEntry'>>(
        'POST',
        `${root}/waitlist/${joined.id}/cancel`,
        {},
        { expected: 200 },
      )
    ).data;
    expect(cancelled.status).toBe('CANCELLED');
    const released = (
      await desk.call<S<'Booking'>>(
        'POST',
        `${root}/bookings/${held.id}/release`,
        {},
        { expected: 200 },
      )
    ).data;
    expect(released.status).toBe('CANCELLED');
    const cleared = (
      await desk.call<S<'RoomTypeInventoryRange'>>(
        'GET',
        `${root}/room-types/${room.id}/inventory?from=${from}&to=${date(41)}`,
      )
    ).data.days;
    for (const row of cleared) expect([row.capacity, row.held, row.available]).toEqual([1, 0, 1]);
    receipt.phase = 'PASS';
    recordEvidence('owned-room-contention', receipt);
  } catch (error) {
    receipt.phase = 'FAILED';
    receipt.failure = error instanceof Error ? error.message : String(error);
    recordEvidence('owned-room-contention', receipt);
    throw error;
  } finally {
    await desk.close();
  }
});
