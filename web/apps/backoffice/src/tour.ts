import { i18next } from '@kapsora/i18n';
import type { TourStep } from '@kapsora/ui';
import type { NavEntry } from './nav';
import en from './tour/en.json';
import tr from './tour/tr.json';

type CopyKey = keyof typeof tr;

function step(
  key: CopyKey,
  target: string,
  advance: TourStep['advance'],
  options: Partial<Pick<TourStep, 'route' | 'completionTarget' | 'revealTarget'>> = {},
): TourStep {
  const copy = i18next.language.startsWith('en') ? en[key] : tr[key];
  return { id: key, ...copy, target, advance, ...options };
}

/** A single real task chosen from the active tenant's actual permissions. */
export function backofficeTourSteps(
  entries: readonly NavEntry[],
  permissions: readonly string[],
): TourStep[] {
  const has = (permission: string) => permissions.includes(permission);
  const visible = (key: string) => entries.some((entry) => entry.key === key && entry.implemented);
  const financialReviewer = has('invoice.read') && has('batch.review') && visible('billing');

  if (has('member.read') && visible('people') && (has('member.manage') || !financialReviewer)) {
    return [
      step('peopleOpen', '[data-tour="home-people"]', { kind: 'click' }, { route: '/' }),
      step('personSearch', '[data-tour="person-search"]', { kind: 'input' }, { route: '/people' }),
      step(
        'personSubmit',
        '[data-tour="person-search-submit"]',
        { kind: 'click' },
        { route: '/people', completionTarget: '[data-tour="person-results-loaded"]' },
      ),
      step('personResult', '[data-tour="person-result"]', { kind: 'click' }, { route: '/people' }),
      step('personSummary', '[data-tour="person-summary"]', { kind: 'observe' }),
      ...(has('entitlement.read')
        ? [
            step('entitlementTab', '[role="tab"][data-tab="entitlements"]', { kind: 'click' }),
            step('entitlementPanel', '[data-tour="entitlement-loaded"]', { kind: 'observe' }),
          ]
        : []),
    ];
  }

  if (financialReviewer) {
    return [
      step('billingOpen', '[data-tour="home-billing"]', { kind: 'click' }, { route: '/' }),
      step(
        'batchResult',
        '[data-tour="batch-result"]',
        { kind: 'click' },
        { route: '/billing/batches' },
      ),
      step('invoiceDecide', '[data-tour="invoice-decide"]', { kind: 'click' }),
      step('invoiceDecision', '[data-tour="invoice-decision"]', { kind: 'observe' }),
      step(
        'invoiceSave',
        '[data-tour="invoice-save"]',
        { kind: 'click' },
        { completionTarget: '[data-tour="decision-saved"]' },
      ),
      step('batchTotals', '[data-tour="batch-totals"]', { kind: 'observe' }),
      step('batchFinalize', '[data-tour="batch-finalize"]', { kind: 'observe' }),
    ];
  }

  // Every signed-in account has a profile, including accounts with no worklist grants.
  return [
    step('profileOpen', '[data-tour="home-profile"]', { kind: 'click' }, { route: '/' }),
    step(
      'profilePermissions',
      '[data-tour="profile-permissions"]',
      { kind: 'observe' },
      { route: '/profile' },
    ),
  ];
}
