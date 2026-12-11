import { onboardingChecks, signIn, spotlightProof } from './onboarding-checks';
import { expect, test } from '@playwright/test';

onboardingChecks('member.a', '/reimbursements');

for (const { path, target, step } of [
  { path: '/reimbursements', target: 'new-reimbursement', step: 'new' },
  { path: '/reimbursements/new', target: 'reimbursement-service', step: 'service' },
]) {
  test(`replays from ${path} without restarting navigation`, async ({ page }) => {
    test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic workflow only');
    await page.goto(path);
    await signIn(page, 'member.a');
    await expect(page.locator(`[data-tour="${target}"]`)).toBeVisible();
    await page.getByRole('button', { name: 'Yardım', exact: true }).click();
    await page.getByRole('button', { name: 'Genel tanıtımı yeniden göster', exact: true }).click();
    await expect(page.getByTestId('onboarding-tour')).toHaveAttribute('data-step-id', step);
    await expect(page).toHaveURL(new URL(path, page.url()).href);
  });
}

test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic workflow only');

test('member tour waits for real request creation and a clean receipt scan', async ({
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
  await signIn(page, 'member.a');
  const tour = page.getByTestId('onboarding-tour');
  await expect(tour).toHaveAttribute('data-step-id', 'reimbursements');
  await expect(page.getByTestId('tour-spotlight')).toHaveAttribute(
    'data-tour-target',
    '[data-tour="member-nav-reimbursements"]',
  );
  await page.locator('[data-tour="member-nav-reimbursements"]').click();
  await expect(tour).toHaveAttribute('data-step-id', 'new');
  await page.locator('[data-tour="new-reimbursement"]').click();
  await expect(tour).toHaveAttribute('data-step-id', 'service');

  await page.locator('[data-tour="reimbursement-service"]').selectOption({ index: 1 });
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'date');
  await page
    .locator('[data-tour="reimbursement-date"]')
    .fill(new Date().toISOString().slice(0, 10));
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'provider');
  await page.locator('[data-tour="reimbursement-provider"]').selectOption({ index: 1 });
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'amount');
  await page.locator('[data-tour="reimbursement-amount"]').fill('125.50');
  await tour.getByRole('button').first().click();
  await expect(tour).toHaveAttribute('data-step-id', 'createRequest');
  await expect(page.locator('[data-tour="create-request"]')).toBeEnabled();
  expect(requestWrites).toEqual([]);

  for (const width of [390, 1440]) {
    await page.setViewportSize({ width, height: 844 });
    await spotlightProof(page, testInfo, `request-spotlight-${width}`);
  }
  await page.locator('[data-tour="create-request"]').click();
  await expect(tour).toHaveAttribute('data-step-id', 'upload');
  expect(requestWrites).toHaveLength(1);
  const fileChooser = page.waitForEvent('filechooser');
  await page.locator('[data-tour="receipt-upload"]').click();
  await (
    await fileChooser
  ).setFiles({ name: 'fis.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 fis') });
  await expect(page.locator('[data-tour="receipt-scan"]')).toBeVisible();
  await expect(tour).toHaveAttribute('data-step-id', 'scan');
  await expect(page.locator('[data-tour="receipt-clean"]')).toHaveCount(0);
  await expect(page.locator('[data-tour="reimbursement-account"]')).toHaveCount(0);
  await expect(page.getByTestId('tour-spotlight')).toHaveAttribute(
    'data-tour-target',
    '[data-tour="receipt-scan"]',
  );
  await expect(tour.getByRole('button', { name: 'Kontrol ettim' })).toHaveCount(0);
  await expect(page.getByTestId('tour-screen-action')).toHaveCount(0);
  expect(requestWrites).toHaveLength(1);
  for (const width of [390, 1440]) {
    await page.setViewportSize({ width, height: 844 });
    await spotlightProof(page, testInfo, `pending-scan-spotlight-${width}`);
    const statusVisibleAtCenter = await page
      .locator('[data-tour="receipt-scan"]')
      .evaluate((target) => {
        const box = target.getBoundingClientRect();
        const top = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
        return top === target || target.contains(top);
      });
    expect(
      statusVisibleAtCenter,
      'receipt scan status must not be covered by the mobile receipt',
    ).toBe(true);
  }
});
