import { expect, test, type Page } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic workflow fixtures only');

function observeWrites(page: Page) {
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

async function noPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    page.viewportSize()!.width + 1,
  );
}

test('work cards open the actual record without taking ownership', async ({ page }, testInfo) => {
  await page.goto('/worklist?view=unassigned');
  await signIn(page, 'admin.a');
  const table = page.getByTestId('worklist-table');
  await expect(table).toBeVisible();
  await expect(table.getByTestId('work-item-open').first()).toBeVisible();
  await page.screenshot({
    path: testInfo.outputPath('worklist-desktop.png'),
    animations: 'disabled',
  });
  const writes = observeWrites(page);
  await page.setViewportSize({ width: 390, height: 844 });
  const cards = page.getByTestId('worklist-cards');
  await expect(cards).toBeVisible();
  await expect(table).toHaveCount(0);
  await noPageOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('worklist-phone.png'),
    animations: 'disabled',
  });
  const link = cards.locator('[data-testid="work-item-open"][href^="/requests/"]').first();
  const href = await link.getAttribute('href');
  expect(href).toBeTruthy();
  await link.click();
  await expect(page).toHaveURL(new RegExp(href!.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
  await expect(page.getByTestId('request-status')).toBeVisible();
  expect(writes).toEqual([]);
});

test('request review keeps evidence before the explicit decision', async ({ page }, testInfo) => {
  await page.goto('/requests?channel=PROVIDER_PORTAL');
  await signIn(page, 'admin.a');
  await page
    .getByTestId('request-status-presets')
    .locator('[data-status="PENDING_REVIEW"]')
    .click();
  await expect(page.getByTestId('request-table').locator('tbody tr').first()).toContainText(
    'İncelemede',
  );
  expect(new URL(page.url()).searchParams.get('channel')).toBe('PROVIDER_PORTAL');
  expect(new URL(page.url()).searchParams.get('status')).toBe('PENDING_REVIEW');
  expect(new URL(page.url()).searchParams.has('cursor')).toBe(false);
  await page.screenshot({
    path: testInfo.outputPath('requests-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('request-cards')).toBeVisible();
  await expect(page.getByTestId('request-table')).toHaveCount(0);
  await noPageOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('requests-phone.png'),
    animations: 'disabled',
  });
  const writes = observeWrites(page);
  await page.getByTestId('request-open').first().click();
  await expect(page.getByTestId('request-status')).toContainText('İncelemede');
  await noPageOverflow(page);
  await expect(page.getByTestId('request-commands')).toHaveCount(1);
  expect(
    await page
      .getByTestId('request-documents-section')
      .evaluate((node) =>
        Boolean(
          node.compareDocumentPosition(
            document.querySelector('[data-testid="request-commands"]')!,
          ) & Node.DOCUMENT_POSITION_FOLLOWING,
        ),
      ),
  ).toBe(true);
  await page.locator('a[href="#request-documents-section"]').click();
  await expect(page).toHaveURL(/#request-documents-section$/);
  await page.locator('a[href="#request-review-section"]').click();
  await page
    .getByTestId('request-commands')
    .getByRole('button', { name: 'Onayla', exact: true })
    .click();
  const dialog = page.getByRole('dialog', { name: 'Onayla', exact: true });
  await expect(dialog).toBeVisible();
  expect(writes).toEqual([]);
  await dialog.getByRole('button', { name: 'Vazgeç', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId('request-status')).toContainText('İncelemede');
  expect(writes).toEqual([]);
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: testInfo.outputPath('request-review-phone.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.evaluate(() => window.scrollTo(0, 0));
  await page.screenshot({
    path: testInfo.outputPath('request-review-desktop.png'),
    animations: 'disabled',
  });
});
