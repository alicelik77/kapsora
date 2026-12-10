import { onboardingChecks, signIn, spotlightProof } from './onboarding-checks';
import { expect, test } from '@playwright/test';

onboardingChecks('provider.a', '/requests');

test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic workflow only');

test('replays from the open eligibility screen at member search', async ({ page }) => {
  await page.goto('/eligibility');
  await signIn(page, 'provider.a');
  await expect(page.locator('[data-tour="member-search"]')).toBeVisible();
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  await page.getByRole('button', { name: 'Genel tanıtımı yeniden göster', exact: true }).click();
  await expect(page.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', 'memberSearch');
  await expect(page).toHaveURL(/\/eligibility$/);
});

test('mobile navigation keeps tour controls keyboard reachable and unlocks on desktop', async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await signIn(page, 'provider.a');
  await expect(page.getByTestId('onboarding-tour')).toHaveAttribute(
    'data-step-id',
    'openEligibility',
  );
  await page.locator('[data-tour="navigation-toggle"]').click();
  const drawer = page.locator('#app-drawer');
  await expect(drawer).toBeVisible();
  const skip = drawer.getByRole('button', { name: 'Turu atla', exact: true });
  await expect(skip).toBeVisible();
  await spotlightProof(page, testInfo, 'mobile-navigation-tour');
  await drawer.getByRole('button').first().focus();
  let reachedSkip = false;
  for (let index = 0; index < 30; index += 1) {
    await page.keyboard.press('Tab');
    if (await skip.evaluate((element) => element === document.activeElement)) {
      reachedSkip = true;
      break;
    }
  }
  expect(reachedSkip, 'Skip must be reachable within the modal keyboard loop').toBe(true);
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('onboarding-tour')).toBeHidden();
  await page.setViewportSize({ width: 1440, height: 960 });
  await expect(drawer).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => document.body.style.overflow)).not.toBe('hidden');
  await page.getByRole('navigation').getByRole('link', { name: 'Uygunluk sorgusu' }).click();
  await expect(page.locator('[data-tour="member-search"]')).toBeVisible();
});

test('clinical tour follows member selection and the automatic eligibility answer', async ({
  page,
}, testInfo) => {
  const requestWrites: string[] = [];
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      new URL(request.url()).pathname === '/api/v1/service-requests'
    )
      requestWrites.push(request.url());
  });
  await page.goto('/');
  await signIn(page, 'provider.a');
  const tour = page.getByTestId('onboarding-tour');
  await expect(tour).toHaveAttribute('data-step-id', 'openEligibility');
  await expect(page.getByTestId('tour-spotlight')).toHaveAttribute(
    'data-tour-target',
    '[data-tour="provider-nav-eligibility"]',
  );
  expect(requestWrites).toEqual([]);

  await page.locator('[data-tour="provider-nav-eligibility"]').click();
  await expect(tour).toHaveAttribute('data-step-id', 'memberSearch');
  await expect(tour.getByRole('button').first()).toBeDisabled();
  await page.locator('[data-tour="member-search"]').fill('Sevgi');
  await expect(page.locator('[data-tour="member-candidate"]').first()).toBeVisible();
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'memberPick');
  await page.locator('[data-tour="member-candidate"]').first().click();
  await expect(page.locator('[data-tour="member-picked"]')).toBeVisible();
  await expect(tour).toHaveAttribute('data-step-id', 'service');

  await page.locator('[data-tour="eligibility-service"]').selectOption({ index: 1 });
  await expect(tour.getByRole('button').first()).toBeEnabled();
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'date');
  await expect(page.locator('[data-tour="eligibility-date"]')).toHaveValue(/\d{4}-\d{2}-\d{2}/);
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'quantity');
  await expect(page.locator('[data-tour="eligibility-quantity"]')).toHaveValue('1');
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'result');
  await expect(page.locator('[data-tour="eligibility-result"]')).toBeVisible();
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await spotlightProof(page, testInfo, `eligibility-spotlight-${width}`);
  }
  expect(requestWrites).toEqual([]);
});
