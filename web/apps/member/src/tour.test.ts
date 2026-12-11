import { initI18n } from '@kapsora/i18n';
import { beforeAll, expect, it } from 'vitest';
import { memberTourSteps } from './tour';

beforeAll(() => initI18n('tr'));

it('guides the real reimbursement workflow with server-confirmed transitions', () => {
  const steps = memberTourSteps();
  expect(steps[0]?.target).toBe('[data-tour="member-nav-reimbursements"]');
  expect(steps[1]?.target).toBe('[data-tour="new-reimbursement"]');
  expect(steps.find((step) => step.id === 'createRequest')?.completionTarget).toBe(
    '[data-tour="receipt-upload"]',
  );
  expect(steps.find((step) => step.id === 'submitRequest')?.completionTarget).toBe(
    '[data-tour="request-gate-status"]',
  );
  expect(steps.find((step) => step.id === 'scan')?.completionTarget).toBe(
    '[data-tour="receipt-clean"]',
  );
  expect(steps.find((step) => step.id === 'gate')?.completionTarget).toBe(
    '[data-tour="reimbursement-account"]',
  );
  expect(steps.find((step) => step.id === 'create')?.completionTarget).toBe(
    '[data-tour="reimbursement-detail"]',
  );
  expect(
    steps
      .filter((step) => step.advance.kind === 'click')
      .every((step) => Boolean(step.completionTarget)),
  ).toBe(true);
});
