import { expect, test, type Page, type TestInfo } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Uses synthetic invoice decisions only');

async function enter(page: Page, account: string) {
  await page.goto('/');
  await signIn(page, account);
  const tour = page.getByTestId('onboarding-tour');
  await expect(tour).toBeVisible();
  await tour.getByRole('button', { name: 'Turu atla', exact: true }).click();
  await expect(page.getByText('Pano yükleniyor…', { exact: true })).toBeHidden();
}

async function capture(page: Page, info: TestInfo, name: string, width: number) {
  await page.setViewportSize({ width, height: width < 600 ? 844 : 960 });
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1))
    .toBe(true);
  await page.screenshot({ path: info.outputPath(`${name}-${width}.png`), animations: 'disabled' });
}

test('reviewer follows a task to a pending invoice while retaining a filtered draft', async ({
  page,
}, info) => {
  const businessWrites: string[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().includes('/api/v1/batches/')) {
      businessWrites.push(new URL(request.url()).pathname);
    }
  });
  await enter(page, 'financial.reviewer');
  await expect(page.locator('[data-tour="home-billing"]')).toHaveAttribute(
    'href',
    '/billing/batches',
  );
  await capture(page, info, 'reviewer-start', 1440);
  await page.locator('[data-tour="home-billing"]').click();
  await page.getByLabel('Durum', { exact: true }).selectOption('UNDER_REVIEW');
  await expect(page).toHaveURL(/status=UNDER_REVIEW/);
  await expect(page.locator('[data-tour="batch-result"]').first()).toBeVisible();
  await capture(page, info, 'review-queue', 1440);
  await page.locator('[data-tour="batch-result"]').first().click();
  const guidance = page.getByTestId('batch-workflow-guidance');
  await expect(guidance).toBeVisible();
  await capture(page, info, 'review-progress', 1440);
  await capture(page, info, 'review-progress', 390);
  await page.setViewportSize({ width: 1440, height: 960 });
  await expect(page.getByTestId('decide-batch')).toHaveCount(0);
  await page.getByTestId('pending-filter').click();
  await expect(page.getByTestId('review-table').getByTestId('review-row')).toHaveCount(1);
  await page.getByTestId('next-invoice').click();
  const form = page.getByTestId('decision-form');
  const decision = form.locator('[name="decision"]');
  await expect(decision).toHaveValue('');
  await expect(decision).toBeFocused();
  await expect.poll(async () => (await decision.boundingBox())?.y ?? -1).toBeGreaterThanOrEqual(64);
  await expect(form.getByTestId('save-decision')).toBeDisabled();
  expect(businessWrites).toEqual([]);
  await form.getByTestId('optional-note-toggle').click();
  await form.locator('[name="reasonText"]').fill('İnceleme notu korunmalı');
  await form.getByTestId('optional-note-toggle').click();
  await form.getByTestId('optional-note-toggle').click();
  await expect(form.locator('[name="reasonText"]')).toHaveValue('İnceleme notu korunmalı');
  await decision.selectOption('CUT');
  await form.locator('[name="approvedAmount"]').fill('500');
  await form.locator('[name="reasonCode"]').selectOption('TARIFF_EXCEEDED');
  await page.getByTestId('invoice-search').fill('no-such-invoice');
  await expect(form).toBeVisible();
  await expect(form.locator('[name="approvedAmount"]')).toHaveValue('500');
  await expect(form.locator('[name="reasonText"]')).toHaveValue('İnceleme notu korunmalı');
  expect(businessWrites).toEqual([]);
  await page.getByTestId('invoice-search').clear();
  await form.scrollIntoViewIfNeeded();
  await capture(page, info, 'focused-decision', 1440);
  await page.setViewportSize({ width: 390, height: 844 });
  await form.locator('[name="decision"]').scrollIntoViewIfNeeded();
  await capture(page, info, 'focused-decision', 390);
  await form.getByTestId('save-decision').click();
  await expect(form).toHaveCount(0);
  await expect(page.getByTestId('pending-count')).toContainText('0 fatura karar bekliyor');
  await expect(page.getByTestId('decide-batch')).toBeVisible();
  expect(businessWrites).toHaveLength(1);
  await expect(page.getByTestId('batch-status')).toHaveText('İncelemede');
  await guidance.scrollIntoViewIfNeeded();
  await capture(page, info, 'totals-next-step', 390);
});

test('payer starts in settlements instead of an invoice review they cannot access', async ({
  page,
}, info) => {
  await enter(page, 'payer.approver');
  const task = page.locator('[data-tour="home-billing"]');
  await expect(task).toHaveAttribute('href', '/billing/settlements');
  await expect(task).toContainText('Mutabakat');
  await expect(task).not.toContainText('İcmalleri incele');
  await capture(page, info, 'payer-start', 1440);
  await capture(page, info, 'payer-start', 390);
  await task.click();
  await expect(page).toHaveURL(/\/billing\/settlements$/);
  await expect(page.getByTestId('billing-nav')).not.toContainText('İcmaller');
});
