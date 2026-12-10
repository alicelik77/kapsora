import { expect, test, type Page } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic billing navigation only');

test('earnings defaults include the local first day while UTC is still in the previous month', async ({
  page,
}) => {
  // The project runs in Europe/Istanbul: this instant is November 1 at 00:30 locally.
  await page.clock.setFixedTime(new Date('2026-10-31T21:30:00Z'));
  await page.goto('/billing');
  await signIn(page, 'billing.a');
  await expect(page.locator('input[name="from"]')).toHaveValue('2026-11-01');
  await expect(page.locator('input[name="to"]')).toHaveValue('2026-11-01');
});

function observeWrites(page: Page) {
  const writes: string[] = [];
  page.on('request', (request) => {
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      request.url().includes('/api/v1/') &&
      !request.url().includes('/api/v1/session/')
    ) {
      writes.push(new URL(request.url()).pathname);
    }
  });
  return writes;
}

async function noOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    page.viewportSize()!.width + 1,
  );
}

test('selected claim stays distinct from an empty period without creating an invoice', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/claims');
  await signIn(page, 'billing.a');
  await page.getByRole('combobox', { name: 'Durum', exact: true }).selectOption('APPROVED');
  const source = page.getByTestId('claim-table').locator('tbody tr').first().getByRole('link');
  const reference = (await source.textContent())!.trim();
  await source.click();
  await expect(page.getByTestId('readiness')).toBeVisible();
  const writes = observeWrites(page);
  await page.getByRole('link', { name: 'Hakediş ve faturalama', exact: true }).click();
  const selected = page.getByTestId('selected-claim-context');
  await expect(selected).toContainText(reference);
  const tour = page.getByTestId('onboarding-tour');
  if (await tour.isVisible()) {
    await tour.getByRole('button', { name: 'Turu atla', exact: true }).click();
  }
  await expect(page.getByTestId('selected-claim-figures')).toBeVisible();
  const claimId = new URL(page.url()).searchParams.get('claimId');
  await page.locator('input[name="to"]').fill('2100-12-31');
  await page.locator('input[name="from"]').fill('2100-01-01');
  await expect(page.getByTestId('earnings-currency')).toHaveCount(0);
  await expect(page.getByTestId('selected-claim-period-note')).toBeVisible();
  await expect(page.getByTestId('selected-claim-figures')).toBeVisible();
  await page.getByTestId('selected-claim-refresh').click();
  await expect(page.getByTestId('selected-claim-figures')).toBeVisible();
  expect(new URL(page.url()).searchParams.get('claimId')).toBe(claimId);
  await page.screenshot({
    path: testInfo.outputPath('selected-claim-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('selected-claim-phone.png'),
    animations: 'disabled',
  });
  await page.getByTestId('selected-claim-clear').click();
  await expect(selected).toHaveCount(0);
  expect(new URL(page.url()).searchParams.has('claimId')).toBe(false);
  expect(writes).toEqual([]);
});

test('invoice filter survives browser back and phone cards open the saved invoice', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/billing/invoices?status=DRAFT');
  await signIn(page, 'billing.a');
  const filter = page.locator('[data-tour="invoice-status-filter"]');
  await expect(filter).toHaveValue('DRAFT');
  await expect(page.getByTestId('invoice-row').first()).toContainText('Taslak');
  const writes = observeWrites(page);
  await filter.selectOption('SUBMITTED');
  await expect(page).toHaveURL(/status=SUBMITTED/);
  await page.goBack();
  await expect(filter).toHaveValue('DRAFT');
  await expect(page.getByTestId('invoice-row').first()).toContainText('Taslak');
  await page.screenshot({
    path: testInfo.outputPath('invoice-list-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('invoice-table')).toHaveJSProperty('tagName', 'UL');
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('invoice-list-phone.png'),
    animations: 'disabled',
  });
  const open = page.getByTestId('invoice-row').first().locator('[data-tour="invoice-open"]');
  const invoiceNumber = (await open.textContent())!.trim();
  await open.click();
  await expect(page.getByTestId('invoice-status')).toHaveText('Taslak');
  await expect(
    page.getByRole('heading', { name: `Fatura ${invoiceNumber}`, exact: true }),
  ).toBeVisible();
  expect(writes).toEqual([]);
});
