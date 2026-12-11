import type { SettlementStatus } from '@kapsora/api-client';
import { localToday } from '@kapsora/i18n';

/**
 * The statuses in which a settlement still owes money: the same set the dashboard's
 * "Vadesi geçen mutabakatlar" figure counts. PAID, RECONCILED and CANCELLED owe nothing, and
 * DRAFT and PENDING_APPROVAL are not yet payable.
 */
const OPEN_FOR_PAYMENT = new Set<SettlementStatus>(['APPROVED', 'POSTED', 'PARTIALLY_PAID']);

/**
 * Whether a settlement is past its due date. The settlement carries no overdue flag, so this
 * compares two calendar dates — the due date and the local calendar day — exactly as the
 * dashboard's server-side count does (`due_date < today`). No amount is read or computed.
 */
export function settlementOverdue(
  settlement: { status: SettlementStatus; dueDate: string },
  today: string = localToday(),
): boolean {
  return OPEN_FOR_PAYMENT.has(settlement.status) && settlement.dueDate < today;
}
