import type { BatchStatus, ReimbursementStatus, SettlementStatus } from '@kapsora/api-client';

export interface BillingListSearch<Status extends string> {
  status?: Status;
  cursor?: string;
  createdDateFrom?: string;
  createdDateTo?: string;
  creatorId?: string;
}

export const SETTLEMENT_STATUSES: SettlementStatus[] = [
  'DRAFT',
  'PENDING_APPROVAL',
  'APPROVED',
  'POSTED',
  'PARTIALLY_PAID',
  'PAID',
  'RECONCILED',
  'CANCELLED',
];

// Draft reimbursements belong to the member workflow, not the review desk.
export const REIMBURSEMENT_STATUSES: ReimbursementStatus[] = [
  'SUBMITTED',
  'UNDER_REVIEW',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'REJECTED',
  'PAYMENT_ORDERED',
  'PAID',
  'CANCELLED',
];

// Provider drafts remain in the API sequence but are hidden from the payer review list.
export const BATCH_REVIEW_STATUSES: BatchStatus[] = [
  'SUBMITTED',
  'UNDER_REVIEW',
  'DECIDED',
  'SETTLING',
  'CLOSED',
  'CANCELLED',
];

function validated<Status extends string>(
  raw: Record<string, unknown>,
  statuses: readonly Status[],
): BillingListSearch<Status> {
  const status = statuses.find((value) => value === raw['status']);
  const cursor =
    typeof raw['cursor'] === 'string' &&
    raw['cursor'].length <= 8192 &&
    /^[A-Za-z0-9_.-]+$/.test(raw['cursor'])
      ? raw['cursor']
      : undefined;
  return {
    ...(status ? { status } : {}),
    ...(cursor ? { cursor } : {}),
    ...recordFilterSearch(raw),
  };
}

export function recordFilterSearch(raw: Record<string, unknown>) {
  const date = (key: string) =>
    typeof raw[key] === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(raw[key])
      ? (raw[key] as string)
      : undefined;
  const creatorId =
    typeof raw['creatorId'] === 'string' && /^[0-9a-f]{8}-[0-9a-f-]{27,}$/i.test(raw['creatorId'])
      ? raw['creatorId']
      : undefined;
  const createdDateFrom = date('createdDateFrom');
  const createdDateTo = date('createdDateTo');
  return {
    ...(createdDateFrom ? { createdDateFrom } : {}),
    ...(createdDateTo ? { createdDateTo } : {}),
    ...(creatorId ? { creatorId } : {}),
  };
}

export const settlementListSearch = (raw: Record<string, unknown>) =>
  validated(raw, SETTLEMENT_STATUSES);

export const reimbursementListSearch = (raw: Record<string, unknown>) =>
  validated(raw, REIMBURSEMENT_STATUSES);

export const billingBatchListSearch = (raw: Record<string, unknown>) =>
  validated(raw, BATCH_REVIEW_STATUSES);

export const RECONCILIATION_STATUSES = ['BALANCED', 'DIFFERENCES', 'FAILED'] as const;
export const RECONCILIATION_SCOPES = ['TENANT', 'PROVIDER'] as const;

export const reconciliationListSearch = (raw: Record<string, unknown>) => {
  const scope = RECONCILIATION_SCOPES.find((value) => value === raw['scope']);
  return { ...validated(raw, RECONCILIATION_STATUSES), ...(scope ? { scope } : {}) };
};

export const canRetainListRows = (status: number) =>
  status === 0 || status === 408 || status === 429 || status >= 500;
