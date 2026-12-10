import { ApiError } from '@kapsora/api-client';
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
  initI18n('en');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function fixture(username: string) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/User name/i), username);
  await user.type(screen.getByLabelText(/^Password/i), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
  await screen.findByTestId('health-finance-policy-page');
  return { services, user };
}

function published(
  services: Awaited<ReturnType<typeof fixture>>['services'],
  id = crypto.randomUUID(),
) {
  const context = directoryContextKey(services.store.getState());
  act(() =>
    services.queryClient.setQueryData(['admin-health-finance-policy', context, 'head'], {
      data: { headRevisionId: id, schedule: { scheduleRevisionId: id, entries: [] } },
      etag: `"${id}"`,
    }),
  );
  return id;
}

it('shows activation scope to a reader without offering a mutation', async () => {
  await fixture('policy.reader');
  const section = await screen.findByRole('region', { name: 'Invoice policy activation' });
  expect(within(section).getByText(/No invoice field has been activated/)).toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Activate invoice field' }),
  ).not.toBeInTheDocument();
  expect(within(section).getByText(/one currency at a time/)).toBeInTheDocument();
});

it('binds readiness to field, currency and published head', async () => {
  const { services, user } = await fixture('policy.author');
  const id = published(services);
  const preview = vi
    .spyOn(services.ops.healthFinancePolicy, 'previewInvoiceActivation')
    .mockResolvedValue({
      ready: true,
      blockers: [],
      fieldKey: 'billing.allocation_tolerance',
      currencySelector: 'EUR',
      checkingCurrency: 'EUR',
      checkedScheduleRevisionId: id,
      legacyValue: '0.01',
      legacySourceStatus: 'absent',
      legacyCreatedAt: null,
      legacyUpdatedAt: null,
      legacyRowVersion: null,
      coverageDatePartitions: 1,
      coveragePayerContexts: 1,
      reviewFingerprint: 'review-1',
    });
  const section = await screen.findByRole('region', { name: 'Invoice policy activation' });
  await user.selectOptions(
    within(section).getByLabelText('Invoice field to activate'),
    'billing.allocation_tolerance',
  );
  await user.type(within(section).getByLabelText(/Currency to activate/), 'EUR');
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await waitFor(() =>
    expect(preview).toHaveBeenCalledWith(services.store.getState().activeTenant?.tenant.id, {
      fieldKey: 'billing.allocation_tolerance',
      currencySelector: 'EUR',
      checkingCurrency: 'EUR',
      expectedHeadRevisionId: id,
    }),
  );
  expect(await within(section).findByText('Ready for explicit activation')).toBeInTheDocument();
  expect(
    within(section).getByText(/Other currencies keep their current legacy tolerance/),
  ).toBeInTheDocument();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', directoryContextKey(services.store.getState()), 'head'],
      { data: { headRevisionId: crypto.randomUUID(), schedule: null }, etag: '"changed"' },
    ),
  );
  await waitFor(() =>
    expect(within(section).queryByText('Ready for explicit activation')).not.toBeInTheDocument(),
  );
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('retries an uncertain activation with the identical body, ETag and key', async () => {
  const { services, user } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewInvoiceActivation').mockResolvedValue({
    ready: true,
    blockers: [],
    fieldKey: 'billing.invoice_requires_image',
    currencySelector: null,
    checkingCurrency: 'EUR',
    checkedScheduleRevisionId: id,
    legacyValue: 'true',
    legacySourceStatus: 'absent',
    legacyCreatedAt: null,
    legacyUpdatedAt: null,
    legacyRowVersion: null,
    coverageDatePartitions: 1,
    coveragePayerContexts: 1,
    reviewFingerprint: 'review-2',
  });
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateInvoiceField')
    .mockRejectedValueOnce(new Error('lost response'))
    .mockResolvedValue({ activationId: crypto.randomUUID(), headRevisionId: id });
  const section = await screen.findByRole('region', { name: 'Invoice policy activation' });
  await user.selectOptions(
    within(section).getByLabelText('Invoice field to activate'),
    'billing.invoice_requires_image',
  );
  await user.type(within(section).getByLabelText(/Currency used for image parity/), 'EUR');
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  const review = screen.getByRole('dialog', { name: 'Review invoice policy activation' });
  expect(review).toHaveTextContent('one-way');
  await user.click(within(review).getByRole('button', { name: 'Activate invoice field' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  expect(within(section).getByText(/The result is uncertain/)).toBeInTheDocument();
  await user.click(within(section).getByRole('button', { name: 'Retry same request' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
  expect(activate.mock.calls[0]).toEqual(activate.mock.calls[1]);
  expect(activate.mock.calls[0]?.[1]).toMatchObject({
    fieldKey: 'billing.invoice_requires_image',
    currencySelector: null,
    checkingCurrency: 'EUR',
    expectedHeadRevisionId: id,
  });
});

it('renders safe blockers without an activation action', async () => {
  const { services, user } = await fixture('policy.author');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewInvoiceActivation').mockResolvedValue({
    ready: false,
    blockers: ['value_mismatch'],
    fieldKey: 'billing.invoice_requires_image',
    currencySelector: null,
    checkingCurrency: 'EUR',
    checkedScheduleRevisionId: id,
    legacyValue: 'true',
    legacySourceStatus: 'absent',
    legacyCreatedAt: null,
    legacyUpdatedAt: null,
    legacyRowVersion: null,
    coverageDatePartitions: 2,
    coveragePayerContexts: 1,
    reviewFingerprint: null,
  });
  const section = await screen.findByRole('region', { name: 'Invoice policy activation' });
  await user.selectOptions(
    within(section).getByLabelText('Invoice field to activate'),
    'billing.invoice_requires_image',
  );
  await user.type(within(section).getByLabelText(/Currency used for image parity/), 'EUR');
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Activation is blocked')).toBeInTheDocument();
  expect(within(section).getByText('value_mismatch')).toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('drops a pending step-up command when publisher authority leaves and returns', async () => {
  const { services, user } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewInvoiceActivation').mockResolvedValue({
    ready: true,
    blockers: [],
    fieldKey: 'billing.invoice_requires_image',
    currencySelector: null,
    checkingCurrency: 'EUR',
    checkedScheduleRevisionId: id,
    legacyValue: 'true',
    legacySourceStatus: 'absent',
    legacyCreatedAt: null,
    legacyUpdatedAt: null,
    legacyRowVersion: null,
    coverageDatePartitions: 1,
    coveragePayerContexts: 1,
    reviewFingerprint: 'review-3',
  });
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateInvoiceField')
    .mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        title: 'Step-up required',
        status: 403,
        code: 'STEP_UP_REQUIRED',
        traceId: '',
      }),
    );
  const section = await screen.findByRole('region', { name: 'Invoice policy activation' });
  await user.selectOptions(
    within(section).getByLabelText('Invoice field to activate'),
    'billing.invoice_requires_image',
  );
  await user.type(within(section).getByLabelText(/Currency used for image parity/), 'EUR');
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  await user.click(
    within(screen.getByRole('dialog', { name: 'Review invoice policy activation' })).getByRole(
      'button',
      { name: 'Activate invoice field' },
    ),
  );
  await screen.findByRole('dialog', { name: /confirm your password/i });
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  const original = services.store.getState().activeTenant!;
  act(() =>
    services.store.setState({
      activeTenant: { ...original, canPublishHealthFinancePolicy: false },
    }),
  );
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: /confirm your password/i }),
    ).not.toBeInTheDocument(),
  );
  act(() => services.store.setState({ activeTenant: original }));
  await screen.findByRole('region', { name: 'Invoice policy activation' });
  expect(activate).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole('button', { name: 'Retry same request' })).not.toBeInTheDocument();
  const invoiceSection = within(screen.getByRole('region', { name: 'Invoice policy activation' }));
  expect(
    await invoiceSection.findByRole('button', { name: 'Check activation readiness' }),
  ).toBeDisabled();
  expect(screen.getByLabelText('Invoice field to activate')).not.toBeDisabled();
});
