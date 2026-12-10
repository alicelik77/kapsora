/** Normalize decimal separators without converting exact API decimals to floats. */
export const claimDecimal = (value: string) => value.trim().replace(',', '.');

export function validClaimDecimal(value: string, positive = false): boolean {
  const normalized = claimDecimal(value);
  return /^\d{1,14}(\.\d{1,6})?$/.test(normalized) && (!positive || /[1-9]/.test(normalized));
}

const MICRO = 1_000_000n;

function micros(value: string): bigint | null {
  const match = /^(\d{1,14})(?:\.(\d{1,6}))?$/.exec(claimDecimal(value));
  if (!match) return null;
  return BigInt(match[1]!) * MICRO + BigInt((match[2] ?? '').padEnd(6, '0'));
}

function plain(value: bigint, separator: string): string {
  const fraction = (value % MICRO).toString().padStart(6, '0').replace(/0+$/, '');
  return fraction ? `${value / MICRO}${separator}${fraction}` : `${value / MICRO}`;
}

/**
 * What one charge takes from the authorization's billable quantity and what it leaves, exact
 * to the API's six decimals. Null when either figure is unreadable or the charge does not fit.
 */
export function claimConsequence(
  reserved: string,
  used: string,
  separator = ',',
): { used: string; remaining: string } | null {
  const held = micros(reserved);
  const taken = micros(used);
  if (held === null || taken === null || taken <= 0n || taken > held) return null;
  return { used: plain(taken, separator), remaining: plain(held - taken, separator) };
}
