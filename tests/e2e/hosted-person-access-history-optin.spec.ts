import { expect, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { origin, signIn } from './hosted-acceptance-support';

type PersonPage = components['schemas']['PersonPage'];
type AccessPage = components['schemas']['HealthAccessLogPage'];

const hostedOrigin = 'https://bioindex.net';
const runOptIn =
  process.env['E2E_HOSTED_PERSON_ACCESS_HISTORY'] === '1' &&
  process.env['E2E_REAL_API'] === '1' &&
  process.env['E2E_EXISTING_UI_URL'] === hostedOrigin &&
  origin === hostedOrigin;

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  !runOptIn,
  'Requires E2E_HOSTED_PERSON_ACCESS_HISTORY=1, E2E_REAL_API=1, and exact https://bioindex.net origin',
);

test('hosted person access history reads existing records and tenant audit without writes', async ({
  browser,
}, info) => {
  test.setTimeout(120_000);
  if (origin !== hostedOrigin || process.env['E2E_EXISTING_UI_URL'] !== hostedOrigin)
    throw new Error('Unexpected hosted origin');

  const context = await browser.newContext({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const page = await context.newPage();
  const blockedWrites: string[] = [];
  await context.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const method = request.method();
    const pathname = new URL(request.url()).pathname;
    const authPost =
      method === 'POST' &&
      ['/api/v1/session/login', '/api/v1/session/switch-tenant', '/api/v1/session/logout'].includes(
        pathname,
      );
    if (['GET', 'HEAD'].includes(method) || authPost) {
      await route.continue();
      return;
    }
    blockedWrites.push(`${method} ${pathname}`);
    await route.abort('blockedbyclient');
  });

  try {
    await signIn(page, 'admin.a', 'backoffice');

    const peopleResponsePromise = page.waitForResponse(
      (response) =>
        new URL(response.url()).origin === hostedOrigin &&
        new URL(response.url()).pathname === '/api/v1/people' &&
        response.request().method() === 'GET',
    );
    await page.goto(`${hostedOrigin}/people`);
    const peopleResponse = await peopleResponsePromise;
    expect(peopleResponse.status()).toBe(200);
    const people = (await peopleResponse.json()) as PersonPage;
    const personId = people.items[0]?.id;
    expect(personId).toMatch(/^[0-9a-f-]{36}$/);
    const tenantId = peopleResponse.request().headers()['x-tenant-id'];
    expect(tenantId).toMatch(/^[0-9a-f-]{36}$/);

    const accessURL = new URL('/api/v1/health-access-log', hostedOrigin);
    accessURL.searchParams.set('personId', personId!);
    accessURL.searchParams.set('limit', '100');
    const api = context.request;
    const headers = {
      Origin: hostedOrigin,
      Referer: `${hostedOrigin}/`,
      'X-Kapsora-App': 'backoffice',
      'X-Tenant-ID': tenantId!,
    };
    const apiFirstResponse = await api.get(accessURL.href, { headers, maxRedirects: 0 });
    expect(apiFirstResponse.status()).toBe(200);
    const firstPage = (await apiFirstResponse.json()) as AccessPage;
    const firstUniqueIds = new Set(firstPage.items.map((item) => item.id));
    expect(firstUniqueIds.size).toBe(firstPage.items.length);

    const firstUIResponsePromise = page.waitForResponse(
      (response) =>
        new URL(response.url()).origin === hostedOrigin &&
        new URL(response.url()).pathname === '/api/v1/health-access-log' &&
        new URL(response.url()).searchParams.get('personId') === personId &&
        response.request().method() === 'GET',
    );
    await page.goto(`${hostedOrigin}/people/${personId}?tab=accessLog`);
    const firstUIResponse = await firstUIResponsePromise;
    expect(firstUIResponse.status()).toBe(200);
    const firstUIPage = (await firstUIResponse.json()) as AccessPage;
    expect(firstUIPage.items.map((item) => item.id)).toEqual(
      firstPage.items.map((item) => item.id),
    );
    const panel = page.getByTestId('access-log-tab');
    await expect(panel).toBeVisible();
    const rows = panel.getByTestId('access-log-row');
    await expect(rows).toHaveCount(firstUniqueIds.size);

    let expectedVisibleCount = firstUniqueIds.size;
    if (firstPage.nextCursor) {
      const nextURL = new URL(accessURL.href);
      nextURL.searchParams.set('cursor', firstPage.nextCursor);
      const apiNextResponse = await api.get(nextURL.href, { headers, maxRedirects: 0 });
      expect(apiNextResponse.status()).toBe(200);
      const nextPage = (await apiNextResponse.json()) as AccessPage;
      const expectedIDs = new Set([
        ...firstPage.items.map((item) => item.id),
        ...nextPage.items.map((item) => item.id),
      ]);
      expectedVisibleCount = expectedIDs.size;

      const uiNextResponsePromise = page.waitForResponse(
        (response) =>
          new URL(response.url()).origin === hostedOrigin &&
          new URL(response.url()).pathname === '/api/v1/health-access-log' &&
          new URL(response.url()).searchParams.get('personId') === personId &&
          new URL(response.url()).searchParams.get('cursor') === firstPage.nextCursor &&
          response.request().method() === 'GET',
      );
      await panel.getByTestId('access-log-load-older').click();
      const uiNextResponse = await uiNextResponsePromise;
      expect(uiNextResponse.status()).toBe(200);
      const uiNextPage = (await uiNextResponse.json()) as AccessPage;
      expect(uiNextPage.items.map((item) => item.id)).toEqual(
        nextPage.items.map((item) => item.id),
      );
      await expect(rows).toHaveCount(expectedVisibleCount);
    } else {
      await expect(panel.getByTestId('access-log-load-older')).toHaveCount(0);
      await expect(rows).toHaveCount(expectedVisibleCount);
      await expect(panel.getByTestId('access-log-end')).toBeVisible();
    }

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(rows).toHaveCount(expectedVisibleCount);
    const helpButton = page.getByRole('button', {
      name: 'Yard\u0131m',
      exact: true,
    });
    await helpButton.click();
    const help = page.getByRole('dialog');
    await expect(help).toContainText('Ki\u015finin klinik eri\u015fim ge\u00e7mi\u015fi');
    await expect(help).toContainText('Eski kay\u0131tlar\u0131 y\u00fckle');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(
      true,
    );
    await help.screenshot({ path: info.outputPath('person-access-history-help-390.png') });
    await page.keyboard.press('Escape');

    const tenantAuditResponsePromise = page.waitForResponse(
      (response) =>
        new URL(response.url()).origin === hostedOrigin &&
        new URL(response.url()).pathname === '/api/v1/health-access-log' &&
        !new URL(response.url()).searchParams.has('personId') &&
        response.request().method() === 'GET',
    );
    await page.goto(`${hostedOrigin}/security`);
    const tenantAuditResponse = await tenantAuditResponsePromise;
    expect(tenantAuditResponse.status()).toBe(200);
    const security = page.getByTestId('health-access-log-page');
    await expect(security).toBeVisible();
    expect(blockedWrites).toEqual([]);
  } finally {
    await context.close();
  }
});
