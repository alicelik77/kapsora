import { expect, test, type Page, type TestInfo } from '@playwright/test';

export async function signIn(page: Page, username: string) {
  await page.getByLabel(/Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill('demo parola 2026 kapsora');
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
}

/** Check that the real target stays usable beside its compact coachmark. */
export async function spotlightProof(page: Page, testInfo: TestInfo, name: string) {
  const tour = page.getByTestId('onboarding-tour');
  const spotlight = page.getByTestId('tour-spotlight');
  await expect(tour).toBeVisible();
  await expect(spotlight).toBeVisible();
  await expect(async () => {
    const selector = await spotlight.getAttribute('data-tour-target');
    expect(selector).toBeTruthy();
    const target = page.locator(selector!).filter({ visible: true }).first();
    const box = await target.boundingBox();
    const coach = await tour.boundingBox();
    const ring = await spotlight.boundingBox();
    expect(box).not.toBeNull();
    expect(coach).not.toBeNull();
    expect(ring).not.toBeNull();
    const viewport = page.viewportSize()!;
    expect(coach!.x).toBeGreaterThanOrEqual(0);
    expect(coach!.y).toBeGreaterThanOrEqual(0);
    expect(coach!.x + coach!.width).toBeLessThanOrEqual(viewport.width + 1);
    expect(coach!.y + coach!.height).toBeLessThanOrEqual(viewport.height + 1);
    expect(Math.abs(ring!.x - Math.max(0, box!.x - 6))).toBeLessThanOrEqual(2);
    const overlaps =
      coach!.x < box!.x + box!.width &&
      coach!.x + coach!.width > box!.x &&
      coach!.y < box!.y + box!.height &&
      coach!.y + coach!.height > box!.y;
    expect(overlaps, 'coachmark must not cover its highlighted control').toBe(false);
    expect(
      await target.evaluate((node) => {
        const rect = node.getBoundingClientRect();
        const visibleAtCenter = document.elementFromPoint(
          rect.left + rect.width / 2,
          rect.top + rect.height / 2,
        );
        return visibleAtCenter === node || node.contains(visibleAtCenter);
      }),
      'the highlighted element must not be covered by another panel or toast',
    ).toBe(true);
    expect(await tour.evaluate((node) => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
  }).toPass({ timeout: 8_000 });
  await page.screenshot({ path: testInfo.outputPath(`${name}.png`), animations: 'disabled' });
}

/** Synthetic data only: these credentials must never be sent to the public demo. */
export function onboardingChecks(username: string, deepLink: string) {
  test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic onboarding checks only');

  test('first visit spotlights real controls, remembers skip and replays from Help', async ({
    page,
  }, testInfo) => {
    const writes: string[] = [];
    page.on('request', (request) => {
      if (
        request.method() === 'POST' &&
        request.url().includes('/api/v1/') &&
        !request.url().includes('/api/v1/session/')
      )
        writes.push(new URL(request.url()).pathname);
    });
    await page.goto('/');
    await signIn(page, username);
    const tour = page.getByTestId('onboarding-tour');
    await expect(tour).toBeVisible();
    const firstStep = await tour.getAttribute('data-step-id');
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 844 });
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await spotlightProof(page, testInfo, `tour-${width}-${colorScheme}`);
      }
    }
    expect(writes).toEqual([]);
    await page.setViewportSize({ width: 1440, height: 844 });
    await expect(page.getByTestId('tour-spotlight')).toBeVisible();
    await expect(tour).not.toHaveAttribute(
      'data-target-selector',
      '[data-tour="navigation-toggle"]',
    );
    const selector = await tour.getAttribute('data-target-selector');
    await page.locator(selector!).filter({ visible: true }).first().click();
    await expect(tour).not.toHaveAttribute('data-step-id', firstStep!);
    await expect(tour).toBeVisible();
    await tour.getByRole('button', { name: 'Turu atla', exact: true }).click();
    await expect(tour).toBeHidden();
    await page.goto('/');
    await signIn(page, username);
    await expect(page.getByRole('button', { name: 'Yardım', exact: true })).toBeVisible();
    await expect(tour).toBeHidden();
    await page.getByRole('button', { name: 'Yardım', exact: true }).click();
    await page.getByRole('button', { name: 'Genel tanıtımı yeniden göster', exact: true }).click();
    await expect(tour).toHaveAttribute('data-step-id', firstStep!);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.getByRole('button', { name: 'Yardım', exact: true }).click();
    await expect(tour).toBeHidden();
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await page.getByRole('button', { name: 'Genel tanıtımı yeniden göster', exact: true }).click();
    await expect(tour).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(tour).toBeHidden();
    expect(writes).toEqual([]);
  });

  test('deep links are not interrupted; Help can open the contextual guide', async ({ page }) => {
    await page.goto(deepLink);
    await signIn(page, username);
    await expect(page).toHaveURL(new RegExp(`${deepLink.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
    await expect(page.getByRole('button', { name: 'Yardım', exact: true })).toBeVisible();
    const tour = page.getByTestId('onboarding-tour');
    await expect(tour).toBeHidden();
    await page.getByRole('button', { name: 'Yardım', exact: true }).click();
    await page.getByRole('button', { name: 'Genel tanıtımı yeniden göster', exact: true }).click();
    await expect(tour).toBeVisible();
    const routeAction = page.getByTestId('tour-screen-action');
    if (await routeAction.isVisible()) {
      await routeAction.click();
      await expect(page.getByTestId('tour-spotlight')).toBeVisible();
      await expect(tour).toBeVisible();
    }
    await page.keyboard.press('Escape');
    await expect(tour).toBeHidden();
  });
}
