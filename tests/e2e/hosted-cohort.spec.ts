import { randomUUID } from 'node:crypto';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { HostedActor, recordEvidence } from './hosted-acceptance-support';

test.use({ trace: 'off', video: 'off', screenshot: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1',
  'explicit hosted acceptance opt-in required',
);

test('hosted acceptance inventory', async ({ playwright }) => {
  test.setTimeout(120_000);
  const actor = new HostedActor(await playwright.request.newContext(), 'backoffice');
  const inventory: Record<string, unknown> = { checkedAt: new Date().toISOString() };
  try {
    await actor.login('admin.a');
    for (const [name, path] of Object.entries({
      me: '/api/v1/me',
      tenants: '/api/v1/tenants',
      programs: '/api/v1/programs?limit=100',
      organizations: '/api/v1/organizations/?limit=100',
      properties: '/api/v1/accommodation/properties?limit=100',
      providers: '/api/v1/providers?limit=100',
      services: '/api/v1/service-definitions?limit=100',
      roleOptions: '/api/v1/admin/role-assignment-options',
    })) {
      const result = await actor.call('GET', path, undefined, { expected: [200, 403, 404] });
      inventory[name] = { status: result.status, data: result.data };
    }
    const programs = (inventory.programs as { data: { items: { id: string }[] } }).data.items;
    for (const program of programs) {
      inventory['plans_' + program.id] = (
        await actor.call('GET', `/api/v1/programs/${program.id}/plans`)
      ).data;
    }
    const properties = (inventory.properties as { data: { items: { id: string }[] } }).data.items;
    for (const property of properties) {
      inventory['rooms_' + property.id] = (
        await actor.call('GET', `/api/v1/accommodation/properties/${property.id}/room-types`)
      ).data;
    }
    recordEvidence('inventory', inventory);
  } finally {
    await actor.close();
  }
});

test('hosted create owned synthetic people and enrollments', async ({ playwright }) => {
  test.setTimeout(150_000);
  test.skip(process.env['KAPSORA_CREATE_COHORT'] !== '1', 'explicit cohort creation only');
  const actor = new HostedActor(await playwright.request.newContext(), 'backoffice');
  const target = process.env['KAPSORA_HOSTED_COHORT']!;
  const plan = JSON.parse(
    readFileSync(process.env['KAPSORA_COHORT_PLAN']!, 'utf8').replace(/^\uFEFF/, ''),
  );
  const runId = `ACCEPT_${new Date().toISOString().slice(0, 10).replaceAll('-', '')}_${randomUUID().slice(0, 8).toUpperCase()}`;
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
    new Date(),
  );
  const cohort: Record<string, unknown> = existsSync(target)
    ? JSON.parse(readFileSync(target, 'utf8'))
    : { runId, today, ...plan };
  const save = () => writeFileSync(target, JSON.stringify(cohort, null, 2));
  save();
  try {
    await actor.login('admin.a');
    for (const section of ['health', 'lodging', 'foreign', 'reimbursement']) {
      const config = plan[section];
      const fixture: Record<string, unknown> = { ...config, ...(cohort[section] as object) };
      cohort[section] = fixture;
      const person = fixture.personId
        ? { data: { id: fixture.personId as string } }
        : await actor.call<{ id: string }>(
            'POST',
            '/api/v1/people',
            {
              firstName: 'Deneme',
              lastName: `${section}${runId.replaceAll('_', '')}`,
              birthDate: '1991-06-15',
              sexAtBirth: 'UNKNOWN',
            },
            { expected: 201 },
          );
      fixture.personId = person.data.id;
      save();
      const membership = fixture.membershipId
        ? { data: { id: fixture.membershipId as string } }
        : await actor.call<{ id: string }>(
            'POST',
            `/api/v1/people/${person.data.id}/memberships`,
            {
              sponsorOrganizationId: plan.sponsorOrganizationId,
              membershipType: 'EMPLOYEE',
              validFrom: today,
            },
            { expected: 201 },
          );
      fixture.membershipId = membership.data.id;
      save();
      const enrollment = fixture.enrollmentId
        ? { data: { id: fixture.enrollmentId as string } }
        : await actor.call<{ id: string }>(
            'POST',
            `/api/v1/people/${person.data.id}/enrollments`,
            {
              sponsorMembershipId: membership.data.id,
              planId: config.planId,
              validFrom: today,
              enrollmentReason: runId,
            },
            { expected: 201 },
          );
      fixture.enrollmentId = enrollment.data.id;
      save();
      const accounts = () =>
        actor.call<{ items: unknown[] }>(
          'GET',
          `/api/v1/people/${person.data.id}/entitlements?asOf=${today}`,
        );
      await expect
        .poll(async () => (await accounts()).data.items.length, { timeout: 60_000 })
        .toBeGreaterThan(0);
      const wallet = await accounts();
      fixture.initialEntitlements = wallet.data.items;
      save();
    }
  } finally {
    await actor.close();
  }
});

test('record owned import IDs without additional mutations', async ({ playwright }) => {
  const actor = new HostedActor(await playwright.request.newContext(), 'backoffice');
  try {
    await actor.login('admin.a');
    const directory = process.env['KAPSORA_ACCEPTANCE_OUTPUT']!;
    const receiptPath = directory + '/hosted-import.json';
    const receipt = JSON.parse(readFileSync(receiptPath, 'utf8'));
    const list = await actor.call<{
      items: { id: string; sourceVersion: string; status: string }[];
      nextCursor?: string;
    }>('GET', '/api/v1/imports/members?limit=100');
    const item = list.data.items.find((row) => row.sourceVersion === receipt.sourceVersion);
    expect(item).toBeDefined();
    expect(item!.status).toBe('APPLIED');
    recordEvidence('hosted-import', { ...receipt, importId: item!.id });
  } finally {
    await actor.close();
  }
});
