import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { origin, signIn } from './composed-medigap-local-support';

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(process.env['E2E_REAL_API'] !== '1' || !origin, 'isolated local fixture required');

test('reread composed report and claim views', async ({ browser }) => {
  const receipt = JSON.parse(
    readFileSync('tmp/composed-browser-fixture/evidence/composed-medigap-browser.json', 'utf8'),
  ) as { ids: Record<string, string> };
  const doctor = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const billing = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  try {
    await signIn(doctor, 'doctor.a', 'backoffice');
    await signIn(billing, 'billing.a', 'provider');
    await doctor.goto(`${origin}/medical-reports/${receipt.ids['reportId']}`);
    await expect(doctor.getByTestId('report-summary')).toBeVisible();
    await doctor.screenshot({
      path: 'tmp/composed-browser-fixture/evidence/report-final.png',
      fullPage: true,
    });
    await billing.goto(`${origin}/portal/claims/${receipt.ids['claimId']}`);
    await expect(billing.getByTestId('claim-lines')).toBeVisible();
    await billing.screenshot({
      path: 'tmp/composed-browser-fixture/evidence/claim-final.png',
      fullPage: true,
    });
  } finally {
    await Promise.allSettled([doctor.close(), billing.close()]);
  }
});
