/**
 * Calendar days as the person at the screen counts them: `YYYY-MM-DD` built from the local
 * calendar fields of the browser's clock.
 *
 * `new Date().toISOString().slice(0, 10)` is the UTC day. In Türkiye (UTC+3) that is still
 * yesterday from 00:00 to 03:00, so a form that defaults to it asks about the wrong day — a
 * member enrolled today looks uncovered. Every "today" a user picks or sees comes from here.
 *
 * Only `getFullYear`, `getMonth` and `getDate` are read from `now`, and day arithmetic is
 * done on the calendar, never by adding 24 hours of milliseconds, so a daylight-saving
 * change cannot move the answer to a neighbouring day.
 */

function isoDay(year: number, monthIndex: number, day: number): string {
  const pad = (n: number, width: number) => String(n).padStart(width, '0');
  return `${pad(year, 4)}-${pad(monthIndex + 1, 2)}-${pad(day, 2)}`;
}

/** Today's local calendar day as `YYYY-MM-DD`. */
export function localToday(now: Date = new Date()): string {
  return isoDay(now.getFullYear(), now.getMonth(), now.getDate());
}

/** The local calendar day `days` after today (negative: before), as `YYYY-MM-DD`. */
export function localDayOffset(days: number, now: Date = new Date()): string {
  // Noon, so the constructed moment exists even where a clock change skips midnight.
  const shifted = new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, 12);
  return localToday(shifted);
}

/** The first day of the current local month as `YYYY-MM-DD`. */
export function localMonthStart(now: Date = new Date()): string {
  return isoDay(now.getFullYear(), now.getMonth(), 1);
}
