import { randomUUID } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { HostedActor, fixtureDirectory, origin } from './composed-medigap-local-support';

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_REAL_API'] !== '1' || !process.env['KAPSORA_COMPOSED_FIXTURE'],
  'requires a disposable local panel fixture',
);

test('provision a fresh synthetic PHYSIO enrollment', async ({ playwright }) => {
  if (new URL(origin).hostname !== '127.0.0.1') throw new Error('loopback fixture required');
  const config = JSON.parse(readFileSync(join(fixtureDirectory, 'config.json'), 'utf8')) as {
    programId: string;
    planId: string;
    sponsorOrganizationId: string;
    providerOrganizationId: string;
    tenantId: string;
  };
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
    new Date(),
  );
  const runId = randomUUID();
  const admin = new HostedActor(await playwright.request.newContext(), 'backoffice');
  try {
    await admin.login('admin.a');
    const person = await admin.call<{ id: string }>(
      'POST',
      '/api/v1/people',
      { firstName: 'Melis', lastName: `Composed${runId.slice(0, 8)}` },
      { expected: 201 },
    );
    const personPath = `/api/v1/people/${person.data.id}`;
    const membership = await admin.call<{ id: string }>(
      'POST',
      personPath + '/memberships',
      {
        sponsorOrganizationId: config.sponsorOrganizationId,
        membershipType: 'EMPLOYEE',
        validFrom: today,
      },
      { expected: 201 },
    );
    const enrollment = await admin.call<{ id: string }>(
      'POST',
      personPath + '/enrollments',
      { sponsorMembershipId: membership.data.id, planId: config.planId, validFrom: today },
      { expected: 201 },
    );
    await expect
      .poll(
        async () => {
          const wallet = await admin.call<{
            items: { definition: { code: string }; enrollmentId: string }[];
          }>('GET', personPath + `/entitlements?asOf=${today}`);
          return wallet.data.items.some(
            (item) =>
              item.enrollmentId === enrollment.data.id && item.definition.code === 'PHYSIO_SESSION',
          );
        },
        { timeout: 30_000 },
      )
      .toBe(true);
    writeFileSync(
      join(fixtureDirectory, 'cohort.json'),
      JSON.stringify({
        runId,
        today,
        tenantId: config.tenantId,
        health: {
          personId: person.data.id,
          enrollmentId: enrollment.data.id,
          programId: config.programId,
          providerOrganizationId: config.providerOrganizationId,
        },
      }),
    );
  } finally {
    await admin.close();
  }
});
