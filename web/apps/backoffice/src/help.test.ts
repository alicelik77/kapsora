import { helpPage, initI18n } from '@kapsora/i18n';
import { beforeAll, describe, expect, it } from 'vitest';
import { HELP_ROUTES, helpRoutesForLocation } from './help';

beforeAll(() => {
  initI18n('tr');
});

describe('page help', () => {
  it('selects clinical access history help only for the person audit tab', () => {
    expect(
      helpRoutesForLocation('/people/person-1', { tab: 'accessLog' })['/people/$personId'],
    ).toBe('personAccessHistory');
    expect(helpRoutesForLocation('/people/person-1', {})['/people/$personId']).toBe('person');
    expect(helpRoutesForLocation('/people/person-1', { tab: 'health' })['/people/$personId']).toBe(
      'person',
    );
    expect(
      helpRoutesForLocation('/people/person-1/nested', { tab: 'accessLog' })['/people/$personId'],
    ).toBe('person');
    expect(helpRoutesForLocation('/people/new', { tab: 'accessLog' })['/people/new']).toBe(
      'personNew',
    );
  });

  it('is written for every route in the table and for the app itself', () => {
    const keys = [...new Set(Object.values(HELP_ROUTES)), 'app'];
    const missing = keys.filter((key) => helpPage('backoffice', key) === undefined);
    expect(missing).toEqual([]);
  });

  it('says what each page is for, in whole sentences', () => {
    const keys = [...new Set(Object.values(HELP_ROUTES)), 'app'];
    for (const key of keys) {
      const page = helpPage('backoffice', key);
      expect(page?.title, key).toBeTruthy();
      expect(page?.purpose, key).toMatch(/\.$/);
      for (const entry of [
        ...(page?.sections ?? []),
        ...(page?.actions ?? []),
        ...(page?.statuses ?? []),
      ]) {
        expect(entry.label, `${key}: ${entry.label}`).toBeTruthy();
        expect(entry.body, `${key}: ${entry.label}`).toMatch(/\.$/);
      }
    }
  });

  it('has bilingual steps, tips and cautions for the key workflows', () => {
    const keys = [
      'adminInvitations',
      'adminInvitation',
      'memberInvitations',
      'memberInvitation',
      'contractVersion',
      'reimbursement',
      'claim',
      'personAccessHistory',
    ];
    for (const locale of ['tr', 'en'] as const) {
      initI18n(locale);
      for (const key of keys) {
        const page = helpPage('backoffice', key);
        if (key === 'personAccessHistory') {
          expect(page?.title).toBe(
            locale === 'tr'
              ? '\u004b\u0069\u015f\u0069\u006e\u0069\u006e\u0020\u006b\u006c\u0069\u006e\u0069\u006b\u0020\u0065\u0072\u0069\u015f\u0069\u006d\u0020\u0067\u0065\u00e7\u006d\u0069\u015f\u0069'
              : 'Person clinical access history',
          );
        }
        expect(page?.guideSteps?.length, `${locale}:${key}:steps`).toBeGreaterThan(0);
        expect(page?.tips?.length, `${locale}:${key}:tips`).toBeGreaterThan(0);
        expect(page?.cautions?.length, `${locale}:${key}:cautions`).toBeGreaterThan(0);
      }
    }
  });
});
