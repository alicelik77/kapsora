import { i18next } from '@kapsora/i18n';
import type { TourStep } from '@kapsora/ui';
import { memberTourCopy, type MemberTourCopyKey } from './portalTourContent';

function step(
  id: MemberTourCopyKey,
  target: string,
  route: string,
  kind: TourStep['advance']['kind'],
  completionTarget?: string,
): TourStep {
  return {
    id,
    ...memberTourCopy(i18next.language, id),
    target,
    route,
    advance: { kind },
    ...(completionTarget ? { completionTarget } : {}),
  };
}

export function memberTourSteps(): TourStep[] {
  return [
    step(
      'reimbursements',
      '[data-tour="member-nav-reimbursements"]',
      '/',
      'navigate',
      '[data-tour="new-reimbursement"], [data-tour="reimbursement-service"]',
    ),
    step(
      'new',
      '[data-tour="new-reimbursement"]',
      '/reimbursements',
      'navigate',
      '[data-tour="reimbursement-service"]',
    ),
    step('service', '[data-tour="reimbursement-service"]', '/reimbursements/new', 'input'),
    step('date', '[data-tour="reimbursement-date"]', '/reimbursements/new', 'input'),
    step('provider', '[data-tour="reimbursement-provider"]', '/reimbursements/new', 'input'),
    step('amount', '[data-tour="reimbursement-amount"]', '/reimbursements/new', 'input'),
    step(
      'createRequest',
      '[data-tour="create-request"]',
      '/reimbursements/new',
      'click',
      '[data-tour="receipt-upload"]',
    ),
    step(
      'upload',
      '[data-tour="receipt-upload"]',
      '/reimbursements/new',
      'click',
      '[data-tour="receipt-scan"]',
    ),
    step(
      'scan',
      '[data-tour="receipt-scan"]',
      '/reimbursements/new',
      'observe',
      '[data-tour="receipt-clean"]',
    ),
    step(
      'submitRequest',
      '[data-tour="submit-request"]',
      '/reimbursements/new',
      'click',
      '[data-tour="request-gate-status"]',
    ),
    step(
      'gate',
      '[data-tour="request-gate-status"]',
      '/reimbursements/new',
      'observe',
      '[data-tour="reimbursement-account"]',
    ),
    step('account', '[data-tour="reimbursement-account"]', '/reimbursements/new', 'input'),
    step(
      'create',
      '[data-tour="create-reimbursement"]',
      '/reimbursements/new',
      'click',
      '[data-tour="reimbursement-detail"]',
    ),
    step('result', '[data-tour="reimbursement-detail"]', '', 'observe'),
  ];
}
