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
  return {
    services,
    user,
    section: await screen.findByRole('region', { name: 'Admission window policy activation' }),
  };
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
function preview(id: string, overrides: Record<string, unknown> = {}) {
  const source = {
    status: 'absent' as const,
    normalizedValue: null,
    rowVersion: null,
    createdAt: null,
    updatedAt: null,
  };
  return {
    ready: true,
    blockers: [],
    checkedScheduleRevisionId: id,
    legacyDateBasis: 'utc_calendar_day' as const,
    dateBasis: 'tenant_calendar_day' as const,
    tenantZone: 'Europe/Istanbul',
    outcomeParityProven: false as const,
    numericParityProven: true,
    backdateSource: source,
    futureSource: source,
    legacyBackdateDays: 3,
    legacyFutureDays: 30,
    coverageDatePartitions: 1,
    reviewFingerprint: 'review-1',
    ...overrides,
  };
}

it('lets a reader inspect readiness but offers no admission mutation', async () => {
  const { services, user, section } = await fixture('policy.reader');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionActivation').mockResolvedValue(
    preview(id),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Ready for explicit activation')).toBeInTheDocument();
  expect(within(section).getByText(/Admission outcome parity/)).toHaveTextContent('Not proven');
  expect(within(section).queryByRole('checkbox')).not.toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Activate both admission windows' }),
  ).not.toBeInTheDocument();
});

it('requires explicit date-transition acknowledgment and invalidates it with the head', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionActivation').mockResolvedValue(
    preview(id),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  expect(within(section).getByRole('button', { name: 'Review activation' })).toBeDisabled();
  const ack = within(section).getByRole('checkbox', {
    name: /I accept the change from UTC calendar days/,
  });
  expect(ack).not.toBeChecked();
  await user.click(ack);
  expect(within(section).getByRole('button', { name: 'Review activation' })).toBeEnabled();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', directoryContextKey(services.store.getState()), 'head'],
      { data: { headRevisionId: crypto.randomUUID(), schedule: null }, etag: '"changed"' },
    ),
  );
  await waitFor(() => expect(within(section).queryByRole('checkbox')).not.toBeInTheDocument());
  expect(
    within(section).queryByRole('button', { name: 'Review activation' }),
  ).not.toBeInTheDocument();
});

it('shows blocked numeric parity without an acknowledgment or activation action', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionActivation').mockResolvedValue(
    preview(id, {
      ready: false,
      numericParityProven: false,
      blockers: ['value_mismatch'],
      reviewFingerprint: null,
    }),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Activation is blocked')).toBeInTheDocument();
  expect(within(section).getByText(/At least one admission window differs/)).toBeInTheDocument();
  expect(within(section).queryByRole('checkbox')).not.toBeInTheDocument();
});

it('retries an uncertain activation with the identical body, ETag and key', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionActivation').mockResolvedValue(
    preview(id),
  );
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateAdmission')
    .mockRejectedValueOnce(new Error('lost response'))
    .mockResolvedValue({ activationId: crypto.randomUUID(), headRevisionId: id });
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('checkbox'));
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  const dialog = screen.getByRole('dialog', { name: 'Review admission window activation' });
  expect(dialog).toHaveTextContent('Europe/Istanbul');
  await user.click(within(dialog).getByRole('button', { name: 'Activate both admission windows' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  await user.click(within(section).getByRole('button', { name: 'Retry same request' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
  expect(activate.mock.calls[0]).toEqual(activate.mock.calls[1]);
  expect(activate.mock.calls[0]?.[1]).toMatchObject({
    expectedHeadRevisionId: id,
    tenantZone: 'Europe/Istanbul',
    dateBasis: 'tenant_calendar_day',
    dateTransitionAck: 'utc_to_tenant_calendar_day_v1',
  });
});

it('drops a pending step-up command when publisher authority changes', async () => {
  const { services, user, section } = await fixture('policy.publisher');
  const id = published(services);
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionActivation').mockResolvedValue(
    preview(id),
  );
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateAdmission')
    .mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        title: 'Step-up required',
        status: 403,
        code: 'STEP_UP_REQUIRED',
        traceId: '',
      }),
    );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  await user.click(within(section).getByRole('checkbox'));
  await user.click(within(section).getByRole('button', { name: 'Review activation' }));
  await user.click(
    within(screen.getByRole('dialog', { name: 'Review admission window activation' })).getByRole(
      'button',
      { name: 'Activate both admission windows' },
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
  expect(activate).toHaveBeenCalledTimes(1);
  expect(
    within(section).queryByRole('button', { name: 'Retry same request' }),
  ).not.toBeInTheDocument();
});
