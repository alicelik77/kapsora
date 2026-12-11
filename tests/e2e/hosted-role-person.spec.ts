import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { HostedActor, readCohort } from './hosted-acceptance-support';

test.use({ trace: 'off', video: 'off', screenshot: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' || process.env['KAPSORA_ROLE_PERSON_CREATE'] !== '1',
);

test('create a separate hosted person for isolated role acceptance', async ({ playwright }) => {
  const cohort = readCohort();
  const path = 'tmp/hosted-role-acceptance/person.json';
  if (existsSync(path)) {
    const saved = JSON.parse(readFileSync(path, 'utf8')) as { runId: string; personId: string };
    expect(saved.runId).toBe(cohort.runId);
    expect(saved.personId).toMatch(/^[0-9a-f-]{36}$/);
    return;
  }
  const actor = new HostedActor(await playwright.request.newContext(), 'backoffice');
  try {
    await actor.login('admin.a');
    const created = await actor.call<{ id: string }>(
      'POST',
      '/api/v1/people',
      {
        firstName: 'Synthetic',
        lastName: `RoleMember${cohort.runId.replaceAll('_', '')}`,
        birthDate: '1991-06-15',
        sexAtBirth: 'UNKNOWN',
      },
      { expected: 201 },
    );
    writeFileSync(
      path,
      JSON.stringify({ runId: cohort.runId, personId: created.data.id }, null, 2),
    );
    expect(created.data.id).toMatch(/^[0-9a-f-]{36}$/);
  } finally {
    await actor.close();
  }
});
