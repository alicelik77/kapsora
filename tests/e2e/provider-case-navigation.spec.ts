import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic clinical navigation only');

test('clinical staff can inspect a case on desktop and phone without billing reads or writes', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  const writes: string[] = [];
  const billingReads: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (!path.startsWith('/api/v1/')) return;
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      !path.includes('/session/')
    ) {
      writes.push(path);
    }
    if (request.method() === 'GET' && /^\/api\/v1\/(claims|invoices)(\/|$)/.test(path)) {
      billingReads.push(path);
    }
  });
  await page.goto('/cases');
  await signIn(page, 'provider.a');
  const cases = page.getByTestId('case-table');
  await expect(cases).toBeVisible();
  await cases.locator('tbody tr').first().getByRole('link').click();
  await expect(page.getByTestId('case-status')).toBeVisible();
  await expect(page.getByTestId('case-reports-chapter')).toBeVisible();
  await expect(page.getByTestId('case-stays-chapter')).toBeVisible();
  await expect(page.getByTestId('case-claims-card')).toContainText('rolünüze açık değil');
  await expect(page.getByTestId('case-claims-card').getByRole('link')).toHaveCount(0);
  const chapters = page.getByTestId('case-chapter-navigation');
  await expect(chapters.locator('a[href="#case-claims"]')).toHaveCount(0);
  await page.screenshot({
    path: testInfo.outputPath('clinical-case-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(391);
  await page.screenshot({
    path: testInfo.outputPath('clinical-case-phone.png'),
    animations: 'disabled',
  });
  for (const chapter of ['reports', 'stays', 'encounters']) {
    await chapters.locator(`a[href="#case-${chapter}"]`).click();
    const heading = page.locator(`#case-${chapter}`);
    await expect(heading).toBeFocused();
    await expect(heading).toBeInViewport();
    await expect
      .poll(async () => {
        const target = await heading.boundingBox();
        const header = await page.getByRole('banner').boundingBox();
        return target!.y >= header!.y + header!.height;
      })
      .toBe(true);
  }
  expect(billingReads).toEqual([]);
  expect(writes).toEqual([]);
});

test('case status selection survives record navigation and browser back on a phone', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/cases?status=ALL');
  await signIn(page, 'provider.a');
  const filter = page.getByTestId('case-filter');
  await expect(filter).toHaveValue('ALL');
  await expect(page.getByTestId('case-list-cards')).toBeVisible();
  await expect(page.getByTestId('case-table')).toHaveCount(0);
  await filter.selectOption('CLOSED');
  await expect(page).toHaveURL(/status=CLOSED/);
  await page.goBack();
  await expect(filter).toHaveValue('ALL');
  await page.getByTestId('case-list-cards').getByRole('link').first().click();
  await expect(page.getByTestId('case-status')).toBeVisible();
  await page
    .getByRole('navigation', { name: 'Gezinti yolu' })
    .getByRole('link', { name: 'Vakalar', exact: true })
    .click();
  await expect(filter).toHaveValue('ALL');
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(391);
  await page.screenshot({
    path: testInfo.outputPath('case-list-phone.png'),
    animations: 'disabled',
  });
});
