import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { loadCandidatePreview, preservedDocumentHeaders } from './candidate-preview';

import { expect, test } from '@playwright/test';
import {
  HostedActor,
  recordEvidence,
  readCohort,
  signIn,
  origin,
} from './hosted-acceptance-support';

const REAL = process.env['KAPSORA_HOSTED_WRITE'] === '1';
test.use({ trace: 'off', video: 'off', screenshot: 'off' });
const PASSWORD = process.env['KAPSORA_CHECK_DEMO_PASSWORD']!;
test.skip(!REAL, 'requires the real seeded API and running worker');

test('hosted synthetic member import: step-up, invalid row review, apply and member list', async ({
  page,
}) => {
  test.setTimeout(90_000);
  const cohort = readCohort();
  const run = randomUUID().replaceAll('-', '');
  const surname = `Deneme${run.replace(/[^a-f]/g, '')}`;
  const columns =
    'source_record_id,first_name,middle_name,last_name,birth_date,sex_at_birth,tckn,member_no,employee_no,membership_type,principal_member_no,relationship,valid_from,valid_to,plan_code';
  // Source record IDs must be unique too: reusing one updates its existing member.
  const content =
    `${columns}\n` +
    `R1-${run},Sentetik,,${surname},1990-01-01,FEMALE,,${run}A,,PRINCIPAL,,,2026-01-01,,\n` +
    `R2-${run},Hatali,,${surname},not-a-date,FEMALE,,${run}B,,EMPLOYEE,,,2026-01-01,,\n`;

  await page.goto('/imports/new');
  await page.getByLabel(/Kullanıcı adı/).fill('admin.a');
  await page.getByLabel(/^Parola/).fill(PASSWORD);
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  await expect(page.getByText(/DEMO_A/)).toBeVisible();
  const previewVersion = process.env['KAPSORA_IMPORT_PREVIEW_VERSION'];
  if (previewVersion) {
    const preview = loadCandidatePreview(
      join(process.cwd(), 'dist/celikpanel', previewVersion, 'manifest.json'),
      previewVersion,
      process.cwd(),
    );
    const served: string[] = [];
    await page.route('**/*', async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      if (url.origin !== origin || request.method() !== 'GET' || url.pathname.startsWith('/api/'))
        return route.continue();
      const asset = preview.files.get(url.pathname);
      if (asset) {
        served.push(asset.sha256);
        return route.fulfill({ status: 200, contentType: asset.contentType, body: asset.bytes });
      }
      if (
        request.isNavigationRequest() &&
        /^\/(imports(?:\/new|\/[0-9a-f-]{36})?|people(?:\/[0-9a-f-]{36})?)$/.test(url.pathname)
      ) {
        const active = await route.fetch({ maxRedirects: 0 });
        expect(active.status()).toBe(200);
        const document = preview.documents.get('backoffice')!;
        served.push(document.sha256);
        await route.fulfill({
          status: 200,
          headers: preservedDocumentHeaders(active.headers()),
          body: document.bytes,
        });
        recordEvidence('import-candidate-preview', {
          version: preview.version,
          sourceSha256: preview.sourceSha256,
          manifestSha256: preview.manifestSha256,
          served,
          backend: origin,
          apiMocked: false,
          activeDeployment: false,
        });
        return;
      }
      return route.continue();
    });
  }
  await page.goto('/imports/new');
  await expect(page.getByRole('heading', { name: 'Dosya yükle', exact: true })).toBeVisible();
  await page.getByLabel(/Dosya \(CSV\)/).setInputFiles({
    name: `synthetic-${run}.csv`,
    mimeType: 'text/csv',
    buffer: Buffer.from(content),
  });
  await page.getByLabel(/Sponsor kurum/).selectOption({ label: 'Demo Sponsor Holding A.Ş.' });
  await page.getByLabel('Kaynak sistem', { exact: false }).fill('BROWSER_IMPORT_TEST');
  await page.getByLabel('Kaynak sürümü', { exact: false }).fill(run);
  await page.getByRole('button', { name: 'Kaydet', exact: true }).click();
  const stepUp = page.getByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await expect(stepUp).toBeVisible();
  await stepUp.getByLabel(/^Parola/).fill(PASSWORD);
  await stepUp.getByRole('button', { name: 'Doğrula', exact: true }).click();
  await expect(page).toHaveURL(/\/imports\/[0-9a-f-]{36}$/);
  const importId = page.url().split('/').at(-1);
  recordEvidence('hosted-import', {
    runId: cohort.runId,
    sourceVersion: run,
    importId,
    stage: 'UPLOADED',
  });
  await expect(page.getByText('İnceleme bekliyor', { exact: true })).toBeVisible();
  const row = page.getByRole('row').filter({ hasText: `Hatali ${surname}` });
  await expect(row).toBeVisible();
  await row.getByRole('button', { name: 'Atla', exact: true }).click();
  await page.getByRole('button', { name: 'Uygula', exact: true }).click();
  await page
    .getByRole('dialog', { name: 'İçe aktarmayı uygula' })
    .getByRole('button', { name: 'Uygula', exact: true })
    .click();
  const counters = page.getByTestId('import-counters');
  await expect(
    counters
      .locator('div')
      .filter({ has: page.locator('dt', { hasText: /^Oluşturulan$/ }) })
      .locator('dd'),
  ).toHaveText('1', { timeout: 30_000 });
  await expect(
    counters
      .locator('div')
      .filter({ has: page.locator('dt', { hasText: /^Atlanan$/ }) })
      .locator('dd'),
  ).toHaveText('1');
  await expect(page.getByText('Uygulandı', { exact: true }).first()).toBeVisible();

  await page
    .getByRole('navigation', { name: 'Ana menü' })
    .getByRole('link', { name: 'Hak Sahipleri', exact: true })
    .click();
  await page.getByRole('textbox', { name: /^Ad veya soyad ara/ }).fill(surname);
  await page.getByRole('button', { name: 'Ara', exact: true }).click();
  await expect(page.getByRole('link', { name: `Sentetik ${surname}`, exact: true })).toHaveCount(1);
  await expect(page.getByRole('link', { name: `Hatali ${surname}`, exact: true })).toHaveCount(0);
  recordEvidence('hosted-import', {
    runId: cohort.runId,
    sourceVersion: run,
    stage: 'APPLIED_AND_SEARCH_VERIFIED',
    importId,
    created: 1,
    skipped: 1,
  });
  await page.getByRole('button', { name: 'Kullanıcı menüsü', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Çıkış yap', exact: true }).click();
  await expect(page).toHaveURL(/\/auth\/logout/);
  await expect(page.getByRole('heading', { name: 'Oturum kapatıldı', exact: true })).toBeVisible();
  await page.goto('/people');
  await expect(page).toHaveURL(/\/auth\/login/);
});

test('resume owned hosted import after stale-version refusal', async ({ page }) => {
  test.setTimeout(120_000);
  const receipt = JSON.parse(
    readFileSync(join(process.env['KAPSORA_ACCEPTANCE_OUTPUT']!, 'hosted-import.json'), 'utf8'),
  );
  expect(receipt.runId).toBe(readCohort().runId);
  expect(receipt.importId).toMatch(/^[0-9a-f-]{36}$/);
  await signIn(page, 'admin.a', 'backoffice');
  await page.goto(`${origin}/imports/${receipt.importId}`);
  const counts = page.getByTestId('import-counters');
  await expect(counts).toBeVisible();
  const apply = page.getByRole('button', { name: 'Uygula', exact: true });
  if (await apply.isVisible()) {
    await apply.click();
    await page
      .getByRole('dialog', { name: 'İçe aktarmayı uygula' })
      .getByRole('button', { name: 'Uygula', exact: true })
      .click();
    const step = page.getByRole('dialog', { name: 'Parolanızı doğrulayın' });
    await expect(step).toBeVisible();
    await step.getByLabel(/^Parola/).fill(PASSWORD);
    await step.getByRole('button', { name: 'Doğrula', exact: true }).click();
  }
  await expect(
    counts
      .locator('div')
      .filter({ has: page.locator('dt', { hasText: /^Oluşturulan$/ }) })
      .locator('dd'),
  ).toHaveText('1', { timeout: 45_000 });
  await expect(
    counts
      .locator('div')
      .filter({ has: page.locator('dt', { hasText: /^Atlanan$/ }) })
      .locator('dd'),
  ).toHaveText('1');
  const actor = new HostedActor(page.request, 'backoffice');
  // Independent authenticated readback, with a fresh session after the browser mutation.
  await actor.login('admin.a');
  try {
    const batch = await actor.call<{
      status: string;
      counters: { created: number; skipped: number };
    }>('GET', `/api/v1/imports/members/${receipt.importId}`);
    expect(batch.data.status).toBe('APPLIED');
    expect(batch.data.counters).toMatchObject({ created: 1, skipped: 1 });
    recordEvidence('hosted-import', {
      ...receipt,
      stage: 'APPLIED_AFTER_REFRESH',
      created: 1,
      skipped: 1,
      originalDefect: 'row-decision/apply race retained separately',
    });
  } finally {
    await actor.close();
  }
});
