import { expect, it } from 'vitest';
import {
  validCivil,
  validateBatchEligibilityRules,
  canonicalMonthlyStatuses,
  emptyMonthlyCountException,
  type RuleDraft,
} from './batchEligibilityValidation';

const rule = (patch: Partial<RuleDraft> = {}): RuleDraft => ({
  payerId: '',
  effectiveFrom: '2026-01-01',
  effectiveTo: '2027-01-01',
  grouping: 'NONE',
  carryOvers: [],
  ...patch,
});

it('requires explicit monthly threshold and preserves the ordinary lifecycle status cohort', () => {
  const monthly = emptyMonthlyCountException();
  expect(
    validateBatchEligibilityRules([rule({ monthlyCountException: monthly })])[
      'rules.0.monthlyCountException.thresholdExclusive'
    ],
  ).toBeDefined();
  const valid = {
    ...monthly,
    dateBasis: 'INVOICE_DATE' as const,
    cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY' as const,
    populationGrouping: 'NONE' as const,
    thresholdExclusive: 50,
    waive: 'BOTH' as const,
  };
  expect(validateBatchEligibilityRules([rule({ monthlyCountException: valid })])).toEqual({});
  expect(
    validateBatchEligibilityRules([
      rule({
        monthlyCountException: {
          ...valid,
          statuses: valid.statuses.filter((status) => status !== 'RETURNED'),
        },
      }),
    ])['rules.0.monthlyCountException.statuses'],
  ).toBeDefined();
  expect(
    validateBatchEligibilityRules([
      rule({
        monthlyCountException: { ...valid, statuses: [...valid.statuses, 'DRAFT', 'DRAFT'] },
      }),
    ])['rules.0.monthlyCountException.statuses'],
  ).toBeDefined();
  expect(canonicalMonthlyStatuses(['CANCELLED', 'SUBMITTED', 'DRAFT', 'IN_BATCH'])).toEqual([
    'DRAFT',
    'SUBMITTED',
    'IN_BATCH',
    'CANCELLED',
  ]);
});

it('validates civil dates without timezone conversion or a fabricated upper bound', () => {
  expect(validCivil('9999-12-31')).toBe(true);
  expect(validCivil('0000-01-01')).toBe(false);
  expect(validCivil('2026-02-29')).toBe(false);
  expect(validCivil('2024-02-29')).toBe(true);
  expect(validateBatchEligibilityRules([rule({ effectiveTo: '' })])).toEqual({});
});

it('validates replacement rules, half-open scope overlap and two-dimensional carry rectangles', () => {
  const first = rule({
    carryOvers: [
      {
        sourceFrom: '2025-12-01',
        sourceTo: '2025-12-31',
        targetFrom: '2026-01-01',
        targetTo: '2026-01-31',
      },
      {
        sourceFrom: '2025-12-15',
        sourceTo: '2025-12-20',
        targetFrom: '2026-01-15',
        targetTo: '2026-02-01',
      },
    ],
  });
  expect(validateBatchEligibilityRules([first])['rules.0.carryOvers.1']).toMatch(/çakışan/);
  expect(
    validateBatchEligibilityRules([first, rule({ effectiveFrom: '2027-01-01' })])['rules.1'],
  ).toBeUndefined();
  expect(
    validateBatchEligibilityRules([first, rule({ effectiveFrom: '2026-12-31' })])['rules.1'],
  ).toMatch(/çakışamaz/);
  expect(
    validateBatchEligibilityRules([first, rule({ payerId: 'payer', effectiveFrom: '2026-12-31' })])[
      'rules.1'
    ],
  ).toBeUndefined();
});

it('rejects reversed and unbounded carry sources and technical limits', () => {
  const errors = validateBatchEligibilityRules([
    rule({
      carryOvers: [
        {
          sourceFrom: '2026-01-02',
          sourceTo: '2026-01-01',
          targetFrom: '2026-01-01',
          targetTo: '2026-01-10',
        },
      ],
    }),
  ]);
  expect(errors['rules.0.carryOvers.0.sourceTo']).toBeDefined();
  expect(errors['rules.0.carryOvers.0.targetFrom']).toBeDefined();
  expect(validateBatchEligibilityRules(Array.from({ length: 101 }, () => rule())).rules).toMatch(
    /100/,
  );
});
