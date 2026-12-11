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
  const section = await screen.findByRole('region', { name: 'Finance field activation' });
  return { services, user, section: within(section) };
}
function published(services: Awaited<ReturnType<typeof fixture>>['services']) {
  const id = crypto.randomUUID();
  const context = directoryContextKey(services.store.getState());
  act(() =>
    services.queryClient.setQueryData(['admin-health-finance-policy', context, 'head'], {
      data: { headRevisionId: id, schedule: { scheduleRevisionId: id, entries: [] } },
      etag: `"${id}"`,
    }),
  );
  return id;
}

it('shows status to a reader without an activation command', async () => {
  const { section } = await fixture('policy.reader');
  expect(section.getByText(/finance fields still use current settings/i)).toBeInTheDocument();
  expect(
    section.queryByRole('button', { name: 'Activate selected finance field' }),
  ).not.toBeInTheDocument();
});

it.each([
  ['billing.batch_decision_threshold', true],
  ['billing.settlement_checker_threshold', true],
  ['billing.reimbursement_duplicate_window_days', false],
] as const)('previews %s with the correct currency selector', async (field, money) => {
  const { services, user, section } = await fixture('policy.author');
  const head = published(services);
  const preview = vi
    .spyOn(services.ops.healthFinancePolicy, 'previewFinanceActivation')
    .mockResolvedValue({
      fieldKey: field,
      currencySelector: money ? 'EUR' : null,
      checkedScheduleRevisionId: head,
      active: false,
      ready: true,
      blockers: [],
      legacyValue: money ? '100000' : '180',
      legacySource: {
        status: 'absent',
        normalizedValue: money ? '100000' : '180',
        rowVersion: null,
        createdAt: null,
        updatedAt: null,
      },
      coverageDatePartitions: 1,
      coveragePayerContexts: field === 'billing.batch_decision_threshold' ? 2 : 1,
      validatorVersion: 'finance-field-parity-v1',
      reviewFingerprint: 'a'.repeat(64),
    });
  await user.selectOptions(section.getByLabelText('Finance field to activate'), field);
  if (money) await user.type(section.getByLabelText(/Currency to activate/), 'EUR');
  else expect(section.queryByLabelText(/Currency to activate/)).not.toBeInTheDocument();
  await user.click(section.getByRole('button', { name: 'Check activation readiness' }));
  await waitFor(() =>
    expect(preview).toHaveBeenCalledWith(services.store.getState().activeTenant?.tenant.id, {
      fieldKey: field,
      currencySelector: money ? 'EUR' : null,
      expectedHeadRevisionId: head,
    }),
  );
  expect(await section.findByText('Ready for explicit activation')).toBeInTheDocument();
  if (!money) expect(section.getByText(/180 days/)).toBeInTheDocument();
});

it('requires currency and invalidates readiness when the head changes', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const head = published(services);
  await user.selectOptions(
    section.getByLabelText('Finance field to activate'),
    'billing.batch_decision_threshold',
  );
  expect(section.getByRole('button', { name: 'Check activation readiness' })).toBeDisabled();
  await user.type(section.getByLabelText(/Currency to activate/), 'EUR');
  vi.spyOn(services.ops.healthFinancePolicy, 'previewFinanceActivation').mockResolvedValue({
    fieldKey: 'billing.batch_decision_threshold',
    currencySelector: 'EUR',
    checkedScheduleRevisionId: head,
    active: false,
    ready: true,
    blockers: [],
    legacyValue: '100000',
    legacySource: {
      status: 'absent',
      normalizedValue: '100000',
      rowVersion: null,
      createdAt: null,
      updatedAt: null,
    },
    coverageDatePartitions: 1,
    coveragePayerContexts: 1,
    validatorVersion: 'finance-field-parity-v1',
    reviewFingerprint: 'b'.repeat(64),
  });
  await user.click(section.getByRole('button', { name: 'Check activation readiness' }));
  await section.findByText('Ready for explicit activation');
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', directoryContextKey(services.store.getState()), 'head'],
      {
        data: { headRevisionId: crypto.randomUUID(), schedule: null },
        etag: '"changed"',
      },
    ),
  );
  await waitFor(() =>
    expect(section.queryByText('Ready for explicit activation')).not.toBeInTheDocument(),
  );
  expect(section.queryByRole('button', { name: 'Review activation' })).not.toBeInTheDocument();
});

it('retries an uncertain command with the original body, key and ETag', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const head = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewFinanceActivation').mockResolvedValue({
    fieldKey: 'billing.reimbursement_duplicate_window_days',
    currencySelector: null,
    checkedScheduleRevisionId: head,
    active: false,
    ready: true,
    blockers: [],
    legacyValue: '180',
    legacySource: {
      status: 'absent',
      normalizedValue: '180',
      rowVersion: null,
      createdAt: null,
      updatedAt: null,
    },
    coverageDatePartitions: 1,
    coveragePayerContexts: 1,
    validatorVersion: 'finance-field-parity-v1',
    reviewFingerprint: 'c'.repeat(64),
  });
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateFinanceField')
    .mockRejectedValueOnce(new Error('lost response'))
    .mockResolvedValue({ activationId: crypto.randomUUID(), headRevisionId: head });
  await user.selectOptions(
    section.getByLabelText('Finance field to activate'),
    'billing.reimbursement_duplicate_window_days',
  );
  await user.click(section.getByRole('button', { name: 'Check activation readiness' }));
  await section.findByText('Ready for explicit activation');
  await user.selectOptions(section.getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(section.getByRole('button', { name: 'Review activation' }));
  const review = screen.getByRole('dialog', { name: 'Review finance field activation' });
  expect(review).toHaveTextContent('Days; no currency');
  expect(review).toHaveTextContent('one-way');
  await user.click(within(review).getByRole('button', { name: 'Activate selected finance field' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  await user.click(section.getByRole('button', { name: 'Retry same request' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
  expect(activate.mock.calls[0]).toEqual(activate.mock.calls[1]);
  expect(activate.mock.calls[0]?.[1]).toMatchObject({
    fieldKey: 'billing.reimbursement_duplicate_window_days',
    currencySelector: null,
    expectedHeadRevisionId: head,
  });
});
