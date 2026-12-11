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
  const section = await screen.findByRole('region', {
    name: 'Activate batch invoice count limits',
  });
  return { services, user, section };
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
function preview(id: string, overrides: Record<string, unknown> = {}) {
  const source = {
    status: 'absent' as const,
    normalizedValue: null,
    rowVersion: null,
    createdAt: null,
    updatedAt: null,
  };
  return {
    checkedScheduleRevisionId: id,
    active: false,
    ready: true,
    blockers: [],
    countPredicateParityProven: true,
    minimumSource: source,
    maximumSource: source,
    legacyMinimum: 1,
    legacyMaximum: 500,
    coverageDatePartitions: 3,
    coveragePayerContexts: 2,
    validatorVersion: 'batch-count-parity-v1' as const,
    reviewFingerprint: 'a'.repeat(64),
    ...overrides,
  };
}

it('lets a reader inspect parity and scope without an activation action', async () => {
  const { services, user, section } = await fixture('policy.reader');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewBatchCountActivation').mockResolvedValue(
    preview(id),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Ready for explicit activation')).toBeInTheDocument();
  expect(within(section).getByText(/3 date partitions and 2 payer contexts/)).toBeInTheDocument();
  expect(
    within(section).getByText(/does not activate the decision amount threshold/),
  ).toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('blocks review when count predicate parity is unproved', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewBatchCountActivation').mockResolvedValue(
    preview(id, {
      ready: false,
      countPredicateParityProven: false,
      blockers: ['value_mismatch'],
      reviewFingerprint: null,
    }),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Activation is blocked')).toBeInTheDocument();
  expect(within(section).getByText(/At least one invoice count limit differs/)).toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('invalidates a reviewed preview when the published head changes', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewBatchCountActivation').mockResolvedValue(
    preview(id),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  expect(
    screen.getByRole('dialog', { name: 'Review batch invoice count activation' }),
  ).toHaveTextContent('at least 1, at most 500');
  published(services);
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: 'Review batch invoice count activation' }),
    ).not.toBeInTheDocument(),
  );
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('retries an uncertain command with the identical body, ETag and key', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewBatchCountActivation').mockResolvedValue(
    preview(id),
  );
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateBatchCounts')
    .mockRejectedValueOnce(new Error('lost response'))
    .mockResolvedValue({ activationId: crypto.randomUUID(), headRevisionId: id });
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  await user.click(
    within(screen.getByRole('dialog', { name: 'Review batch invoice count activation' })).getByRole(
      'button',
      { name: 'Activate both invoice count limits' },
    ),
  );
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  await user.click(within(section).getByRole('button', { name: 'Retry same request' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
  expect(activate.mock.calls[0]).toEqual(activate.mock.calls[1]);
  expect(activate.mock.calls[0]?.[1]).toMatchObject({
    expectedHeadRevisionId: id,
    reviewFingerprint: 'a'.repeat(64),
  });
});
