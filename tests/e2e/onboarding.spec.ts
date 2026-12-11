import { expect, test, type Page } from '@playwright/test';
import { onboardingChecks, signIn, spotlightProof } from './onboarding-checks';

onboardingChecks('admin.a', '/people');

test.skip(process.env['E2E_REAL_API'] === '1', 'synthetic onboarding workflow only');

async function startTour(page: Page, username: string) {
  await page.goto('/');
  await signIn(page, username);
  await expect(page.getByTestId('onboarding-tour')).toBeVisible();
}

async function expectStep(page: Page, id: string, selector: string) {
  const tour = page.getByTestId('onboarding-tour');
  await expect(tour).toHaveAttribute('data-step-id', id);
  await expect(tour).toHaveAttribute('data-target-selector', selector);
  await expect(page.getByTestId('tour-spotlight')).toHaveAttribute('data-tour-target', selector);
  await expect(page.locator(selector).filter({ visible: true }).first()).toBeVisible();
}

test('admin completes person lookup through real search, record and entitlements', async ({
  page,
}, testInfo) => {
  await startTour(page, 'admin.a');
  await expectStep(page, 'peopleOpen', '[data-tour="home-people"]');
  await page.waitForTimeout(250);
  await expectStep(page, 'peopleOpen', '[data-tour="home-people"]');
  await page.locator('[data-tour="home-people"]').click();

  await expectStep(page, 'personSearch', '[data-tour="person-search"]');
  // The seeded DEMO_A principal has active money and session entitlements.
  const name = 'Kaan Aydemir';
  await page.locator('[data-tour="person-search"]').fill(name);
  await expectStep(page, 'personSearch', '[data-tour="person-search"]');
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Devam et' }).click();

  await expectStep(page, 'personSubmit', '[data-tour="person-search-submit"]');
  await page.locator('[data-tour="person-search-submit"]').click();
  await expectStep(page, 'personResult', '[data-tour="person-result"]');
  await expect(page.locator('[data-tour="person-result"]').filter({ hasText: name })).toBeVisible();
  await spotlightProof(page, testInfo, 'admin-search-desktop');
  await page.locator('[data-tour="person-result"]').filter({ hasText: name }).click();

  await expectStep(page, 'personSummary', '[data-tour="person-summary"]');
  await expect(page.getByRole('heading', { name })).toBeVisible();
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Kontrol ettim' }).click();
  await expectStep(page, 'entitlementTab', '[role="tab"][data-tab="entitlements"]');
  await page.locator('[role="tab"][data-tab="entitlements"]').click();
  await expectStep(page, 'entitlementPanel', '[data-tour="entitlement-loaded"]');
  const desktopEntitlement = page
    .locator('[data-tour="entitlement-loaded"]')
    .filter({ visible: true })
    .first();
  await expect(desktopEntitlement).toContainText(/\d/);
  await expect(page.getByTestId('entitlement-table')).toContainText('1.250,00 TRY');
  await spotlightProof(page, testInfo, 'admin-entitlements-desktop');

  await page.setViewportSize({ width: 390, height: 844 });
  await expectStep(page, 'entitlementPanel', '[data-tour="entitlement-loaded"]');
  await expect(
    page.locator('[data-tour="entitlement-loaded"]').filter({ visible: true }).first(),
  ).toContainText(/\d/);
  await spotlightProof(page, testInfo, 'admin-entitlements-mobile');
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Turu tamamla' }).click();
  await expect(page.getByTestId('onboarding-tour')).toBeHidden();
});

test('financial reviewer saves an invoice decision before batch approval', async ({
  page,
}, testInfo) => {
  await startTour(page, 'financial.reviewer');
  await expectStep(page, 'billingOpen', '[data-tour="home-billing"]');
  await page.locator('[data-tour="home-billing"]').click();
  await expectStep(page, 'batchResult', '[data-tour="batch-result"]');
  await page.getByRole('combobox', { name: 'Durum', exact: true }).selectOption('UNDER_REVIEW');
  await expect(page.getByTestId('batch-table').getByTestId('batch-row').first()).toContainText(
    'İncelemede',
  );
  await expect(page.locator('[data-tour="batch-result"]').first()).toBeVisible();
  await page.locator('[data-tour="batch-result"]').first().click();

  await expectStep(page, 'invoiceDecide', '[data-tour="invoice-decide"]');
  await expect(page.getByTestId('pending-count')).toContainText('1 fatura karar bekliyor');
  await page.locator('[data-tour="invoice-decide"]').first().click();
  await expectStep(page, 'invoiceDecision', '[data-tour="invoice-decision"]');
  const decision = page.locator('[data-tour="invoice-decision"]');
  await expect(decision).toHaveValue('');
  await spotlightProof(page, testInfo, 'finance-decision-desktop');
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Kontrol ettim' }).click();
  await expectStep(page, 'invoiceSave', '[data-tour="invoice-save"]');
  await expect(page.locator('[data-tour="invoice-save"]')).toBeDisabled();
  await decision.selectOption('CUT');
  await page.getByTestId('decision-form').locator('[name="approvedAmount"]').fill('500');
  await page
    .getByTestId('decision-form')
    .locator('[name="reasonCode"]')
    .selectOption('TARIFF_EXCEEDED');
  await page.locator('[data-tour="invoice-save"]').click();
  await expect(page.locator('[data-tour="decision-saved"]')).toBeVisible();
  await expectStep(page, 'batchTotals', '[data-tour="batch-totals"]');
  await expect(page.getByTestId('pending-count')).toContainText('0 fatura karar bekliyor');
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Kontrol ettim' }).click();

  await expectStep(page, 'batchFinalize', '[data-tour="batch-finalize"]');
  await expect(page.getByTestId('decide-batch')).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expectStep(page, 'batchFinalize', '[data-tour="batch-finalize"]');
  await spotlightProof(page, testInfo, 'finance-approval-mobile');
  await page.getByTestId('onboarding-tour').getByRole('button', { name: 'Turu tamamla' }).click();
  await expect(page.getByTestId('onboarding-tour')).toBeHidden();
  await page.getByTestId('decide-batch').click();
  await expect(page.getByTestId('batch-status')).toHaveText('Kararlaştırıldı');
  await expect(page.getByTestId('decided-line')).toBeVisible();
});
