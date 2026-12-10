import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic provider help only');

test('claim help remains usable with no eligible source and does not create a draft', async ({
  page,
}, testInfo) => {
  await page.goto('/claims/new');
  await signIn(page, 'billing.a');
  const source = page.getByRole('combobox', { name: 'Faturalandırılacak vaka', exact: true });
  await expect(source).toBeEnabled();
  // This browser fixture has no eligible source; help must still work on that empty screen.
  await expect(source.locator('option')).toHaveCount(1);
  const selectedId = await source.inputValue();
  const form = page.getByTestId('case-claim-form');
  await expect(form).toHaveCount(0);
  const writes: string[] = [];
  page.on('request', (request) => {
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      request.url().includes('/api/v1/')
    ) {
      writes.push(new URL(request.url()).pathname);
    }
  });
  const help = page.getByRole('button', { name: 'Yardım', exact: true });
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await help.click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('heading', { name: 'Yeni claim', exact: true })).toBeVisible();
    await expect(dialog).toContainText('Faturalandırılacak vaka');
    await expect(dialog).toContainText('Taslağı oluştur');
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
      .toBeLessThanOrEqual(width + 1);
    await page.screenshot({
      path: testInfo.outputPath(`claim-help-${width}.png`),
      animations: 'disabled',
    });
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(help).toBeFocused();
    await expect(source).toHaveValue(selectedId);
    await expect(form).toHaveCount(0);
  }
  expect(writes).toEqual([]);
});
