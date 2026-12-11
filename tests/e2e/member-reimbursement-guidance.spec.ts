import { expect, test, type Page } from '@playwright/test';
import { signIn } from './onboarding-checks';

test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic member navigation only');

function observeWrites(page: Page) {
  const writes: string[] = [];
  page.on('request', (request) => {
    if (
      ['POST', 'PUT', 'PATCH', 'DELETE'].includes(request.method()) &&
      request.url().includes('/api/v1/') &&
      !request.url().includes('/api/v1/session/')
    ) {
      writes.push(new URL(request.url()).pathname);
    }
  });
  return writes;
}

async function noOverflow(page: Page) {
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(page.viewportSize()!.width + 1);
}

test('a member distinguishes requested and approved money and reads the next step without submitting', async ({
  page,
}, testInfo) => {
  await page.goto('/reimbursements');
  await signIn(page, 'member.a');
  const list = page.getByTestId('reimbursement-list');
  await expect(list).toBeVisible();
  const writes = observeWrites(page);
  const partial = list.getByTestId('reimbursement-row').filter({ hasText: 'Kısmen onaylandı' });
  await expect(partial).toContainText('İstenen');
  await expect(partial).toContainText('500,00 TRY');
  await expect(partial).toContainText('Onaylanan');
  await expect(partial).toContainText('350,00 TRY');
  const rejected = list.getByTestId('reimbursement-row').filter({ hasText: 'Reddedildi' });
  await expect(rejected).toContainText('410,00 TRY');
  await expect(rejected).toContainText('0,00 TRY');
  await expect(list).not.toContainText(/TR\d{2}/);
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('member-history-phone.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('member-history-desktop.png'),
    animations: 'disabled',
  });

  await partial.click();
  await expect(page.getByTestId('reimbursement-status')).toHaveText('Kısmen onaylandı');
  await expect(page.getByRole('heading', { name: 'Sonraki adım', exact: true })).toBeVisible();
  const receipt = page.getByTestId('receipt');
  await expect(receipt).toContainText('500,00 TRY');
  await expect(receipt.getByTestId('receipt-member-amount')).toHaveText('350,00 TRY');
  await expect(receipt).toContainText('Hesap ••••');
  await expect(page.getByTestId('submit-reimbursement')).toHaveCount(0);
  await page.screenshot({
    path: testInfo.outputPath('member-detail-desktop.png'),
    animations: 'disabled',
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await noOverflow(page);
  await page.screenshot({
    path: testInfo.outputPath('member-detail-phone.png'),
    animations: 'disabled',
  });

  await page.getByRole('link', { name: '← Geri ödemelerim', exact: true }).click();
  await list.getByTestId('reimbursement-row').filter({ hasText: 'Taslak' }).click();
  await expect(page.getByTestId('reimbursement-status')).toHaveText('Taslak');
  await expect(page.getByTestId('submit-reimbursement')).toBeEnabled();
  await expect(page.getByRole('heading', { name: 'Sonraki adım', exact: true })).toBeVisible();
  expect(writes).toEqual([]);
});
