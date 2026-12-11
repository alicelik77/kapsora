import { expect, test } from '@playwright/test';
import { fileURLToPath } from 'node:url';

// Vite transpiles the exact exported source module used by the app. The browser
// imports that module; no copy of the money formatter is injected into page code.
const source = fileURLToPath(new URL('../../web/packages/i18n/src/format.ts', import.meta.url));
const moduleUrl = '/@fs/' + source.replaceAll('\\', '/');

test('actual exported money formatter preserves large decimal cents in Chromium', async ({
  page,
}) => {
  await page.goto('/auth/login');
  const result = await page.evaluate(async (url) => {
    const { formatMoney } = await import(/* @vite-ignore */ url);
    return {
      tr: formatMoney('99999999999999.99', 'TRY'),
      second: formatMoney('90071992547409.91', 'TRY'),
      negative: formatMoney('-90071992547409.91', 'TRY'),
      carry: formatMoney('99999999999999.999999', 'TRY'),
      halfway: formatMoney('-1.005000', 'TRY'),
      india: formatMoney('90071992547409.91', 'INR', { locale: 'en-IN' }),
      arabic: formatMoney('-1234.56', 'TRY', { locale: 'ar-EG' }),
      arabicReference:
        new Intl.NumberFormat('ar-EG', {
          minimumFractionDigits: 2,
          maximumFractionDigits: 2,
        }).format(-1234.56) + ' TRY',
    };
  }, moduleUrl);
  expect(result.tr).toBe('99.999.999.999.999,99 TRY');
  expect(result.second).toBe('90.071.992.547.409,91 TRY');
  expect(result.negative).toBe('-90.071.992.547.409,91 TRY');
  expect(result.carry).toBe('100.000.000.000.000,00 TRY');
  expect(result.halfway).toBe('-1,01 TRY');
  expect(result.india).toBe('9,00,71,99,25,47,409.91 INR');
  expect(result.arabic).toBe(result.arabicReference);
});
