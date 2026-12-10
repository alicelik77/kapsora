import type { NavEntry } from '../nav';

export type HomeTaskKey =
  | 'reviewInvoices'
  | 'viewInvoices'
  | 'approveSettlements'
  | 'recordPayments'
  | 'viewSettlements'
  | 'reviewReimbursements'
  | 'reviewMedicalReports'
  | 'reviewMedicalClaims'
  | 'reviewFinancialClaims'
  | 'manageMembers'
  | 'viewMembers'
  | 'reviewRequests'
  | 'createRequests'
  | 'viewRequests'
  | 'viewClaims'
  | 'openWorklist'
  | 'openArea';

export interface HomeTask {
  entry: NavEntry;
  copyKey: HomeTaskKey;
}

/** Pick a few reachable next steps from grants, without implying that work is waiting. */
export function homeTasks(
  entries: readonly NavEntry[],
  permissions: readonly string[],
): HomeTask[] {
  const has = (permission: string) => permissions.includes(permission);
  const find = (key: string) => entries.find((entry) => entry.key === key);
  const tasks: HomeTask[] = [];
  const add = (key: string, copyKey: HomeTaskKey) => {
    const entry = find(key);
    if (entry && !tasks.some((task) => task.entry.key === key)) tasks.push({ entry, copyKey });
  };

  const billing = find('billing');
  if (billing?.path === '/billing/batches' && has('batch.review')) {
    add('billing', 'reviewInvoices');
  } else if (billing?.path === '/billing/settlements') {
    add(
      'billing',
      has('settlement.approve')
        ? 'approveSettlements'
        : has('settlement.record_payment')
          ? 'recordPayments'
          : 'viewSettlements',
    );
  } else if (billing?.path === '/billing/reimbursements') {
    add('billing', 'reviewReimbursements');
  }

  // Put specialist decisions first, then the member and request work those grants allow.
  if (has('health.medical_report.review')) add('medicalReports', 'reviewMedicalReports');
  if (has('claim.medical.review')) add('claims', 'reviewMedicalClaims');
  if (has('claim.financial.review')) add('claims', 'reviewFinancialClaims');
  if (has('member.manage')) add('people', 'manageMembers');
  if (has('service_request.review')) add('requests', 'reviewRequests');
  else if (has('service_request.create')) add('requests', 'createRequests');
  if (has('worklist.read')) add('worklist', 'openWorklist');
  if (has('member.read')) add('people', 'viewMembers');
  if (has('service_request.read')) add('requests', 'viewRequests');
  if (has('claim.read')) add('claims', 'viewClaims');
  if (billing?.path === '/billing/batches') add('billing', 'viewInvoices');

  // A role with only a specialist read grant still gets a useful route.
  for (const entry of entries) add(entry.key, 'openArea');
  return tasks.slice(0, 3);
}
