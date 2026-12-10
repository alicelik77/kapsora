import { describe, expect, it } from 'vitest';

import { monthStart, today } from './earningsDates';

describe('earnings local date defaults', () => {
  it('keeps a local first-of-month date when UTC is still on the prior day', () => {
    // At 00:30 in a positive-offset timezone, the UTC representation is still yesterday.
    const localMidnight = {
      getFullYear: () => 2026,
      getMonth: () => 10,
      getDate: () => 1,
    } as Date;

    expect(today(localMidnight)).toBe('2026-11-01');
    expect(monthStart(localMidnight)).toBe('2026-11-01');
  });

  it('uses the current local month and day on an ordinary date', () => {
    const localDate = {
      getFullYear: () => 2026,
      getMonth: () => 6,
      getDate: () => 14,
    } as Date;

    expect(monthStart(localDate)).toBe('2026-07-01');
    expect(today(localDate)).toBe('2026-07-14');
  });
});
