import type { Settlement } from '@kapsora/api-client';
import { formatDate, useTranslation } from '@kapsora/i18n';

import { settlementOverdue } from './overdue';

/**
 * The due date, and beside it "Vadesi geçti" in the danger colour once the day has passed on a
 * settlement that still owes money — the same words and the same rule as the dashboard.
 */
export function DueDate({
  settlement,
  withLabel = false,
}: {
  settlement: Pick<Settlement, 'status' | 'dueDate'>;
  withLabel?: boolean;
}) {
  const { t } = useTranslation();
  const late = settlementOverdue(settlement);
  return (
    <span className={late ? 'text-danger font-medium' : undefined} data-testid="settlement-due">
      {withLabel ? `${t('billing.office.due')} ` : ''}
      {formatDate(settlement.dueDate)}
      {late ? ` · ${t('billing.office.overdue')}` : ''}
    </span>
  );
}
