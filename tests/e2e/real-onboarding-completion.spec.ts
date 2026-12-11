import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request, test, type Page } from '@playwright/test';
import { Actor } from './real-api-actor';

const base = process.env['E2E_EXISTING_UI_URL'] ?? '';
const enabled = process.env['E2E_MEMBER_ONBOARDING_COMPLETION'] === '1';
const password = process.env['KAPSORA_SEED_DEMO_PASSWORD'] ?? '';
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(!enabled || base !== 'http://127.0.0.1:5181', 'dedicated local reviewer fixture only');

async function login(page: Page, username: string, app = '/') {
  await page.goto(base + app);
  await page.getByLabel(/Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill(password);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/session/login',
  );
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  expect((await response).status()).toBe(200);
  await expect(page).not.toHaveURL(/\/auth\/login/);
}
async function stepUp(page: Page) {
  const dialog = page.getByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await expect(dialog).toBeVisible();
  await dialog.getByLabel(/^Parola/).fill(password);
  await dialog.getByRole('button', { name: 'Doğrula', exact: true }).click();
  await expect(dialog).toBeHidden();
}

test('reviewed invitation creates a real member account with own-person access through the UI', async ({
  browser,
}) => {
  test.setTimeout(180_000);
  const manifest = JSON.parse(
    readFileSync('tmp/completion-20261110/local-onboarding-reviewers.json', 'utf8'),
  ) as { tenantId: string; origin: string; maker: string; checker: string };
  expect(manifest.origin).toBe(base);
  expect(manifest.maker).not.toBe(manifest.checker);
  const maker = await browser.newPage();
  const checker = await browser.newPage();
  const recipient = await browser.newPage({ viewport: { width: 390, height: 844 } });
  for (const page of [maker, checker, recipient]) page.setDefaultTimeout(15_000);
  const admin = new Actor(await request.newContext(), 'backoffice');
  const suffix = randomUUID().slice(0, 8);
  let stage = 'start';
  const ids: Record<string, string> = {};
  const save = () => {
    mkdirSync('tmp/completion-20261110', { recursive: true });
    writeFileSync(
      'tmp/completion-20261110/local-onboarding-ui.json',
      JSON.stringify(
        { stage, ids, origin: base, recipientCreatedByPublicInvitation: true },
        null,
        2,
      ),
    );
  };
  try {
    await admin.login('admin.a');
    const person = await admin.call<{ id: string; displayName: string }>(
      'POST',
      '/api/v1/people',
      { firstName: 'Sentetik', lastName: `Davet${suffix}` },
      { expected: 201 },
    );
    ids.personId = person.data.id;
    save();
    await login(maker, manifest.maker);
    await maker.goto(base + '/admin/member-invitations');
    await maker.getByLabel('Kişi ara', { exact: true }).fill(`Davet${suffix}`);
    const selection = maker.getByLabel(/^Seçilen kişi/);
    await expect(selection.locator(`option[value="${person.data.id}"]`)).toBeAttached();
    await selection.selectOption(person.data.id);
    await maker
      .getByLabel('Alıcının e-posta adresi', { exact: true })
      .fill(`onboard-${suffix}@example.invalid`);
    await maker
      .getByLabel('Kurum referansı (kimlik belgesi değil)', { exact: true })
      .fill(`ACCEPT-MAKER-${suffix}`);
    await maker.getByRole('checkbox').check();
    const created = maker.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === '/api/v1/admin/member-invitations' &&
        r.request().method() === 'POST' &&
        r.status() === 200,
    );
    await maker.getByRole('button', { name: 'Onaya gönder', exact: true }).click();
    await stepUp(maker);
    ids.invitationId = ((await (await created).json()) as { invitationId: string }).invitationId;
    stage = 'created';
    save();
    await expect(maker.getByRole('button', { name: 'Daveti onayla', exact: true })).toHaveCount(0);
    await login(checker, manifest.checker);
    await checker.goto(base + '/admin/member-invitations');
    await checker.getByRole('link', { name: person.data.displayName, exact: true }).click();
    await expect(checker.getByText(`onboard-${suffix}@example.invalid`)).toBeVisible();
    await checker
      .getByLabel('Kurum referansı (kimlik belgesi değil)', { exact: true })
      .fill(`ACCEPT-CHECKER-${suffix}`);
    await checker.getByRole('checkbox').check();
    const approved = checker.waitForResponse(
      (r) => new URL(r.url()).pathname.endsWith('/approve') && r.status() === 200,
    );
    await checker.getByRole('button', { name: 'Daveti onayla', exact: true }).click();
    await stepUp(checker);
    await approved;
    const handoff = checker.waitForResponse(
      (r) => new URL(r.url()).pathname.endsWith('/handoff') && r.status() === 200,
    );
    await checker.getByRole('button', { name: /Yeni.*göster/ }).click();
    await handoff;
    const code = await checker.getByTestId('member-invitation-proof').textContent();
    expect(Boolean(code)).toBe(true);
    await checker.goto(base + '/admin/member-invitations');
    await expect(checker.getByTestId('member-invitation-proof')).toHaveCount(0);
    stage = 'approved and handed off';
    save();
    await recipient.goto(base + '/invitation');
    await recipient.getByLabel('Davet kodu', { exact: true }).fill(code!);
    await recipient.getByRole('button', { name: 'Daveti görüntüle', exact: true }).click();
    const consent = recipient.getByTestId('invitation-new-consent');
    await expect(consent.getByTestId('member-confirmation')).toBeVisible();
    await consent.getByLabel('Adınız', { exact: true }).fill('Synthetic invited member');
    await consent.getByLabel('Parola belirleyin', { exact: true }).fill(password);
    await consent.getByRole('checkbox').check();
    const accepted = recipient.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/invitations/accept-new',
    );
    await consent.getByRole('button', { name: 'Hesap oluştur ve katıl', exact: true }).click();
    const acceptedResponse = await accepted;
    expect(acceptedResponse.status()).toBe(200);
    const result = (await acceptedResponse.json()) as {
      loginHandle: string;
      accessPending: boolean;
      membershipId: string;
    };
    expect(result.accessPending).toBe(false);
    ids.loginHandle = result.loginHandle;
    ids.membershipId = result.membershipId;
    stage = 'accepted';
    save();
    await login(recipient, result.loginHandle, '/uye/');
    await recipient.reload();
    const member = new Actor(await request.newContext(), 'member');
    try {
      await member.login(result.loginHandle);
      const self = await member.call<{ person: { id: string } }>('GET', '/api/v1/me/person');
      expect(self.data.person.id).toBe(person.data.id);
      await member.call('GET', '/api/v1/admin/member-invitations', undefined, { expected: 403 });
    } finally {
      await member.close();
    }
    stage = 'passed';
    save();
  } finally {
    save();
    // Clear proof-bearing pages before Playwright collects failure context.
    await Promise.allSettled([maker.close(), checker.close(), recipient.close(), admin.close()]);
  }
});
