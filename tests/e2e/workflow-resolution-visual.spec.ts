import { mkdirSync } from 'node:fs';
import { expect, test } from '@playwright/test';

test.skip(process.env['E2E_REAL_API'] === '1', 'isolated mock visual regression');

test('supervisor recovery stays usable on desktop and phone', async ({ page }) => {
  await page.goto('/worklist?view=overdue');
  await page.getByLabel(/Kullanıcı adı/).fill('admin.a');
  await page.getByLabel(/^Parola/).fill('demo parola 2026 kapsora');
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  const tour = page.getByTestId('onboarding-tour');
  if (await tour.isVisible())
    await page.getByRole('button', { name: 'Turu atla', exact: true }).click();
  await page.getByRole('button', { name: 'Geciken', exact: true }).click();
  mkdirSync('tmp/workflow-resolution-visual', { recursive: true });
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 960 });
    const recover = page.getByRole('button', { name: 'Kurtar ve ata', exact: true });
    await expect(recover).toBeVisible();
    await recover.click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText(/son tarih|gecikme/i).first()).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true);
    await page.screenshot({
      path: `tmp/workflow-resolution-visual/recovery-${width}.png`,
      fullPage: true,
    });
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
  }
});
