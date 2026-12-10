import { buildWorld } from '@kapsora/api-client/mocks';
import { initI18n } from '@kapsora/i18n';
import { beforeAll, describe, expect, it } from 'vitest';
import { visibleNavEntries } from './nav';
import { backofficeTourSteps } from './tour';

beforeAll(() => initI18n('tr'));

describe('backoffice action tour', () => {
  it('walks a member reader through actual search and record controls', () => {
    const permissions = ['member.read', 'entitlement.read'];
    const steps = backofficeTourSteps(visibleNavEntries(permissions), permissions);
    expect(steps.map((s) => s.id)).toEqual([
      'peopleOpen',
      'personSearch',
      'personSubmit',
      'personResult',
      'personSummary',
      'entitlementTab',
      'entitlementPanel',
    ]);
    expect(steps.map((s) => s.advance.kind)).toEqual([
      'click',
      'input',
      'click',
      'click',
      'observe',
      'click',
      'observe',
    ]);
    expect(steps[3]?.target).toBe('[data-tour="person-result"]');
    expect(steps[5]?.target).toBe('[role="tab"][data-tab="entitlements"]');
    expect(steps.every((s) => s.target && s.missing && !s.title.includes('backoffice.'))).toBe(
      true,
    );
  });

  it('omits entitlement steps without the entitlement permission', () => {
    const permissions = ['member.read'];
    const steps = backofficeTourSteps(visibleNavEntries(permissions), permissions);
    expect(steps.at(-1)?.id).toBe('personSummary');
    expect(steps.some((s) => s.id === 'entitlementTab')).toBe(false);
  });

  it('takes a financial reviewer to a real invoice decision and waits for a saved marker', () => {
    const permissions = ['member.read', 'invoice.read', 'batch.review'];
    const steps = backofficeTourSteps(visibleNavEntries(permissions), permissions);
    expect(steps.map((s) => s.id)).toEqual([
      'billingOpen',
      'batchResult',
      'invoiceDecide',
      'invoiceDecision',
      'invoiceSave',
      'batchTotals',
      'batchFinalize',
    ]);
    expect(steps.find((s) => s.id === 'invoiceSave')?.completionTarget).toBe(
      '[data-tour="decision-saved"]',
    );
    expect(steps.at(-1)?.target).toBe('[data-tour="batch-finalize"]');
    expect(steps.at(-1)?.advance.kind).toBe('observe');
  });

  it('prioritizes person lookup for a manager who can also review batches', () => {
    const permissions = ['member.read', 'member.manage', 'invoice.read', 'batch.review'];
    const steps = backofficeTourSteps(visibleNavEntries(permissions), permissions);
    expect(steps[0]?.id).toBe('peopleOpen');
  });

  it('routes the seeded admin and financial reviewer by their real grants', () => {
    const world = buildWorld({ organizationsPerTenant: 1 });
    const scenario = [
      { username: 'admin.a', firstStep: 'peopleOpen' },
      { username: 'financial.reviewer', firstStep: 'billingOpen' },
    ];
    for (const { username, firstStep } of scenario) {
      const account = world.accounts.find((a) => a.username === username);
      expect(account).toBeDefined();
      const permissions = account!.memberships[0]!.permissions;
      expect(backofficeTourSteps(visibleNavEntries(permissions), permissions)[0]?.id).toBe(
        firstStep,
      );
    }
  });

  it('offers a concrete profile task when neither workflow is permitted', () => {
    const steps = backofficeTourSteps(visibleNavEntries([]), []);
    expect(steps.map((s) => s.id)).toEqual(['profileOpen', 'profilePermissions']);
    expect(steps[0]?.route).toBe('/');
    expect(steps[1]?.route).toBe('/profile');
  });
});
