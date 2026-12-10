import { initI18n } from '@kapsora/i18n';
import { beforeAll, describe, expect, it } from 'vitest';
import { portalNav } from './access';
import { canAutoStartProviderTour, providerTourLanding, providerTourSteps } from './tour';

beforeAll(() => initI18n('tr'));

describe('provider action tour', () => {
  it('takes clinical staff through real eligibility controls and automatic result', () => {
    const nav = portalNav([
      'service_request.create',
      'service_request.submit',
      'member.read',
      'catalog.read',
      'eligibility.check',
    ]);
    const steps = providerTourSteps(nav);
    expect(steps.map((step) => step.id)).toEqual([
      'openEligibility',
      'memberSearch',
      'memberPick',
      'service',
      'date',
      'quantity',
      'result',
    ]);
    expect(steps[0]?.revealTarget).toBe('[data-tour="navigation-toggle"]');
    expect(steps[2]?.completionTarget).toBe('[data-tour="member-picked"]');
    expect(steps.at(-1)?.target).toBe('[data-tour="eligibility-next"]');
    expect(steps.at(-1)?.completionTarget).toBe('[data-tour="eligibility-result"]');
    expect(steps.some((step) => step.target.includes('check-button'))).toBe(false);
  });

  it('keeps an invoice-only reader on invoice list and detail', () => {
    const steps = providerTourSteps(portalNav(['invoice.read']));
    expect(steps.map((step) => step.id)).toEqual([
      'invoiceStatus',
      'invoiceOpen',
      'invoiceDetail',
      'invoiceTotals',
    ]);
    expect(steps[1]?.completionTarget).toBe('[data-tour="invoice-detail-status"]');
  });

  it('starts mixed billing and eligibility permissions on their actual billing landing', () => {
    const permissions = [
      'claim.read',
      'invoice.read',
      'eligibility.check',
      'member.read',
      'catalog.read',
    ];
    const steps = providerTourSteps(portalNav(permissions), permissions);
    expect(steps[0]?.target).toBe('[data-tour="billing-invoice-list"]');
    expect(steps.map((step) => step.id)).not.toContain('memberSearch');
  });

  it('uses actual hotel desk controls for hotel-only staff', () => {
    const steps = providerTourSteps(
      portalNav(['accommodation.property.read', 'accommodation.booking.manage']),
    );
    expect(steps.map((step) => step.id)).toEqual([
      'deskArrivals',
      'deskToken',
      'deskCheckIn',
      'deskDepartures',
    ]);
    expect(steps[2]?.completionTarget).toBe('[data-tour="desk-checked-in"]');
  });

  it('starts batch-only creators on the safe welcome', () => {
    expect(providerTourLanding('/billing/batches/new')).toBe('/');
    expect(canAutoStartProviderTour('/', '/billing/batches/new', false)).toBe(true);
    expect(canAutoStartProviderTour('/', '/billing/batches/new', true)).toBe(false);
  });
});
