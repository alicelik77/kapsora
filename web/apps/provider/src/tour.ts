import { i18next } from '@kapsora/i18n';
import type { TourStep } from '@kapsora/ui';
import { providerTourCopy, type ProviderTourCopyKey } from './portalTourContent';

/** Batch-only creators start on a read-only welcome, not the creation form. */
export function providerTourLanding(landing: string | null): string | null {
  return landing === '/billing/batches/new' ? '/' : landing;
}

export function canAutoStartProviderTour(
  pathname: string,
  landing: string | null,
  helpOpen: boolean,
): boolean {
  return landing !== null && pathname === providerTourLanding(landing) && !helpOpen;
}

function step(
  id: ProviderTourCopyKey,
  target: string,
  route: string,
  kind: TourStep['advance']['kind'],
  completionTarget?: string,
): TourStep {
  return {
    id,
    ...providerTourCopy(i18next.language, id),
    target,
    route,
    advance: { kind },
    ...(completionTarget ? { completionTarget } : {}),
  };
}

/** Choose one actual workflow from the same permission-filtered navigation as the shell. */
export function providerTourSteps(
  nav: readonly { key: string; path: string }[],
  permissions: readonly string[] = [],
): TourStep[] {
  const paths = new Map(nav.map((entry) => [entry.key, entry.path]));
  if (
    paths.has('eligibility') &&
    (paths.has('newRequest') || (!paths.has('billing') && !paths.has('desk')))
  ) {
    return [
      ...(paths.has('newRequest')
        ? [
            {
              ...step(
                'openEligibility',
                '[data-tour="provider-nav-eligibility"]',
                '/',
                'navigate',
                '[data-tour="eligibility-screen"]',
              ),
              revealTarget: '[data-tour="navigation-toggle"]',
            },
          ]
        : []),
      step('memberSearch', '[data-tour="member-search"]', '/eligibility', 'input'),
      step(
        'memberPick',
        '[data-tour="member-candidate"]',
        '/eligibility',
        'click',
        '[data-tour="member-picked"]',
      ),
      step('service', '[data-tour="eligibility-service"]', '/eligibility', 'input'),
      step('date', '[data-tour="eligibility-date"]', '/eligibility', 'observe'),
      step('quantity', '[data-tour="eligibility-quantity"]', '/eligibility', 'observe'),
      step(
        'result',
        '[data-tour="eligibility-next"]',
        '/eligibility',
        'observe',
        '[data-tour="eligibility-result"]',
      ),
    ];
  }
  if (
    paths.get('billing') === '/billing/invoices' ||
    (paths.get('billing') === '/billing' && permissions.includes('invoice.read'))
  ) {
    return [
      ...(paths.get('billing') === '/billing'
        ? [
            step(
              'invoiceList',
              '[data-tour="billing-invoice-list"]',
              '/billing',
              'click',
              '[data-tour="invoice-status-filter"]',
            ),
          ]
        : []),
      step('invoiceStatus', '[data-tour="invoice-status-filter"]', '/billing/invoices', 'input'),
      step(
        'invoiceOpen',
        '[data-tour="invoice-open"]',
        '/billing/invoices',
        'click',
        '[data-tour="invoice-detail-status"]',
      ),
      step('invoiceDetail', '[data-tour="invoice-detail-status"]', '', 'observe'),
      step('invoiceTotals', '[data-tour="invoice-allocation-totals"]', '', 'observe'),
    ];
  }
  if (paths.has('desk')) {
    return [
      step('deskArrivals', '[data-tour="desk-arrivals"]', '/lodging/desk', 'observe'),
      step('deskToken', '[data-tour="desk-token"]', '/lodging/desk', 'input'),
      step(
        'deskCheckIn',
        '[data-tour="desk-check-in"]',
        '/lodging/desk',
        'click',
        '[data-tour="desk-checked-in"]',
      ),
      step('deskDepartures', '[data-tour="desk-departures"]', '/lodging/desk', 'observe'),
    ];
  }
  return [step('access', '[data-tour="provider-help"]', paths.get('billing') ?? '/', 'observe')];
}
