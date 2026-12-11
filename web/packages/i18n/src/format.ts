/**
 * Formatting helpers. Dates are shown in the tenant's time zone, money with its ISO
 * currency code (v1.2: `numeric(20,6)` + `char(3)`), never a symbol that could be
 * confused across currencies.
 */

export interface FormatContext {
  locale?: string;
  timeZone?: string;
}

const DEFAULT_LOCALE = 'tr-TR';
const DEFAULT_TIME_ZONE = 'Europe/Istanbul';

function toDate(value: string | Date): Date | null {
  const d = value instanceof Date ? value : new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** Calendar date (a `date` or a timestamp) as dd.MM.yyyy in the tenant zone. */
export function formatDate(
  value: string | Date | null | undefined,
  ctx: FormatContext = {},
): string {
  if (!value) return '';
  const d =
    typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value)
      ? new Date(`${value}T00:00:00Z`)
      : toDate(value);
  if (!d) return '';
  const zone =
    typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value)
      ? 'UTC'
      : (ctx.timeZone ?? DEFAULT_TIME_ZONE);
  return new Intl.DateTimeFormat(ctx.locale ?? DEFAULT_LOCALE, {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    timeZone: zone,
  }).format(d);
}

/** Timestamp as dd.MM.yyyy HH:mm in the tenant zone. */
export function formatDateTime(
  value: string | Date | null | undefined,
  ctx: FormatContext = {},
): string {
  if (!value) return '';
  const d = toDate(value);
  if (!d) return '';
  return new Intl.DateTimeFormat(ctx.locale ?? DEFAULT_LOCALE, {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
    timeZone: ctx.timeZone ?? DEFAULT_TIME_ZONE,
  }).format(d);
}

// API money is numeric(20,6): at most 14 integer digits and 6 fractional digits.
// Accept a small superset of decimal text for older callers, but never allocate based
// on an unbounded exponent or convert a decimal string through binary floating point.
const DECIMAL_TEXT = /^([+-]?)(?:(\d+)(?:\.(\d*))?|\.(\d+))(?:[eE]([+-]?\d{1,3}))?$/;
const MAX_MONEY_TEXT = 128;
const MAX_EXPONENT = 30;
const MAX_INTEGER_DIGITS = 30;
const localeDigits = new Map<string, string[]>();

function digitsFor(locale: string): string[] {
  const cached = localeDigits.get(locale);
  if (cached) return cached;
  const formatter = new Intl.NumberFormat(locale, { useGrouping: false, maximumFractionDigits: 0 });
  const digits = Array.from({ length: 10 }, (_, digit) =>
    formatter
      .formatToParts(BigInt(digit))
      .filter((part) => part.type === 'integer')
      .map((part) => part.value)
      .join(''),
  );
  localeDigits.set(locale, digits);
  return digits;
}

function exactMoneyParts(
  text: string,
): { integer: bigint; fraction: string; negative: boolean } | null {
  const trimmed = text.trim();
  if (trimmed.length === 0 || trimmed.length > MAX_MONEY_TEXT) return null;
  const match = DECIMAL_TEXT.exec(trimmed);
  if (!match) return null;
  const exponent = match[5] ? parseInt(match[5], 10) : 0;
  if (Math.abs(exponent) > MAX_EXPONENT) return null;
  const whole = match[2] ?? '0';
  const fraction = match[3] ?? match[4] ?? '';
  const digits = whole + fraction;
  const point = whole.length + exponent;
  const integerText = point <= 0 ? '0' : digits.slice(0, point).padEnd(point, '0');
  const significant = integerText.replace(/^0+(?=\d)/, '');
  if (significant.length > MAX_INTEGER_DIGITS) return null;
  const fractionalText = point < 0 ? '0'.repeat(-point) + digits : digits.slice(point);
  const firstTwo = fractionalText.slice(0, 2).padEnd(2, '0');
  const third = fractionalText[2] ?? '0';
  const cents = BigInt(significant) * 100n + BigInt(firstTwo) + (third >= '5' ? 1n : 0n);
  return {
    integer: cents / 100n,
    fraction: String(cents % 100n).padStart(2, '0'),
    negative: match[1] === '-',
  };
}

function formatExactMoney(text: string, locale: string): string | null {
  const amount = exactMoneyParts(text);
  if (!amount) return null;
  const formatter = new Intl.NumberFormat(locale, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  // A numeric -0 is only a locale template for the sign/literals. No decimal
  // magnitude from the API string enters Number or another floating point value.
  const signed = amount.negative ? (amount.integer === 0n ? -0 : -amount.integer) : amount.integer;
  const digits = digitsFor(locale);
  return formatter
    .formatToParts(signed)
    .map((part) =>
      part.type === 'fraction'
        ? [...amount.fraction].map((digit) => digits[digit.charCodeAt(0) - 48]).join('')
        : part.value,
    )
    .join('');
}

/** Money with the ISO code after the amount, e.g. "1.250,00 TRY", in every locale. */
export function formatMoney(
  amount: number | string | null | undefined,
  currencyCode: string,
  ctx: FormatContext = {},
): string {
  if (amount === null || amount === undefined || amount === '') return '';
  const code = currencyCode.toUpperCase();
  if (typeof amount === 'string') {
    const exact = formatExactMoney(amount, ctx.locale ?? DEFAULT_LOCALE);
    return exact === null ? '' : `${exact} ${code}`;
  }
  if (!Number.isFinite(amount)) return '';
  const number = new Intl.NumberFormat(ctx.locale ?? DEFAULT_LOCALE, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).format(amount);
  return `${number} ${code}`;
}

/**
 * An amount taken off a total, printed as the deduction row of a small sum reads it: a cut of
 * "400" is "-400,00 TRY", and a negative amount — a correction that gives money back — is
 * "+400,00 TRY". Only the sign character of the wire string is read; the digits are
 * `formatMoney`'s, so nothing is parsed, added or rounded here. Zero is printed as zero. The
 * minus is the same hyphen-minus `formatMoney` prints for a negative amount.
 */
export function formatDeduction(
  amount: string | null | undefined,
  currencyCode: string,
  ctx: FormatContext = {},
): string {
  if (amount === null || amount === undefined) return '';
  const text = amount.trim();
  if (isZeroDecimal(text)) return formatMoney(text.replace(/^[+-]/, ''), currencyCode, ctx);
  const givesBack = text.startsWith('-');
  const money = formatMoney(text.replace(/^[+-]/, ''), currencyCode, ctx);
  if (money === '') return '';
  return `${givesBack ? '+' : '-'}${money}`;
}

/**
 * The last day a period with an exclusive end covers: an entitlement valid from 2026-01-01 to
 * 2027-01-01 (exclusive) is printed "31.12.2026", which is what a reader means by "until".
 * Only a calendar date (`YYYY-MM-DD`) is stepped back, in UTC like `formatDate` reads it, so no
 * time zone can move it; anything else is printed as `formatDate` would print it.
 */
export function formatExclusiveEnd(
  value: string | null | undefined,
  ctx: FormatContext = {},
): string {
  if (!value) return '';
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return formatDate(value, ctx);
  const d = new Date(`${value}T00:00:00Z`);
  if (Number.isNaN(d.getTime())) return '';
  d.setUTCDate(d.getUTCDate() - 1);
  return formatDate(d.toISOString().slice(0, 10), ctx);
}

/**
 * A quantity as the server sent it — a decimal string or a whole number — grouped for
 * reading ("38.800", "2,5"). The digits are never parsed into a float or rounded; trailing
 * fraction zeros are dropped and `minimumFractionDigits` pads them back where a unit wants it.
 */
export function formatQuantity(
  value: number | string | null | undefined,
  ctx: FormatContext = {},
  minimumFractionDigits = 0,
): string {
  if (value === null || value === undefined || value === '') return '';
  if (typeof value === 'number' && !Number.isFinite(value)) return '';
  const text = String(value);
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(text);
  if (!match) return text;
  const parts = new Intl.NumberFormat(ctx.locale ?? DEFAULT_LOCALE).formatToParts(1000.1);
  const group = parts.find((part) => part.type === 'group')?.value ?? '.';
  const decimal = parts.find((part) => part.type === 'decimal')?.value ?? ',';
  const integer = match[2]!.replace(/\B(?=(\d{3})+(?!\d))/g, group);
  const fraction = (match[3] ?? '').replace(/0+$/, '').padEnd(minimumFractionDigits, '0');
  return `${match[1]}${integer}${fraction ? decimal + fraction : ''}`;
}

/** Plain number with locale separators. */
export function formatNumber(
  value: number | null | undefined,
  ctx: FormatContext = {},
  digits = 0,
): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '';
  return new Intl.NumberFormat(ctx.locale ?? DEFAULT_LOCALE, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(value);
}

/**
 * Whether a decimal string from the wire is zero ("0", "0.00", "-0.000000"). It reads the
 * digits and nothing else, so no amount is parsed into a float to answer the question.
 */
export function isZeroDecimal(value: string | null | undefined): boolean {
  if (value === null || value === undefined) return false;
  return /^[+-]?0*(?:\.0*)?$/.test(value.trim()) && /\d/.test(value);
}

/**
 * A deadline that is an instant: the date alone when it falls on the last minute of a day in
 * the zone (an authorization valid "to 23:59:59" of its last day is valid to that date), and
 * the date with its time otherwise, so an expiry somebody set to the minute is not rounded.
 */
export function formatDeadline(
  value: string | Date | null | undefined,
  ctx: FormatContext = {},
): string {
  if (!value) return '';
  const d = toDate(value);
  if (!d) return '';
  const parts = new Intl.DateTimeFormat('en-GB', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
    timeZone: ctx.timeZone ?? DEFAULT_TIME_ZONE,
  }).formatToParts(d);
  const hour = parts.find((p) => p.type === 'hour')?.value;
  const minute = parts.find((p) => p.type === 'minute')?.value;
  return hour === '23' && minute === '59' ? formatDate(d, ctx) : formatDateTime(d, ctx);
}
