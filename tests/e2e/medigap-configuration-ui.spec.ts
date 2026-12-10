import { expect, test } from '@playwright/test';

test.skip(process.env['E2E_REAL_API'] === '1', 'isolated mock configuration layout');

for (const width of [1365, 390]) {
  test(`stay quantity configuration remains usable at ${width}px`, async ({ page }) => {
    const serverErrors: string[] = [];
    page.on('response', (response) => {
      if (response.url().includes('/api/v1/') && response.status() >= 500)
        serverErrors.push(`${response.status()} ${new URL(response.url()).pathname}`);
    });
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/programs');
    await page.getByLabel(/Kullanıcı adı/).fill('admin.a');
    await page.getByLabel(/^Parola/).fill('demo parola 2026 kapsora');
    await page.getByRole('button', { name: 'Giriş yap' }).click();
    await page.getByTestId('program-table').locator('tbody tr').first().getByRole('link').click();
    const panel = page.getByTestId('stay-quantity-profiles');
    await expect(panel).toBeVisible();
    await panel.scrollIntoViewIfNeeded();
    await expect(panel.getByLabel('Miktar hesabı')).toBeEnabled();
    const bounds = await panel.boundingBox();
    expect(bounds).not.toBeNull();
    expect(bounds!.x).toBeGreaterThanOrEqual(0);
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width + 1);
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth + 1,
    );
    expect(overflow).toBe(false);
    expect(serverErrors).toEqual([]);
    await page.screenshot({ path: `tmp/medigap-quantity-config-${width}.png`, fullPage: true });
  });
}
