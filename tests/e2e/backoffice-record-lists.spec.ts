import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic list navigation only');

test('review desk claim filters and detail return remain usable on desktop and phone', async ({
  page,
}, info) => {
  const writes: string[] = [];
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (
      url.pathname.startsWith('/api/v1/') &&
      !url.pathname.startsWith('/api/v1/session/') &&
      !['GET', 'HEAD', 'OPTIONS'].includes(request.method())
    )
      writes.push(url.pathname);
  });
  await page.goto('/claims');
  await signIn(page, 'financial.reviewer');
  const status = page.locator('select[name="status"]');
  await expect(page.getByTestId('claim-table')).toBeVisible();
  await expect(status.locator('option')).toHaveCount(15);
  const fixtureStatus = await page
    .getByTestId('claim-table')
    .locator('tbody tr')
    .first()
    .getAttribute('data-status');
  expect(fixtureStatus).toBeTruthy();
  await status.selectOption(fixtureStatus!);
  await expect(page).toHaveURL(new RegExp(`status=${fixtureStatus}`));
  await expect(page.getByTestId('claim-table').locator('tbody tr').first()).toHaveAttribute(
    'data-status',
    fixtureStatus!,
  );
  await page.screenshot({ path: info.outputPath('claims-desktop.png'), fullPage: true });

  await page.setViewportSize({ width: 390, height: 844 });
  const cards = page.getByTestId('claim-cards');
  await expect(cards).toBeVisible();
  await expect(page.getByTestId('claim-table')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(391);
  await page.screenshot({ path: info.outputPath('claims-phone.png'), fullPage: true });
  await cards.getByRole('link').first().click();
  await expect(page.getByTestId('claim-lines').first()).toHaveAttribute(
    'data-projection',
    'FINANCIAL',
  );
  await page.goBack();
  await expect(cards).toBeVisible();
  await expect(status).toHaveValue(fixtureStatus!);
  await expect(page).toHaveURL(new RegExp(`status=${fixtureStatus}`));
  expect(writes).toEqual([]);
});

test('payer desk lists keep URL filters and readable phone cards', async ({ page }, info) => {
  const writes: string[] = [];
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (
      url.pathname.startsWith('/api/v1/') &&
      !url.pathname.startsWith('/api/v1/session/') &&
      !['GET', 'HEAD', 'OPTIONS'].includes(request.method())
    )
      writes.push(url.pathname);
  });
  await page.goto('/billing/settlements');
  await signIn(page, 'financial.reviewer');
  for (const item of [
    { path: '/billing/settlements', key: 'settlement', status: 'PAID' },
    { path: '/billing/reimbursements', key: 'reimbursement', status: 'SUBMITTED' },
    { path: '/billing/batches', key: 'batch', status: 'SUBMITTED' },
    { path: '/billing/reconciliation', key: 'run', status: 'DIFFERENCES' },
  ]) {
    await page.getByTestId('billing-nav').locator(`a[href="${item.path}"]`).click();
    const list = page.getByTestId(`${item.key}-table`);
    await expect(list).toBeVisible();
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(list).toHaveJSProperty('tagName', 'TABLE');
    await page.screenshot({ path: info.outputPath(`${item.key}-desktop.png`), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(list).toHaveJSProperty('tagName', 'UL');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      391,
    );
    await page.screenshot({ path: info.outputPath(`${item.key}-phone.png`), fullPage: true });
    const filter = page.locator('select[name="status"]');
    await filter.selectOption(item.status);
    await expect(page).toHaveURL(new RegExp(`status=${item.status}`));
    await page.goBack();
    await expect(filter).toHaveValue('');
    await expect(list).toBeVisible();
    if (item.key === 'run') {
      const scope = page.locator('select[name="scope"]');
      await scope.selectOption('TENANT');
      await expect(page).toHaveURL(/scope=TENANT/);
      await expect(list.getByRole('link').first()).toBeVisible();
      await list.getByRole('link').first().click();
      await expect(page.getByTestId('run-figures')).toBeVisible();
      await page.goBack();
      await expect(scope).toHaveValue('TENANT');
      await expect(list).toBeVisible();
    }
  }
  expect(writes).toEqual([]);
});
