import { expect, test } from '@playwright/test';
import { signIn, spotlightProof } from './onboarding-checks';
import { pageHelpChecks } from './page-help-checks';

pageHelpChecks('admin.a', '/contracts', '[data-tour="contract-open"]');
pageHelpChecks(
  'financial.reviewer',
  '/claims',
  '[data-tour="inpatient-claim-status-filter"]',
  '[data-testid="claim-table"], [data-testid="claim-cards"]',
);

test('financial reviewer can inspect any visible claim without a business write', async ({
  page,
}) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic help workflow only');
  await page.goto('/claims');
  await signIn(page, 'financial.reviewer');
  const writes: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (!['GET', 'HEAD', 'OPTIONS'].includes(request.method()) && path.startsWith('/api/v1/'))
      writes.push(path);
  });
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  const launcher = page.getByTestId('help-task-start-claim-inspect');
  await expect(launcher).toBeVisible();
  await expect(page.getByTestId('help-task-start-inpatient-medical-review')).toHaveCount(0);
  await launcher.click();
  const tour = page.getByTestId('onboarding-tour');
  await expect(tour).toHaveAttribute('data-step-id', 'filter');
  await page
    .locator('[data-tour="inpatient-claim-status-filter"]')
    .selectOption('PENDING_FINANCIAL');
  await tour.getByRole('button', { name: 'Kontrol ettim', exact: true }).click();
  await expect(tour).toHaveAttribute('data-step-id', 'row');
  const row = page.locator('[data-tour="claim-results"] a[href^="/claims/"]').nth(1);
  const href = await row.getAttribute('href');
  expect(href).toBeTruthy();
  await row.click();
  await expect(page).toHaveURL(new URL(href!, page.url()).href);
  await expect(tour).toHaveAttribute('data-step-id', 'status');
  await expect(page.getByTestId('claim-status')).toBeVisible();
  await tour.getByRole('button', { name: 'Turu tamamla', exact: true }).click();
  await expect(tour).toBeHidden();
  expect(writes).toEqual([]);
});

test('financial task follows the chosen record and waits for the saved decision', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic help workflow only');
  await page.goto('/billing/reimbursements');
  await signIn(page, 'financial.reviewer');
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  await expect(page.getByTestId('help-task-start-member-invitation-create')).toHaveCount(0);
  await page.getByTestId('help-task-start-reimbursement-review').click();
  const tour = page.getByTestId('onboarding-tour');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(tour).toHaveAttribute('data-step-id', 'filter');
  await page.locator('[data-tour="reimbursement-status-filter"]').selectOption('SUBMITTED');
  await tour.getByRole('button', { name: 'Kontrol ettim', exact: true }).click();
  await expect(tour).toHaveAttribute('data-step-id', 'row');
  const row = page.locator('[data-tour="reimbursement-review-row"]').first();
  await expect(row).toBeVisible();
  const href = await row.getAttribute('href');
  await row.click();
  await expect(tour).toHaveAttribute('data-step-id', 'facts');
  expect(href).toBeTruthy();
  await expect.poll(() => new URL(page.url()).pathname).toBe(new URL(href!, page.url()).pathname);
  await tour.getByRole('button', { name: 'Kontrol ettim', exact: true }).click();
  await expect(tour).toHaveAttribute('data-step-id', 'choice');
  await page.setViewportSize({ width: 390, height: 844 });
  await spotlightProof(page, testInfo, 'reimbursement-review-choice-phone');
  await page.locator('[data-tour="reimbursement-decision-choice"]').selectOption('APPROVE');
  await tour.getByRole('button', { name: 'Kontrol ettim', exact: true }).click();
  await expect(tour).toHaveAttribute('data-step-id', 'decide');
  const saved = page.waitForResponse(
    (response) =>
      response.request().method() === 'POST' &&
      new URL(response.url()).pathname.endsWith('/decide'),
  );
  await page.locator('[data-tour="reimbursement-decide"]').click();
  expect((await saved).status()).toBe(200);
  await expect(tour).toHaveAttribute('data-step-id', 'result');
  await expect(page.locator('[data-tour="reimbursement-result-status"]')).toHaveText(
    'Ödeme emri verildi',
  );
  await tour.getByRole('button', { name: 'Turu tamamla', exact: true }).click();
  await expect(tour).toBeHidden();
  // Reopening from this detail must begin at the record, not send the user to the queue.
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  await page.getByTestId('help-task-start-reimbursement-review').click();
  await expect(tour).toHaveAttribute('data-step-id', 'facts');
  await page.keyboard.press('Escape');
  await expect(tour).toBeHidden();
});

test('member invitation page explains purpose, steps and maker-checker precautions', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic help only');
  await page.goto('/admin/member-invitations');
  await signIn(page, 'admin.a');
  await expect(page.getByTestId('page-guide')).toHaveCount(0);
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  const detail = page.getByRole('dialog');
  await expect(detail).toBeVisible();
  await expect(detail).toContainText(/onay|doğrula/i);
  await expect(detail).toContainText(/farklı|ayrı|ikinci/i);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: testInfo.outputPath('member-invitation-tips-phone.png'),
    animations: 'disabled',
  });
  await page.keyboard.press('Escape');
  await expect(detail).toBeHidden();
});
