export type CarryRange = {
  sourceFrom: string;
  sourceTo: string;
  targetFrom: string;
  targetTo: string;
};

export type RuleDraft = {
  payerId: string;
  effectiveFrom: string;
  effectiveTo: string;
  grouping: 'NONE' | 'HEALTH_CASE_TYPE';
  carryOvers: CarryRange[];
  monthlyCountException?: MonthlyCountExceptionDraft | null;
};

export type MonthlyCountExceptionDraft = Omit<
  MonthlyCountExceptionInput,
  'dateBasis' | 'cohort' | 'populationGrouping' | 'waive'
> & {
  dateBasis: MonthlyCountExceptionInput['dateBasis'] | '';
  cohort: MonthlyCountExceptionInput['cohort'] | '';
  populationGrouping: MonthlyCountExceptionInput['populationGrouping'] | '';
  waive: MonthlyCountExceptionInput['waive'] | '';
};

export const emptyMonthlyCountException = (): MonthlyCountExceptionDraft => ({
  definitionVersion: 'monthly-invoice-count-v1',
  dateBasis: '',
  cohort: '',
  populationGrouping: '',
  statuses: [...MONTHLY_ORDINARY_STATUSES],
  countMode: 'INVOICE_ROWS',
  populationTiming: 'COMMAND_SNAPSHOT',
  sourceRelation: 'PREVIOUS_CALENDAR_MONTH',
  memberMode: 'ALL_MEMBERS_SOURCE_MONTH',
  thresholdExclusive: 0,
  waive: '',
});

export function completeMonthlyCountException(
  draft: MonthlyCountExceptionDraft,
): MonthlyCountExceptionInput | null {
  if (!draft.dateBasis || !draft.cohort || !draft.populationGrouping || !draft.waive) return null;
  return {
    ...draft,
    dateBasis: draft.dateBasis,
    cohort: draft.cohort,
    populationGrouping: draft.populationGrouping,
    waive: draft.waive,
  };
}

export function canonicalMonthlyStatuses(statuses: MonthlyInvoiceStatus[]): MonthlyInvoiceStatus[] {
  const order: readonly MonthlyInvoiceStatus[] = [
    'DRAFT',
    ...MONTHLY_ORDINARY_STATUSES,
    'CANCELLED',
  ];
  return order.filter((status) => statuses.includes(status));
}

export function validCivil(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith('0000')) return false;
  const [year, month, day] = value.split('-').map(Number);
  const leap = year! % 4 === 0 && (year! % 100 !== 0 || year! % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return month! >= 1 && month! <= 12 && day! >= 1 && day! <= days[month! - 1]!;
}

const overlaps = (aFrom: string, aTo: string, bFrom: string, bTo: string) =>
  aFrom <= bTo && bFrom <= aTo;

/** Field paths correspond to the complete proposal sent to the server. */
export function validateBatchEligibilityRules(rules: RuleDraft[]): Record<string, string> {
  const errors: Record<string, string> = {};
  if (rules.length > 100) errors.rules = 'En fazla 100 kural eklenebilir.';
  rules.forEach((rule, index) => {
    const path = `rules.${index}`;
    if (!validCivil(rule.effectiveFrom))
      errors[`${path}.effectiveFrom`] = 'Geçerli bir başlangıç tarihi seçin.';
    if (rule.effectiveTo && !validCivil(rule.effectiveTo))
      errors[`${path}.effectiveTo`] = 'Geçerli bir bitiş tarihi seçin.';
    if (rule.effectiveTo && rule.effectiveFrom >= rule.effectiveTo)
      errors[`${path}.effectiveTo`] = 'Bitiş tarihi başlangıçtan sonra olmalıdır.';
    if (rule.carryOvers.length > 100)
      errors[`${path}.carryOvers`] = 'En fazla 100 istisna eklenebilir.';
    const monthly = rule.monthlyCountException;
    if (monthly) {
      const monthlyPath = `${path}.monthlyCountException`;
      if (
        monthly.definitionVersion !== 'monthly-invoice-count-v1' ||
        !(['INVOICE_DATE', 'CREATED_LOCAL_DATE'] as string[]).includes(monthly.dateBasis) ||
        !(
          ['SAME_PROVIDER_PAYER_DOMAIN_CURRENCY', 'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS'] as string[]
        ).includes(monthly.cohort) ||
        !(['NONE', 'HEALTH_CASE_TYPE'] as string[]).includes(monthly.populationGrouping) ||
        monthly.countMode !== 'INVOICE_ROWS' ||
        monthly.populationTiming !== 'COMMAND_SNAPSHOT' ||
        monthly.sourceRelation !== 'PREVIOUS_CALENDAR_MONTH' ||
        monthly.memberMode !== 'ALL_MEMBERS_SOURCE_MONTH' ||
        !(['MINIMUM', 'MAXIMUM', 'BOTH'] as string[]).includes(monthly.waive)
      )
        errors[monthlyPath] = 'Desteklenmeyen aylık istisna tanımı.';
      if (
        !Number.isInteger(monthly.thresholdExclusive) ||
        monthly.thresholdExclusive < 1 ||
        monthly.thresholdExclusive > 5000
      )
        errors[`${monthlyPath}.thresholdExclusive`] =
          'Eşik 1 ile 5000 arasında tam sayı olmalıdır.';
      if (
        new Set(monthly.statuses).size !== monthly.statuses.length ||
        monthly.statuses.some(
          (status) =>
            !(['DRAFT', ...MONTHLY_ORDINARY_STATUSES, 'CANCELLED'] as string[]).includes(status),
        ) ||
        MONTHLY_ORDINARY_STATUSES.some((status) => !monthly.statuses.includes(status))
      )
        errors[`${monthlyPath}.statuses`] =
          'Yedi olağan yaşam döngüsü durumu zorunludur; tekrar olamaz.';
    }
    rule.carryOvers.forEach((range, j) => {
      const item = `${path}.carryOvers.${j}`;
      for (const key of ['sourceFrom', 'sourceTo', 'targetFrom', 'targetTo'] as const) {
        if (!validCivil(range[key])) errors[`${item}.${key}`] = 'Geçerli bir tarih seçin.';
      }
      if (range.sourceFrom > range.sourceTo)
        errors[`${item}.sourceTo`] = 'Kaynak bitişi başlangıçtan önce olamaz.';
      if (range.targetFrom > range.targetTo)
        errors[`${item}.targetTo`] = 'Hedef bitişi başlangıçtan önce olamaz.';
      if (range.sourceTo >= range.targetFrom)
        errors[`${item}.targetFrom`] = 'Hedef dönemi kaynak döneminden sonra başlamalıdır.';
      if (
        range.targetTo < rule.effectiveFrom ||
        (rule.effectiveTo && range.targetFrom >= rule.effectiveTo)
      )
        errors[`${item}.targetFrom`] = 'Hedef aralığı kuralın yürürlük dönemiyle kesişmelidir.';
      for (let k = 0; k < j; k += 1) {
        const other = rule.carryOvers[k]!;
        if (
          overlaps(range.sourceFrom, range.sourceTo, other.sourceFrom, other.sourceTo) &&
          overlaps(range.targetFrom, range.targetTo, other.targetFrom, other.targetTo)
        )
          errors[item] = 'Kaynak ve hedef aralıkları birlikte çakışan istisnalar olamaz.';
      }
    });
    for (let j = 0; j < index; j += 1) {
      const other = rules[j]!;
      if (
        rule.payerId === other.payerId &&
        rule.effectiveFrom < (other.effectiveTo || '9999-12-31~') &&
        other.effectiveFrom < (rule.effectiveTo || '9999-12-31~')
      )
        errors[path] = 'Aynı kapsamda yürürlük dönemleri çakışamaz.';
    }
  });
  return errors;
}
import {
  MONTHLY_ORDINARY_STATUSES,
  type MonthlyCountExceptionInput,
  type MonthlyInvoiceStatus,
} from '@kapsora/api-client';
