import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { localDayOffset, localMonthStart, localToday } from './calendar';

describe('local calendar days', () => {
  // Built from local fields, so these hold in any zone the suite runs in. East of UTC the
  // UTC day of 00:30 local is still yesterday, and the old toISOString() code fails them.
  it('reads today from the local calendar, not the UTC one', () => {
    expect(localToday(new Date(2026, 11, 11, 0, 30))).toBe('2026-12-11');
    expect(localToday(new Date(2026, 11, 11, 23, 59))).toBe('2026-12-11');
    expect(localToday(new Date(2026, 0, 1, 0, 0))).toBe('2026-01-01');
  });

  it('pads month, day and year', () => {
    expect(localToday(new Date(2026, 6, 4, 12))).toBe('2026-07-04');
    const early = new Date(2026, 0, 2, 12);
    early.setFullYear(987);
    expect(localToday(early)).toBe('0987-01-02');
  });

  it('counts days on the calendar across month and year ends', () => {
    expect(localDayOffset(0, new Date(2026, 11, 11, 0, 30))).toBe('2026-12-11');
    expect(localDayOffset(30, new Date(2026, 11, 11, 0, 30))).toBe('2027-01-10');
    expect(localDayOffset(1, new Date(2026, 1, 28, 23, 30))).toBe('2026-03-01');
    expect(localDayOffset(-1, new Date(2026, 2, 1, 0, 15))).toBe('2026-02-28');
  });

  it('gives the first of the local month', () => {
    expect(localMonthStart(new Date(2026, 10, 1, 0, 30))).toBe('2026-11-01');
    expect(localMonthStart(new Date(2026, 6, 14, 12))).toBe('2026-07-01');
  });

  // Carried over from the provider's former earningsDates test: a clock that only has
  // calendar fields, as at 00:30 in a zone east of UTC where the UTC day is still yesterday.
  it('reads only the calendar fields of the clock it is given', () => {
    const fields = { getFullYear: () => 2026, getMonth: () => 10, getDate: () => 1 } as Date;
    expect(localToday(fields)).toBe('2026-11-01');
    expect(localMonthStart(fields)).toBe('2026-11-01');
    expect(localDayOffset(-1, fields)).toBe('2026-10-31');
    const ordinary = { getFullYear: () => 2026, getMonth: () => 6, getDate: () => 14 } as Date;
    expect(localMonthStart(ordinary)).toBe('2026-07-01');
    expect(localToday(ordinary)).toBe('2026-07-14');
  });

  it('defaults to the current clock', () => {
    const before = new Date();
    const today = localToday();
    const after = new Date();
    expect([localToday(before), localToday(after)]).toContain(today);
  });
});

// Node re-reads TZ when it is assigned, so these pin a zone whatever the machine runs in.
describe.each([
  ['Europe/Istanbul', -180],
  ['America/New_York', 300],
])('pinned to %s', (zone, januaryOffset) => {
  let saved: string | undefined;
  beforeEach(() => {
    saved = process.env.TZ;
    process.env.TZ = zone;
    // The pin must have taken effect, or the cases below would prove nothing.
    expect(new Date(2026, 0, 15).getTimezoneOffset()).toBe(januaryOffset);
  });
  afterEach(() => {
    if (saved === undefined) delete process.env.TZ;
    else process.env.TZ = saved;
  });

  if (zone === 'Europe/Istanbul') {
    it('turns 21:30 UTC into the next Istanbul day', () => {
      const moment = new Date('2026-12-10T21:30:00Z');
      expect(moment.toISOString().slice(0, 10)).toBe('2026-12-10');
      expect(localToday(moment)).toBe('2026-12-11');
      expect(localDayOffset(30, moment)).toBe('2027-01-10');
      expect(localMonthStart(new Date('2026-11-30T21:30:00Z'))).toBe('2026-12-01');
    });
  } else {
    it('adds a day across a daylight-saving change without skipping or repeating one', () => {
      // 2026-11-01 has 25 hours in New York: 24 h of milliseconds from 00:30 lands on 23:30
      // of the same day, which is the mistake the calendar arithmetic avoids.
      const fallBack = new Date(2026, 10, 1, 0, 30);
      expect(localToday(new Date(fallBack.getTime() + 86_400_000))).toBe('2026-11-01');
      expect(localDayOffset(1, fallBack)).toBe('2026-11-02');
      // 2026-03-08 has 23 hours: 24 h from 23:30 the day before skips to 00:30 of the 9th.
      const springEve = new Date(2026, 2, 7, 23, 30);
      expect(localToday(new Date(springEve.getTime() + 86_400_000))).toBe('2026-03-09');
      expect(localDayOffset(1, springEve)).toBe('2026-03-08');
      expect(localDayOffset(2, springEve)).toBe('2026-03-09');
    });
  }
});
