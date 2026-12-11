import { randomUUID } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';

const origin = 'http://127.0.0.1:5181';
const password = process.env['KAPSORA_SEED_DEMO_PASSWORD'] ?? '';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_ONBOARDING_CLOSEOUT'] !== '1' ||
    process.env['E2E_REAL_API'] !== '1' ||
    process.env['E2E_EXISTING_UI_URL'] !== origin ||
    !password,
  'dedicated local onboarding closeout only',
);

async function login(page: Page, username: string, secret: string, member = false) {
  await page.goto(origin + (member ? '/uye/' : '/'));
  await page.getByLabel(/Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill(secret);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/session/login',
  );
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  expect((await response).status()).toBe(200);
  await expect(page).not.toHaveURL(/\/auth\/login/);
}

async function change(page: Page, current: string, next: string) {
  await page.goto(origin + '/uye/auth/password');
  await page.getByLabel('Mevcut parola').fill(current);
  await page.getByLabel('Yeni parola', { exact: true }).fill(next);
  await page.getByLabel('Yeni parolayı doğrula').fill(next);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/session/password',
  );
  await page.getByRole('button', { name: 'Parolayı değiştir', exact: true }).click();
  expect((await response).status()).toBe(204);
  await expect(page).not.toHaveURL(/\/auth\/password/);
}

test('restore new member password and cancel abandoned pending invitation', async ({ browser }) => {
  test.setTimeout(120_000);
  const fixture = JSON.parse(
    readFileSync('tmp/completion-20261110/local-onboarding-ui.json', 'utf8'),
  ) as { origin: string; stage: string; ids: { loginHandle: string; personId: string } };
  const reviewers = JSON.parse(
    readFileSync('tmp/completion-20261110/local-onboarding-reviewers.json', 'utf8'),
  ) as { checker: string; origin: string };
  expect(fixture.origin).toBe(origin);
  expect(fixture.stage).toBe('passed');
  expect(reviewers.origin).toBe(origin);
  const member = await browser.newPage({ viewport: { width: 390, height: 844 } });
  const checker = await browser.newPage();
  const temporary = `${password}-${randomUUID()}`;
  const invitationId = '01a1c6a6-5fff-7030-bca9-bc4c2ec33155';
  const personId = '01a1c6a6-59a5-7273-97fa-22748f27321c';
  let changed = false;
  let stage = 'start';
  const save = () =>
    writeFileSync(
      'tmp/completion-20261110/local-onboarding-closeout.json',
      JSON.stringify(
        { origin, stage, memberPersonId: fixture.ids.personId, invitationId, personId },
        null,
        2,
      ),
    );
  try {
    if (process.env['E2E_LOCAL_ONBOARDING_CANCEL_ONLY'] !== '1') {
      await login(member, fixture.ids.loginHandle, password, true);
      await change(member, password, temporary);
      changed = true;
      stage = 'password changed';
      save();
      await change(member, temporary, password);
      changed = false;
      stage = 'password restored';
      save();
      const verification = await browser.newPage({ viewport: { width: 390, height: 844 } });
      try {
        await login(verification, fixture.ids.loginHandle, password, true);
        await expect(verification.getByTestId('member-tabs')).toBeVisible();
      } finally {
        await verification.close();
      }
      stage = 'restored login verified';
      save();
    }
    await login(checker, reviewers.checker, password);
    await checker.goto(origin + `/admin/member-invitations/${invitationId}`);
    const status = checker.getByText('Durum:', { exact: true }).locator('..');
    await expect(status).toBeVisible();
    if (!((await status.textContent()) ?? '').includes('İptal edildi')) {
      await expect(
        checker.getByRole('button', { name: 'Daveti iptal et', exact: true }),
      ).toBeVisible();
      const cancelled = checker.waitForResponse(
        (r) =>
          new URL(r.url()).pathname.endsWith(`/${invitationId}/cancel`) &&
          r.request().method() === 'POST' &&
          r.status() === 200,
      );
      await checker.getByRole('button', { name: 'Daveti iptal et', exact: true }).click();
      const dialog = checker.getByRole('dialog');
      await expect(dialog).toBeVisible();
      await dialog.getByLabel(/^Parola/).fill(password);
      await dialog.getByRole('button', { name: 'Doğrula' }).click();
      expect((await cancelled).status()).toBe(200);
    }
    await expect(status).toContainText('İptal edildi');
    stage = 'pending invitation cancelled';
    save();
  } finally {
    if (changed) {
      try {
        await change(member, temporary, password);
        stage = 'password restored after failure';
      } catch {
        stage = 'password restoration requires manual recovery';
      }
    }
    save();
    await Promise.allSettled([member.close(), checker.close()]);
  }
});
