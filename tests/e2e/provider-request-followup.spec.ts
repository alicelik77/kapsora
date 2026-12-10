import { expect, test, type Page } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic provider workflow only');

function observeBusinessWrites(page: Page) {
  const writes: string[] = [];
  page.on('request', (request) => {
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      request.url().includes('/api/v1/') &&
      !request.url().includes('/api/v1/session/')
    )
      writes.push(new URL(request.url()).pathname);
  });
  return writes;
}

async function noOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    page.viewportSize()!.width + 1,
  );
}

test('provider finds a waiting request and reaches its evidence without a write', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/requests');
  await signIn(page, 'provider.a');
  await expect(page.getByTestId('my-requests-table')).toBeVisible();
  const writes = observeBusinessWrites(page);
  await page.getByRole('combobox', { name: 'Durum', exact: true }).selectOption('PENDING_DOCUMENT');
  await expect(page).toHaveURL(/status=PENDING_DOCUMENT/);
  await expect(page.getByTestId('my-requests-table').locator('tbody tr').first()).toBeVisible();
  await page.screenshot({
    path: testInfo.outputPath('provider-requests-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  const cards = page.getByTestId('my-requests-cards');
  await expect(cards).toBeVisible();
  await expect(page.getByTestId('my-requests-table')).toHaveCount(0);
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('provider-requests-phone.png'),
    animations: 'disabled',
  });
  await cards.getByRole('link').first().click();
  const next = page.getByTestId('request-next-action');
  await expect(next).toBeVisible();
  const documents = next.locator('a[href="#request-documents"]');
  await documents.click();
  await expect(page).toHaveURL(/#request-documents$/);
  await expect(page.getByTestId('document-upload-form')).toBeVisible();
  await noOverflow(page);
  expect(writes).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: testInfo.outputPath('provider-request-phone.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.screenshot({
    path: testInfo.outputPath('provider-request-desktop.png'),
    animations: 'disabled',
  });
});

test('section navigation preserves an unsaved correction and never submits it', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/requests?status=DRAFT');
  await signIn(page, 'provider.a');
  await page.getByTestId('my-requests-cards').getByRole('link').first().click();
  const writes = observeBusinessWrites(page);
  const next = page.getByTestId('request-next-action');
  await expect(next.locator('a[href="#request-correction"]')).toBeVisible();
  await next.locator('a[href="#request-correction"]').click();
  const correction = page.getByTestId('request-correction');
  const quantity = correction.getByLabel(/^Miktar/).first();
  await quantity.fill('3');
  await page.locator('a[href="#request-documents"]').first().click();
  await next.locator('a[href="#request-correction"]').click();
  await expect(quantity).toHaveValue('3');
  await expect(correction.getByRole('button', { name: 'Talebi gönder', exact: true })).toHaveCount(
    0,
  );
  await noOverflow(page);
  expect(writes).toEqual([]);
});
