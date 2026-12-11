import { initI18n } from '@kapsora/i18n';
import { describe, expect, it } from 'vitest';
import { backofficeHelpTasks } from './help-tasks';

describe('backoffice task guidance', () => {
  it('only advertises workflows the active tenant can perform', () => {
    initI18n('en');
    expect(backofficeHelpTasks([])).toEqual([]);
    expect(backofficeHelpTasks(['member.manage'], false).map((task) => task.id)).toEqual([]);
    expect(backofficeHelpTasks(['member.manage'], true)).toEqual([]);
    expect(
      backofficeHelpTasks(['member.read', 'member.manage'], true).map((task) => task.id),
    ).toEqual(['member-invitation-create', 'member-invitation-review']);
    expect(
      backofficeHelpTasks(['contract.read', 'contract.publish']).map((task) => task.id),
    ).toEqual(['contract-publication']);
    expect(backofficeHelpTasks(['claim.financial.review']).map((task) => task.id)).toEqual([
      'reimbursement-review',
      'reimbursement-payment',
    ]);
    expect(backofficeHelpTasks(['claim.medical.review']).map((task) => task.id)).toEqual([]);
  });

  it('starts at controls on the currently open record', () => {
    initI18n('en');
    const permissions = [
      'contract.read',
      'contract.publish',
      'claim.financial.review',
      'claim.read',
      'claim.medical.review',
    ];
    const version = backofficeHelpTasks(permissions, false, '/contract-versions/example')[0];
    expect(version?.steps[0]?.target).toBe('[data-tour="contract-version-status"]');
    const reimbursement = backofficeHelpTasks(
      permissions,
      false,
      '/billing/reimbursements/example',
    ).find((task) => task.id === 'reimbursement-review');
    expect(reimbursement?.steps[0]?.target).toBe('[data-tour="reimbursement-review-facts"]');
    const medical = backofficeHelpTasks(permissions, false, '/claims/example').find(
      (task) => task.id === 'inpatient-medical-review',
    );
    expect(medical?.steps[0]?.target).toBe('[data-tour="inpatient-claim-status"]');
  });

  it('offers claim inspection with claim read access and orders medical review first', () => {
    initI18n('tr');
    const list = backofficeHelpTasks(['claim.read'], false, '/claims');
    expect(list.map(({ id }) => id)).toEqual(['claim-inspect']);
    expect(list[0]?.title).toBe('Bir hasar dosyasını incele');
    expect(list[0]?.steps.map(({ advance }) => advance.kind)).toEqual([
      'observe',
      'navigate',
      'observe',
    ]);
    expect(list[0]?.steps[1]?.completionTarget).toBe('[data-tour="claim-detail-status"]');
    const detail = backofficeHelpTasks(
      ['claim.read', 'claim.medical.review'],
      false,
      '/claims/example',
    );
    expect(detail.map(({ id }) => id)).toEqual(['inpatient-medical-review', 'claim-inspect']);
    expect(detail[1]?.steps.map(({ id }) => id)).toEqual(['status']);
  });

  it('provides localized copy and real list routes without record placeholders', () => {
    initI18n('tr');
    const tr = backofficeHelpTasks(['contract.read', 'contract.publish'])[0];
    expect(tr?.title).toMatch(/Sözleşme/);
    expect(tr?.steps[0]?.route).toBe('/contracts');
    expect(tr?.steps[0]?.target).toBe('[data-tour="contract-open"]');
    initI18n('en');
    const en = backofficeHelpTasks(['contract.read', 'contract.publish'])[0];
    expect(en?.title).toMatch(/contract/i);
    expect(en?.steps.every((step) => !step.route?.includes('$'))).toBe(true);
    const financial = backofficeHelpTasks(['claim.financial.review']);
    expect(financial.every((task) => task.steps[0]?.advance.kind === 'observe')).toBe(true);
  });
});
