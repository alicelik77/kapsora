import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

/** Synthetic browser fixtures only; opening help must never write business records. */
export function pageHelpChecks(
  username: string,
  route: string,
  readySelector: string,
  contentSelector?: string,
) {
  test.skip(process.env['E2E_REAL_API'] === '1', 'local synthetic help acceptance only');

  test(`help overlays ${route} without moving the work area or changing business data`, async ({
    page,
  }, testInfo) => {
    const businessWrites: string[] = [];
    page.on('request', (request) => {
      const path = new URL(request.url()).pathname;
      if (
        ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
        path.startsWith('/api/v1/') &&
        !path.startsWith('/api/v1/session/')
      )
        businessWrites.push(`${request.method()} ${path}`);
    });
    await page.goto(route);
    await signIn(page, username);
    const tour = page.getByTestId('onboarding-tour');
    if (await tour.isVisible()) await page.keyboard.press('Escape');
    await expect(page.getByTestId('page-guide')).toHaveCount(0);
    await expect(page.locator(readySelector).first()).toBeVisible();
    const before = [...businessWrites];
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 844 });
      const heading = page.locator('main h1').first();
      const control = page.locator(readySelector).filter({ visible: true }).first();
      const content = contentSelector
        ? page.locator(contentSelector).filter({ visible: true }).first()
        : null;
      await expect(heading).toBeVisible();
      await expect(control).toBeVisible();
      if (content) await expect(content).toBeVisible();
      await page.waitForLoadState('networkidle');
      await page.evaluate(() => window.scrollTo(0, 0));
      await page.evaluate(() => document.fonts.ready);
      const headingBefore = await heading.boundingBox();
      const controlBefore = await control.boundingBox();
      const contentBefore = content ? await content.boundingBox() : null;
      expect(headingBefore).not.toBeNull();
      expect(controlBefore).not.toBeNull();
      expect(headingBefore!.y).toBeLessThan(210);
      const unchanged = async () => {
        const tracked = [
          [heading, headingBefore],
          [control, controlBefore],
          ...(content ? [[content, contentBefore] as const] : []),
        ] as const;
        for (const [locator, previous] of tracked) {
          const next = await locator.boundingBox();
          expect(next).not.toBeNull();
          for (const key of ['x', 'y', 'width', 'height'] as const)
            expect(
              Math.abs(next![key] - previous![key]),
              `${key} must not change when help opens`,
            ).toBeLessThanOrEqual(1);
        }
      };
      await page.screenshot({
        path: testInfo.outputPath(`workspace-${width}.png`),
        animations: 'disabled',
      });
      const opener = page.getByRole('button', { name: 'Yardım', exact: true });
      await opener.focus();
      await page.keyboard.press('Enter');
      const drawer = page.getByRole('dialog');
      await expect(drawer).toBeVisible();
      await expect(drawer).not.toHaveText('');
      await unchanged();
      // Measure the settled drawer, not a frame during its slide-in animation.
      await expect(async () => {
        const box = await drawer.boundingBox();
        expect(box!.x).toBeGreaterThanOrEqual(0);
        expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
        expect(box!.height).toBeLessThanOrEqual(844);
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth - innerWidth),
        ).toBeLessThanOrEqual(1);
      }).toPass({ timeout: 5000 });
      await page.screenshot({
        path: testInfo.outputPath(`page-help-${width}.png`),
        animations: 'disabled',
      });
      await drawer.locator('.overflow-y-auto').evaluate((node) => {
        node.scrollTop = node.scrollHeight;
      });
      await unchanged();
      expect(await page.evaluate(() => window.scrollY)).toBe(0);
      await page.keyboard.press('Escape');
      await expect(drawer).toBeHidden();
      await expect(opener).toBeFocused();
      await unchanged();
    }
    expect(businessWrites).toEqual(before);
  });
}
