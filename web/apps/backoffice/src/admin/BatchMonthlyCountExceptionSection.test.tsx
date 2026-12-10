import type { MonthlyInvoiceStatus } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices, directoryContextKey } from '../api';

const { api, server } = createMockServer();
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

it('shows the published count dimensions beside a factual batch preview', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'policy.publisher');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const section = await screen.findByRole('region', { name: 'Aylık icmal sayısı istisnası' });
  vi.spyOn(services.ops.batchEligibility, 'previewMonthlyBatch').mockResolvedValue({
    applied: true,
    reason: 'source_month_below_threshold',
    sourceFrom: '2026-10-01',
    sourceTo: '2026-10-31',
    originalMinimum: 50,
    originalMaximum: 100,
    effectiveMinimum: 1,
    effectiveMaximum: 5000,
    populationCount: 49,
    definitionVersion: 'monthly-invoice-count-v1',
    dateBasis: 'CREATED_LOCAL_DATE',
    cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY',
    populationGrouping: 'NONE',
    statusSet: ['SUBMITTED', 'IN_BATCH'],
    tenantLocalCoverage: true,
  });
  await user.type(within(section).getByLabelText('İcmal kimliği'), 'sample-batch');
  await user.click(within(section).getByRole('button', { name: 'İcmali önizle' }));
  await within(section).findByText(/Sayım havuzundaki fatura adedi: 49/);
  expect(section).toHaveTextContent('CREATED_LOCAL_DATE');
  expect(section).toHaveTextContent('SAME_PROVIDER_PAYER_DOMAIN_CURRENCY');
  expect(section).toHaveTextContent('SUBMITTED, IN_BATCH');
});

it('discards delayed factual preview after batch input or tenant context changes', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'policy.publisher');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const section = await screen.findByRole('region', { name: 'Aylık icmal sayısı istisnası' });
  const sample = {
    applied: true,
    reason: 'applied',
    sourceFrom: '2026-01-01',
    sourceTo: '2026-01-31',
    originalMinimum: 100,
    originalMaximum: 5000,
    effectiveMinimum: 0,
    effectiveMaximum: 5000,
    populationCount: 49,
    definitionVersion: 'monthly-invoice-count-v1',
    dateBasis: 'INVOICE_DATE',
    cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY',
    populationGrouping: 'NONE',
    statusSet: ['SUBMITTED'],
    tenantLocalCoverage: true as const,
  };
  let resolveFirst!: (value: typeof sample) => void;
  let resolveSecond!: (value: typeof sample) => void;
  const preview = vi
    .spyOn(services.ops.batchEligibility, 'previewMonthlyBatch')
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve;
        }),
    )
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveSecond = resolve;
        }),
    );
  const input = within(section).getByLabelText('İcmal kimliği');
  await user.type(input, 'first-batch');
  await user.click(within(section).getByRole('button', { name: 'İcmali önizle' }));
  await waitFor(() => expect(preview).toHaveBeenCalledTimes(1));
  await user.clear(input);
  await user.type(input, 'second-batch');
  await act(async () => {
    resolveFirst(sample);
  });
  expect(within(section).queryByText(/Sayım havuzundaki fatura adedi/)).not.toBeInTheDocument();
  await user.click(within(section).getByRole('button', { name: 'İcmali önizle' }));
  await waitFor(() => expect(preview).toHaveBeenCalledTimes(2));
  const original = services.store.getState().activeTenant!;
  act(() =>
    services.store.setState({
      activeTenant: {
        ...original,
        tenant: api.tenantByCode('DEMO_B')!,
        canReadHealthFinancePolicy: false,
      },
    }),
  );
  await act(async () => {
    resolveSecond(sample);
  });
  expect(screen.queryByText(/Sayım havuzundaki fatura adedi/)).not.toBeInTheDocument();
});

it('freezes the full activation review and requires explicit acknowledgement', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'policy.publisher');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const section = await screen.findByRole('region', { name: 'Aylık icmal sayısı istisnası' });
  const context = directoryContextKey(services.store.getState());
  const publicationId = crypto.randomUUID();
  const scheduleId = crypto.randomUUID();
  const schedule = {
    id: scheduleId,
    schemaVersion: 2 as const,
    basePublicationId: null,
    authorId: crypto.randomUUID(),
    reasonCode: 'OPERATING_REQUIREMENT',
    createdAt: new Date().toISOString(),
    published: true,
    sourceEvidence: [],
    sourceCoverage: 'UNREFERENCED' as const,
    rules: [
      {
        ruleId: crypto.randomUUID(),
        payerId: null,
        effectiveFrom: '2026-02-01',
        effectiveTo: null,
        grouping: 'NONE' as const,
        carryOvers: [],
        monthlyCountException: {
          definitionVersion: 'monthly-invoice-count-v1' as const,
          dateBasis: 'INVOICE_DATE' as const,
          cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY' as const,
          populationGrouping: 'NONE' as const,
          statuses: [
            'SUBMITTED',
            'IN_BATCH',
            'RETURNED',
            'APPROVED',
            'PARTIALLY_APPROVED',
            'REJECTED',
            'SETTLED',
          ] as MonthlyInvoiceStatus[],
          countMode: 'INVOICE_ROWS' as const,
          populationTiming: 'COMMAND_SNAPSHOT' as const,
          sourceRelation: 'PREVIOUS_CALENDAR_MONTH' as const,
          memberMode: 'ALL_MEMBERS_SOURCE_MONTH' as const,
          thresholdExclusive: 50,
          waive: 'MINIMUM' as const,
        },
      },
    ],
  };
  vi.spyOn(services.ops.batchEligibility, 'schedule').mockResolvedValue(schedule);
  vi.spyOn(services.ops.batchEligibility, 'previewMonthlyActivation').mockResolvedValue({
    ready: true,
    active: false,
    blockers: [],
    checkedCountScheduleId: crypto.randomUUID(),
    checkedCountActivationId: crypto.randomUUID(),
    checkedEligibilityPublicationId: publicationId,
    checkedEligibilityActivationId: crypto.randomUUID(),
    capturedZone: 'Europe/Istanbul',
    exceptionRuleCount: 1,
    reviewFingerprint: 'frozen-review',
    validatorVersion: 'monthly-invoice-count-v1',
  });
  const activate = vi.spyOn(services.ops.batchEligibility, 'activateMonthly');
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'batch-eligibility', 'head'],
      { data: { active: true, publicationId, scheduleId }, etag: `"${publicationId}"` },
    ),
  );
  await waitFor(() =>
    expect(within(section).getByText(/Uygunluk yayını:/)).toHaveTextContent(publicationId),
  );
  await user.click(
    within(section).getByRole('button', { name: 'Etkinleştirme koşullarını denetle' }),
  );
  await within(section).findByText(/1 istisna kuralı/);
  await user.selectOptions(within(section).getByLabelText('Gerekçe'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('button', { name: 'Tam etkiyi incele' }));
  const dialog = screen.getByRole('dialog', { name: 'Aylık istisnayı etkinleştir' });
  expect(dialog).toHaveTextContent('frozen-review');
  expect(dialog).toHaveTextContent('2026-02-01');
  expect(dialog).toHaveTextContent('Gerekçe: İşletim gereksinimi');
  expect(within(dialog).getByRole('button', { name: 'Etkinleştir' })).toBeDisabled();
  await user.click(within(dialog).getByRole('checkbox'));
  expect(within(dialog).getByRole('button', { name: 'Etkinleştir' })).toBeEnabled();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'batch-eligibility', 'head'],
      { data: { active: true, publicationId: crypto.randomUUID(), scheduleId }, etag: '"changed"' },
    ),
  );
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: 'Aylık istisnayı etkinleştir' }),
    ).not.toBeInTheDocument(),
  );
  expect(activate).not.toHaveBeenCalled();
});
