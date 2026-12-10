import { mkdirSync, writeFileSync } from 'node:fs';
import {
  expect,
  test,
  type BrowserContext,
  type Page,
  type Response,
  type TestInfo,
} from '@playwright/test';

const origin = 'https://bioindex.net';
const password = process.env['KAPSORA_CHECK_DEMO_PASSWORD'];
const cohortId = '01a1cf25-e4fe-7abf-a693-b225b5bd2326';
const signedInboxId = '01a1cf25-998f-750d-b18f-a1155f1656c8';
const responseInboxId = '01a1cf25-c5fa-7a09-92b6-17986d90e5ac';
const mailboxId = '01a1cf25-bfad-7d2e-a0de-fca2f977b9af';

test.skip(process.env['KAPSORA_HOSTED_FISCAL_READONLY'] !== '1' || !password);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

async function guard(context: BrowserContext, attemptedWrites: string[]) {
  await context.route('**/*', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const method = request.method();
    if (
      url.origin !== origin ||
      (!['GET', 'HEAD', 'OPTIONS'].includes(method) &&
        !(method === 'POST' && /^\/api\/v1\/session\/(login|switch-tenant)$/.test(url.pathname)))
    ) {
      attemptedWrites.push(`${method} ${url.origin === origin ? url.pathname : 'external'}`);
      await route.abort('blockedbyclient');
      return;
    }
    await route.continue();
  });
}

async function login(page: Page, username: string) {
  expect((await page.goto(`${origin}/auth/login`))?.status()).toBe(200);
  await page.getByLabel(/^Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill(password!);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/session/login',
  );
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  const result = await response;
  expect(result.status(), `${username} login`).toBe(200);
  await expect(page).toHaveURL(origin + '/');
  const tour = page.getByTestId('onboarding-tour');
  if (await tour.isVisible().catch(() => false))
    await tour.getByRole('button', { name: 'Turu atla' }).click();
}

async function visit(
  page: Page,
  info: TestInfo,
  name: string,
  path: string,
  requiredGet: RegExp,
  expected: RegExp,
) {
  const observed: Array<{ path: string; status: number }> = [];
  const listener = (response: Response) => {
    const url = new URL(response.url());
    if (url.origin === origin && url.pathname.startsWith('/api/v1/'))
      observed.push({ path: url.pathname, status: response.status() });
  };
  page.on('response', listener);
  try {
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 844 });
      const document = await page.goto(origin + path, { waitUntil: 'domcontentloaded' });
      expect(document?.status(), `${name} document`).toBe(200);
      await expect(page).toHaveURL(origin + path);
      await expect(page.getByRole('main')).toContainText(expected, { timeout: 20_000 });
      await expect
        .poll(() => observed.some((r) => requiredGet.test(r.path) && r.status === 200))
        .toBe(true);
      await page.screenshot({
        path: info.outputPath(`${name}-${width}.png`),
        fullPage: true,
        animations: 'disabled',
      });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1),
        `${name} ${width} overflow`,
      ).toBe(true);
    }
  } finally {
    page.off('response', listener);
  }
  return observed;
}

test('hosted maker sees completed match, signature, ACK and mailbox', async ({ browser }, info) => {
  const attemptedWrites: string[] = [];
  const context = await browser.newContext({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  await guard(context, attemptedWrites);
  const page = await context.newPage();
  const evidence: Record<string, unknown> = { role: 'financial.reviewer', pages: {} };
  try {
    await login(page, 'financial.reviewer');
    const match = await visit(
      page,
      info,
      'matching',
      `/fiscal/mock-match-cohorts/${cohortId}`,
      new RegExp(`/api/v1/fiscal/mock-match-cohorts/${cohortId}$`),
      /Örnek belge grubu/,
    );
    await expect(page.getByRole('main')).toContainText(/Tamamlandı · 4 kaynaktan 4 işlendi/);
    for (const count of ['Eşleşti: 1', 'Belirsiz: 1', 'Bilinmeyen sağlayıcı: 1', 'Eşleşmedi: 1'])
      await expect(page.getByRole('main')).toContainText(count);
    const signature = await visit(
      page,
      info,
      'signed-inbox',
      `/fiscal/inbox/${signedInboxId}`,
      new RegExp(`/api/v1/fiscal/inbox/${signedInboxId}$`),
      /İmza/,
    );
    expect(
      signature.some((r) => r.path.endsWith('/signature-verification') && r.status === 200),
    ).toBe(true);
    const response = await visit(
      page,
      info,
      'ack-response',
      `/fiscal/inbox/${responseInboxId}`,
      new RegExp(`/api/v1/fiscal/inbox/${responseInboxId}$`),
      /Simülatör onayladı/,
    );
    await expect(page.getByTestId('fiscal-response-view')).toContainText(
      'Simülatör alındısı kaydedildi',
    );
    const mailbox = await visit(
      page,
      info,
      'mailbox',
      `/fiscal/mock-mailboxes/${mailboxId}`,
      new RegExp(`/api/v1/fiscal/mock-mailboxes/${mailboxId}$`),
      /Sentetik posta kutusu/,
    );
    evidence.pages = { match, signature, response, mailbox };
    await expect(page.getByRole('main')).toContainText(/test zaman/i);
    expect(attemptedWrites).toEqual([]);
  } finally {
    mkdirSync(info.outputDir, { recursive: true });
    writeFileSync(
      info.outputPath('receipt.json'),
      JSON.stringify({ ...evidence, attemptedWrites }, null, 2),
    );
    await context.close();
  }
});

test('hosted checker sees ACK but cannot mutate or enter matching', async ({ browser }, info) => {
  const attemptedWrites: string[] = [];
  const context = await browser.newContext({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  await guard(context, attemptedWrites);
  const page = await context.newPage();
  try {
    await login(page, 'payer.approver');
    await visit(
      page,
      info,
      'checker-ack',
      `/fiscal/inbox/${responseInboxId}`,
      new RegExp(`/api/v1/fiscal/inbox/${responseInboxId}$`),
      /Simülatör onayladı/,
    );
    await expect(page.getByTestId('fiscal-response-view')).toBeVisible();
    await expect(
      page.getByRole('button', {
        name: /Taslak oluştur|Sentetik yanıtı onayla|Simülatöre iletimi yinele/,
      }),
    ).toHaveCount(0);
    await page.goto(`${origin}/fiscal/mock-match-cohorts/${cohortId}`);
    await expect(page.getByRole('main')).not.toContainText('Belge sonuçları');
    expect(attemptedWrites).toEqual([]);
  } finally {
    await context.close();
  }
});
