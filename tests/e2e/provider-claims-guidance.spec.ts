import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic provider claim navigation only');

test('the claim help status reference opens and closes with the keyboard', async ({ page }) => {
  await page.goto('/claims');
  await signIn(page, 'billing.a');
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  const drawer = page.getByRole('dialog');
  const statuses = drawer.locator('summary').getByText('Durumlar', { exact: true });
  const draft = drawer.getByText('Taslak', { exact: true });
  await expect(statuses).toHaveCount(1);
  await expect(
    drawer.getByRole('heading', { name: 'Yapabilecekleriniz', exact: true }),
  ).toBeVisible();
  await expect(draft).toBeHidden();
  await statuses.press('Enter');
  await expect(draft).toBeVisible();
  await statuses.press('Space');
  await expect(draft).toBeHidden();
  await expect(statuses).toBeFocused();
});

test('claim filters survive browser back and phone cards open the selected record', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto('/claims?status=APPROVED');
  await signIn(page, 'billing.a');
  const filter = page.getByRole('combobox', { name: 'Durum', exact: true });
  await expect(filter).toHaveValue('APPROVED');
  const writes: string[] = [];
  const memberReads: string[] = [];
  page.on('request', (request) => {
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      request.url().includes('/api/v1/') &&
      !request.url().includes('/api/v1/session/')
    )
      writes.push(new URL(request.url()).pathname);
    if (/\/api\/v1\/people\//.test(request.url())) memberReads.push(request.url());
  });
  await expect(page.getByTestId('claim-table').locator('tbody tr').first()).toHaveAttribute(
    'data-status',
    'APPROVED',
  );
  await expect(
    page.getByTestId('claim-table').getByRole('columnheader', { name: 'Hak sahibi', exact: true }),
  ).toHaveCount(0);
  await filter.selectOption('RETURNED');
  await expect(page).toHaveURL(/status=RETURNED/);
  await page.goBack();
  await expect(filter).toHaveValue('APPROVED');
  await expect(page.getByTestId('claim-table').locator('tbody tr').first()).toHaveAttribute(
    'data-status',
    'APPROVED',
  );
  await page.screenshot({
    path: testInfo.outputPath('claims-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  const cards = page.getByTestId('claim-cards');
  await expect(cards).toBeVisible();
  await expect(page.getByTestId('claim-table')).toHaveCount(0);
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(391);
  await page.screenshot({ path: testInfo.outputPath('claims-phone.png'), animations: 'disabled' });
  const link = cards.locator('li').first().getByRole('link');
  const target = await link.getAttribute('href');
  await link.click();
  await expect.poll(() => new URL(page.url()).pathname).toBe(target);
  await expect(page.getByTestId('claim-status')).toHaveText('Onaylandı');
  await expect(page.getByTestId('readiness')).toBeVisible();
  expect(writes).toEqual([]);
  expect(memberReads).toEqual([]);
});
