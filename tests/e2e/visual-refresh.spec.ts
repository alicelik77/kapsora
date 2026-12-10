import { expect, test, type Page, type TestInfo } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Presentation checks use synthetic fixtures only');

async function enter(page: Page, path: string, account: string) {
  await page.goto(path);
  await signIn(page, account);
  await expect(page.getByRole('button', { name: 'Yardım', exact: true })).toBeVisible();
  const tour = page.getByTestId('onboarding-tour');
  if (
    await tour.waitFor({ state: 'visible', timeout: 1500 }).then(
      () => true,
      () => false,
    )
  ) {
    await tour.getByRole('button', { name: 'Turu atla', exact: true }).click();
  }
}

async function capture(page: Page, info: TestInfo, name: string, width: number, dark = false) {
  await page.setViewportSize({ width, height: width < 600 ? 844 : 960 });
  await page.emulateMedia({ colorScheme: dark ? 'dark' : 'light' });
  await expect(async () => {
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
      'page content must fit the viewport; tables may scroll inside their own container',
    ).toBe(true);
  }).toPass({ timeout: 5000 });
  await page.screenshot({
    path: info.outputPath(`${name}-${width}-${dark ? 'dark' : 'light'}.png`),
    animations: 'disabled',
  });
}

test('sign-in presents a readable form and demo choices on desktop and phone', async ({
  page,
}, info) => {
  await page.goto('/auth/login');
  await expect(page.getByLabel(/Kullanıcı adı/)).toBeVisible();
  await expect(page.getByTestId('demo-accounts')).toBeVisible();
  await capture(page, info, 'signin', 1440);
  await capture(page, info, 'signin', 900);
  await capture(page, info, 'signin', 390);
  await capture(page, info, 'signin', 390, true);
});

test('admin workspace keeps useful destinations and responsive navigation', async ({
  page,
}, info) => {
  await enter(page, '/', 'admin.a');
  await expect(page.getByTestId('dashboard')).toBeVisible();
  await expect(page.locator('[data-tour="home-people"]')).toBeVisible();
  await expect(page.locator('[data-tour="home-profile"]')).toBeVisible();
  await capture(page, info, 'admin-home', 1440);
  await capture(page, info, 'admin-home', 1440, true);
  await capture(page, info, 'admin-home', 900);
  await capture(page, info, 'admin-home', 390);
  await page.locator('[data-tour="navigation-toggle"]').click();
  const drawer = page.locator('#app-drawer');
  await expect(drawer).toBeVisible();
  await capture(page, info, 'admin-navigation', 390);
  await drawer.getByRole('link', { name: 'Hak Sahipleri', exact: true }).click();
  await expect(drawer).toBeHidden();
  await expect(page.getByTestId('person-table')).toBeVisible();
});

test('restricted HR workspace does not expose administrator actions', async ({ page }, info) => {
  await enter(page, '/', 'sponsor.hr');
  await expect(
    page
      .getByRole('navigation', { name: 'Ana menü' })
      .getByRole('link', { name: 'Yönetim', exact: true }),
  ).toHaveCount(0);
  await capture(page, info, 'hr-home', 1440);
});

test('person lookup keeps filters and real records legible', async ({ page }, info) => {
  await enter(page, '/people', 'admin.a');
  await page.locator('[data-tour="person-search"]').fill('Kaan Aydemir');
  await page.locator('[data-tour="person-search-submit"]').click();
  await expect(page.getByTestId('person-table')).toContainText('Kaan Aydemir');
  await capture(page, info, 'people', 1440);
  await capture(page, info, 'people', 390);
  await page
    .locator('[data-tour="person-result"]')
    .filter({ hasText: 'Kaan Aydemir' })
    .first()
    .click();
  await expect(page.locator('[data-tour="person-summary"]')).toBeVisible();
  await capture(page, info, 'person-detail', 390);
});

test('invoice review presents real decision controls without submitting a decision', async ({
  page,
}, info) => {
  await enter(page, '/billing/batches', 'financial.reviewer');
  await page.getByLabel('Durum', { exact: true }).selectOption('UNDER_REVIEW');
  await expect(page.locator('[data-tour="batch-result"]').first()).toBeVisible();
  await capture(page, info, 'batches', 1440);
  await page.locator('[data-tour="batch-result"]').first().click();
  await page.locator('[data-tour="invoice-decide"]').filter({ visible: true }).first().click();
  await expect(page.getByTestId('decision-form')).toBeVisible();
  await page.locator('[name="decision"]').scrollIntoViewIfNeeded();
  await capture(page, info, 'invoice-decision', 1440);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator('[name="decision"]').scrollIntoViewIfNeeded();
  await capture(page, info, 'invoice-decision', 390);
});

test('provider eligibility workspace shows the form and actual answer', async ({ page }, info) => {
  await enter(page, 'http://127.0.0.1:5198/eligibility', 'provider.a');
  await page.locator('[data-tour="member-search"]').fill('Sevgi');
  await page.locator('[data-tour="member-candidate"]').first().click();
  await page.locator('[data-tour="eligibility-service"]').selectOption({ index: 1 });
  await expect(page.locator('[data-tour="eligibility-result"]')).toBeVisible();
  await capture(page, info, 'provider-eligibility', 1440);
  await capture(page, info, 'provider-eligibility', 390);
});

test('member wallet preserves balances and reachable actions', async ({ page }, info) => {
  await enter(page, 'http://127.0.0.1:5197/', 'member.a');
  await expect(page.getByTestId('remaining-list')).toBeVisible();
  await expect(page.getByTestId('balance-available').first()).toContainText(/\d/);
  await capture(page, info, 'member-home', 1440);
  await capture(page, info, 'member-home', 390);
  await capture(page, info, 'member-home', 390, true);
  await page.getByTestId('home-reimbursements').click();
  await expect(page.getByTestId('new-reimbursement')).toBeVisible();
});
