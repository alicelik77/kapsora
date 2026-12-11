import { randomUUID } from 'node:crypto';
import { existsSync, writeFileSync } from 'node:fs';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const base = process.env['E2E_EXISTING_UI_URL'] ?? '';
const fixture = process.env['E2E_LOCAL_LODGING_COHORT'] ?? '';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_LODGING_CREATE'] !== '1' || !fixture,
  'explicit isolated local lodging cohort only',
);

test('create an isolated local synthetic member and lodging enrollment', async () => {
  test.setTimeout(90_000);
  expect(new URL(base).hostname).toMatch(/^(localhost|127\.0\.0\.1)$/);
  expect(existsSync(fixture), 'do not duplicate a persisted cohort').toBe(false);
  const actor = new Actor(await request.newContext(), 'backoffice', true);
  const kind =
    process.env['E2E_LOCAL_COHORT_KIND'] === 'reimbursement' ? 'reimbursement' : 'lodging';
  const runId = `ACCEPT_LOCAL_${randomUUID().slice(0, 8).toUpperCase()}`;
  const today = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Europe/Istanbul',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(new Date());
  const output: Record<string, unknown> = { runId, kind, today, origin: base };
  const save = () => writeFileSync(fixture, JSON.stringify(output, null, 2), { mode: 0o600 });
  save();
  try {
    await actor.login('admin.a');
    const programs = (await actor.call<S<'ProgramPage'>>('GET', '/api/v1/programs?limit=100')).data;
    const program = programs.items.find((item) => item.code === 'DEMO_BENEFIT');
    expect(program).toBeDefined();
    const plans = (
      await actor.call<{ items: S<'Plan'>[] }>('GET', `/api/v1/programs/${program!.id}/plans`)
    ).data;
    const plan = plans.items.find((item) => item.code === 'DEMO_STANDARD');
    expect(plan).toBeDefined();
    const properties = (
      await actor.call<S<'PropertyPage'>>(
        'GET',
        '/api/v1/accommodation/properties?status=ACTIVE&limit=100',
      )
    ).data;
    const property = properties.items.find((item) => item.code === 'DEMO_OTEL');
    expect(property).toBeDefined();
    const rooms = (
      await actor.call<{ items: S<'RoomType'>[] }>(
        'GET',
        `/api/v1/accommodation/properties/${property!.id}/room-types`,
      )
    ).data;
    const room = rooms.items.find((item) => item.code === 'STD');
    expect(room).toBeDefined();
    Object.assign(output, {
      tenantId: (
        await actor.call<{ items: { id: string; code: string }[] }>('GET', '/api/v1/tenants')
      ).data.items.find((item) => item.code === 'DEMO_A')!.id,
      programId: program!.id,
      planId: plan!.id,
      sponsorOrganizationId: program!.sponsorOrganizationId,
      propertyId: property!.id,
      roomTypeId: room!.id,
      providerOrganizationId: property!.providerOrganizationId,
    });
    save();
    const person = (
      await actor.call<S<'Person'>>(
        'POST',
        '/api/v1/people',
        {
          firstName: 'Deneme',
          lastName: `${kind === 'reimbursement' ? 'GeriOdeme' : 'Konaklama'}${runId.replaceAll('_', '')}`,
          birthDate: '1991-06-15',
          sexAtBirth: 'UNKNOWN',
        },
        { expected: 201 },
      )
    ).data;
    output.personId = person.id;
    save();
    const membership = (
      await actor.call<{ id: string }>(
        'POST',
        `/api/v1/people/${person.id}/memberships`,
        {
          sponsorOrganizationId: program!.sponsorOrganizationId,
          membershipType: 'EMPLOYEE',
          validFrom: today,
        },
        { expected: 201 },
      )
    ).data;
    output.membershipId = membership.id;
    save();
    const enrollment = (
      await actor.call<{ id: string }>(
        'POST',
        `/api/v1/people/${person.id}/enrollments`,
        {
          sponsorMembershipId: membership.id,
          planId: plan!.id,
          validFrom: today,
          enrollmentReason: runId,
        },
        { expected: 201 },
      )
    ).data;
    output.enrollmentId = enrollment.id;
    save();
    await expect
      .poll(
        async () =>
          (
            await actor.call<{ items: S<'EntitlementAccount'>[] }>(
              'GET',
              `/api/v1/people/${person.id}/entitlements?asOf=${today}`,
            )
          ).data.items.length,
        { timeout: 45_000 },
      )
      .toBeGreaterThan(0);
  } finally {
    await actor.close();
  }
});
