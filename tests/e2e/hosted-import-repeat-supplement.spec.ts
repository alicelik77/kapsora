import { randomUUID } from 'node:crypto';
import { expect, request, test } from '@playwright/test';
import {
  HostedActor,
  origin,
  readCohort,
  recordEvidence,
  signIn,
} from './hosted-acceptance-support';

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    process.env['KAPSORA_COMPLETION_SUPPLEMENT'] !== '1',
  'explicit owned import supplement only',
);

test('same source member in two import versions matches one person without duplicate creation', async ({
  page,
}) => {
  test.setTimeout(180_000);
  const cohort = readCohort();
  const run = randomUUID().replaceAll('-', '');
  const surname = `Tekil${run.replace(/[^a-f]/g, '')}`;
  const columns =
    'source_record_id,first_name,middle_name,last_name,birth_date,sex_at_birth,tckn,member_no,employee_no,membership_type,principal_member_no,relationship,valid_from,valid_to,plan_code';
  const csv = `${columns}\nR-${run},Sentetik,,${surname},1990-01-01,FEMALE,,${run},,PRINCIPAL,,,2026-01-01,,\n`;
  const admin = new HostedActor(await request.newContext(), 'backoffice');
  const results: unknown[] = [];
  try {
    await admin.login('admin.a');
    await signIn(page, 'admin.a', 'backoffice');
    let expectedPersonId = '';
    for (const version of ['1', '2']) {
      await page.goto(origin + '/imports/new');
      await page.getByLabel(/Dosya \(CSV\)/).setInputFiles({
        name: `completion-${version}.csv`,
        mimeType: 'text/csv',
        buffer: Buffer.from(csv),
      });
      await page.getByLabel(/Sponsor kurum/).selectOption(cohort.sponsorOrganizationId);
      await page.getByLabel('Kaynak sistem', { exact: false }).fill('COMPLETION_IMPORT');
      await page.getByLabel('Kaynak sürümü', { exact: false }).fill(`${run}-${version}`);
      await page.getByRole('button', { name: 'Kaydet', exact: true }).click();
      const step = page.getByRole('dialog', { name: 'Parolanızı doğrulayın' });
      if (version === '1') {
        await expect(step).toBeVisible();
        await step.getByLabel(/^Parola/).fill(process.env['KAPSORA_CHECK_DEMO_PASSWORD']!);
        await step.getByRole('button', { name: 'Doğrula', exact: true }).click();
      }
      await expect(page).toHaveURL(/\/imports\/[0-9a-f-]{36}$/);
      const importId = page.url().split('/').at(-1)!;
      recordEvidence('completion-import-repeat', {
        runId: cohort.runId,
        run,
        currentImportId: importId,
        results,
        stage: 'uploaded',
      });
      const path = `/api/v1/imports/members/${importId}`;
      await expect
        .poll(async () => (await admin.call<{ status: string }>('GET', path)).data.status)
        .toBe('READY');
      await page.getByRole('button', { name: 'Uygula', exact: true }).click();
      await page
        .getByRole('dialog', { name: 'İçe aktarmayı uygula' })
        .getByRole('button', { name: 'Uygula', exact: true })
        .click();
      await expect
        .poll(async () => (await admin.call<{ status: string }>('GET', path)).data.status, {
          timeout: 45_000,
        })
        .toBe('APPLIED');
      const batch = (
        await admin.call<{
          counters: {
            created: number;
            updated: number;
            matched: number;
            invalid: number;
            conflict: number;
          };
        }>('GET', path)
      ).data;
      expect(batch.counters.created).toBe(version === '1' ? 1 : 0);
      expect(batch.counters.updated).toBe(0);
      expect(batch.counters.matched).toBe(version === '1' ? 0 : 1);
      expect(batch.counters.invalid).toBe(0);
      expect(batch.counters.conflict).toBe(0);
      const people = (
        await admin.call<{ items: { id: string; displayName: string }[] }>(
          'GET',
          `/api/v1/people?q=${surname}&limit=100`,
        )
      ).data.items;
      expect(people).toHaveLength(1);
      if (version === '1') expectedPersonId = people[0]!.id;
      expect(people[0]!.id).toBe(expectedPersonId);
      results.push({ version, importId, personId: expectedPersonId, counters: batch.counters });
    }
    recordEvidence('completion-import-repeat', {
      runId: cohort.runId,
      run,
      stage: 'passed',
      results,
    });
  } finally {
    await admin.close();
  }
});
