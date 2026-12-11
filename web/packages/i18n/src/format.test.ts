import { describe, expect, it } from 'vitest';
import {
  formatDate,
  formatDateTime,
  formatDeadline,
  formatDeduction,
  formatExclusiveEnd,
  formatMoney,
  formatNumber,
  formatQuantity,
  isZeroDecimal,
} from './format';
import { fieldErrorMessage, initI18n, problemMessage } from './index';

describe('formatting', () => {
  it('formats plain dates without time zone shifts', () => {
    expect(formatDate('2026-09-03')).toBe('03.09.2026');
    expect(formatDate(null)).toBe('');
    expect(formatDate('not a date')).toBe('');
  });

  it('formats timestamps in the tenant time zone', () => {
    // 21:30 UTC is 00:30 next day in Istanbul (UTC+3).
    expect(formatDateTime('2026-09-03T21:30:00Z')).toBe('04.09.2026 00:30');
    expect(formatDateTime('2026-09-03T21:30:00Z', { timeZone: 'UTC' })).toBe('03.09.2026 21:30');
  });

  it('prints a deadline at the end of a day as the date alone, any other as date and time', () => {
    // 20:59:59 UTC is 23:59:59 in Istanbul.
    expect(formatDeadline('2026-12-31T20:59:59Z')).toBe('31.12.2026');
    expect(formatDeadline('2026-12-31T12:00:00Z')).toBe('31.12.2026 15:00');
    expect(formatDeadline(null)).toBe('');
  });

  it('prints the last covered day of a period whose end is exclusive', () => {
    expect(formatExclusiveEnd('2027-01-01')).toBe('31.12.2026');
    expect(formatExclusiveEnd('2026-03-01')).toBe('28.02.2026');
    expect(formatExclusiveEnd('2028-03-01')).toBe('29.02.2028');
    expect(formatExclusiveEnd(null)).toBe('');
    expect(formatExclusiveEnd('not a date')).toBe('');
  });

  it('prints a deduction with the sign it takes off the total, never re-computing it', () => {
    expect(formatDeduction('400', 'TRY')).toBe('-400,00 TRY');
    expect(formatDeduction('62.5', 'TRY')).toBe('-62,50 TRY');
    expect(formatDeduction('-120', 'TRY')).toBe('+120,00 TRY');
    expect(formatDeduction('0', 'TRY')).toBe('0,00 TRY');
    expect(formatDeduction(undefined, 'TRY')).toBe('');
    expect(formatDeduction('nonsense', 'TRY')).toBe('');
  });

  it('tells a decimal zero from a missing or non-zero value', () => {
    expect(isZeroDecimal('0.00')).toBe(true);
    expect(isZeroDecimal('-0')).toBe(true);
    expect(isZeroDecimal('0.01')).toBe(false);
    expect(isZeroDecimal('')).toBe(false);
    expect(isZeroDecimal(null)).toBe(false);
    expect(isZeroDecimal(undefined)).toBe(false);
  });

  it('formats money with the ISO code, never a symbol', () => {
    expect(formatMoney(1250, 'TRY')).toBe('1.250,00 TRY');
    expect(formatMoney('99.5', 'EUR')).toBe('99,50 EUR');
    expect(formatMoney('-99.5', 'eur')).toBe('-99,50 EUR');
    expect(formatMoney(-99.5, 'EUR')).toBe('-99,50 EUR');
    expect(formatMoney(null, 'TRY')).toBe('');
    expect(formatMoney(undefined, 'TRY')).toBe('');
    expect(formatMoney('', 'TRY')).toBe('');
    expect(formatMoney(Number.POSITIVE_INFINITY, 'TRY')).toBe('');
    expect(formatMoney(Number.NaN, 'TRY')).toBe('');
    expect(formatMoney(12, 'XXX')).toContain('XXX');
  });

  it('keeps valid large API decimal cents exact and carries the six-digit maximum', () => {
    expect(formatMoney('99999999999999.99', 'TRY')).toBe('99.999.999.999.999,99 TRY');
    expect(formatMoney('90071992547409.91', 'TRY')).toBe('90.071.992.547.409,91 TRY');
    expect(formatMoney('-99999999999999.99', 'TRY')).toBe('-99.999.999.999.999,99 TRY');
    expect(formatMoney('-90071992547409.91', 'TRY')).toBe('-90.071.992.547.409,91 TRY');
    expect(formatMoney('99999999999999.999999', 'TRY')).toBe('100.000.000.000.000,00 TRY');
  });

  it('rounds decimal strings halfway away from zero and preserves negative zero', () => {
    for (const [input, output] of [
      ['1.004999', '1,00'],
      ['1.005000', '1,01'],
      ['1.005001', '1,01'],
      ['-1.004999', '-1,00'],
      ['-1.005000', '-1,01'],
      ['-1.005001', '-1,01'],
      ['9.995000', '10,00'],
      ['-9.995000', '-10,00'],
      ['0', '0,00'],
      ['-0', '-0,00'],
      ['0.000001', '0,00'],
      ['-0.000001', '-0,00'],
      ['0.005000', '0,01'],
      ['-0.005000', '-0,01'],
    ])
      expect(formatMoney(input, 'TRY')).toBe(`${output} TRY`);
    expect(formatMoney(-0, 'TRY')).toBe('-0,00 TRY');
  });

  it('uses locale grouping, digits, signs and literals without decimal Number conversion', () => {
    expect(formatMoney('90071992547409.91', 'usd', { locale: 'en-US' })).toBe(
      '90,071,992,547,409.91 USD',
    );
    expect(formatMoney('90071992547409.91', 'INR', { locale: 'en-IN' })).toBe(
      '9,00,71,99,25,47,409.91 INR',
    );
    for (const locale of ['ar-EG', 'fa-IR']) {
      const small = formatMoney('-1234.56', 'TRY', { locale });
      const expected =
        new Intl.NumberFormat(locale, {
          minimumFractionDigits: 2,
          maximumFractionDigits: 2,
        }).format(-1234.56) + ' TRY';
      expect(small).toBe(expected);
      expect(formatMoney('-90071992547409.91', 'TRY', { locale })).toContain(
        new Intl.NumberFormat(locale, { useGrouping: false }).format(9n),
      );
    }
  });

  it('bounds accepted decimal text and rejects malformed or pathological strings', () => {
    expect(formatMoney(' +1.2e2 ', 'TRY')).toBe('120,00 TRY');
    expect(formatMoney('.5', 'TRY')).toBe('0,50 TRY');
    expect(formatMoney('1.', 'TRY')).toBe('1,00 TRY');
    for (const input of [' ', 'abc', '0x10', '1e100', '1e-100', '9'.repeat(129), '1e999', '1,25'])
      expect(formatMoney(input, 'TRY')).toBe('');
  });

  it('groups quantities exactly as sent, from strings or whole numbers', () => {
    expect(formatQuantity(38800)).toBe('38.800');
    expect(formatQuantity('38800.000000')).toBe('38.800');
    expect(formatQuantity('2.50')).toBe('2,5');
    expect(formatQuantity('-1200', {}, 2)).toBe('-1.200,00');
    expect(formatQuantity(10)).toBe('10');
    expect(formatQuantity(1200, { locale: 'en-US' })).toBe('1,200');
    expect(formatQuantity(null)).toBe('');
    expect(formatQuantity('n/a')).toBe('n/a');
  });

  it('formats numbers with locale separators', () => {
    expect(formatNumber(1234567)).toBe('1.234.567');
    expect(formatNumber(1.5, {}, 2)).toBe('1,50');
  });
});

describe('message lookup', () => {
  const i18n = initI18n('tr');
  const t = i18n.getFixedT('tr');

  it('maps known problem codes and falls back for unknown ones', () => {
    expect(problemMessage(t, 'INVALID_CREDENTIALS')).toBe('Kullanıcı adı veya parola hatalı.');
    expect(problemMessage(t, 'SOMETHING_NEW', 'Sunucu başlığı')).toBe('Sunucu başlığı');
    expect(problemMessage(t, 'SOMETHING_NEW')).toBe(t('problems.UNKNOWN'));
  });

  it('maps field error codes with parameters', () => {
    expect(fieldErrorMessage(t, 'MIN_LENGTH', undefined, { min: 2 })).toBe('En az 2 karakter');
    expect(fieldErrorMessage(t, 'NEW_CODE', 'sunucu mesajı')).toBe('sunucu mesajı');
    expect(fieldErrorMessage(t, 'NEW_CODE')).toBe('NEW_CODE');
  });

  it('english skeleton falls back to Turkish per key', () => {
    const isolated = i18n.cloneInstance({ forkResourceStore: true });
    isolated.addResource('tr', 'common', '__fallbackTest', 'Turkish fallback marker');
    const en = isolated.getFixedT('en');
    expect(en('auth.loginTitle')).toBe('Sign in');
    expect(en('__fallbackTest')).toBe('Turkish fallback marker');
  });
});
