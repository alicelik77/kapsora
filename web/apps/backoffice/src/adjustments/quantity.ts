import { formatMoney, formatQuantity } from '@kapsora/i18n';

/**
 * Quantities and money cross the wire as decimal strings (`numeric(20,6)`), so nothing
 * here parses them into a number: the shared formatters group the exact digits for reading
 * ("-1,5", "38.800", "1.250,00 TRY") and the sign is read from the text. No resulting balance
 * is ever computed in the browser.
 */

/** True when the decimal takes entitlement away. */
export function isNegativeDecimal(value: string): boolean {
  return value.trim().startsWith('-');
}

/** Drops the trailing zeros of the scale; the digits that carry meaning are untouched. */
export function trimDecimal(value: string): string {
  return value
    .trim()
    .replace(/(\.\d*?)0+$/, '$1')
    .replace(/\.$/, '');
}

/** A balance as text: money with its ISO code, any other unit as a grouped quantity. */
export function quantityText(
  value: string,
  unitType?: string,
  currencyCode?: string | null,
): string {
  const trimmed = trimDecimal(value);
  if (unitType === 'MONEY' && currencyCode) return formatMoney(trimmed, currencyCode) || trimmed;
  return formatQuantity(trimmed) || trimmed;
}

/**
 * The delta with its sign spelled out, e.g. "+12" or "-1,50 TRY". The plus is prepended
 * as text; a minus already sits in the value the server sent.
 */
export function signedQuantityText(
  value: string,
  unitType?: string,
  currencyCode?: string | null,
): string {
  const trimmed = trimDecimal(value).replace(/^\+/, '');
  const text = quantityText(trimmed, unitType, currencyCode);
  return trimmed.startsWith('-') ? text : `+${text}`;
}
