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
  const id = crypto.randomUUID();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', directoryContextKey(services.store.getState()), 'head'],
      {
        data: { headRevisionId: id, schedule: { scheduleRevisionId: id, entries: [] } },
        etag: `"${id}"`,
      },
    ),
  );
  return {
    services,
    user,
    id,
    section: await screen.findByRole('region', { name: 'Admission payer policy activation' }),
  };
}

function preview(id: string, overrides: Record<string, unknown> = {}) {
  return {
    ready: true,
    blockers: [],
    checkedScheduleRevisionId: id,
    baseActivationId: crypto.randomUUID(),
    tenantZone: 'Europe/Istanbul',
    contextVersion: 'admission-payer-context-v1' as const,
    lineageValidation: 'per_case_at_command' as const,
    errorOrderChange: 'payer_context_before_window_decision' as const,
    outcomeParityProven: false as const,
    coverageDatePartitions: 1,
    coveragePayerContexts: 2,
    reviewFingerprint: 'review-1',
    ...overrides,
  };
}

it('shows lineage and outcome limits to a reader without offering activation', async () => {
  const { services, user, id, section } = await fixture('policy.reader');
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionPayerActivation').mockResolvedValue(
    preview(id),
  );
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  expect(await within(section).findByText('Ready for explicit activation')).toBeInTheDocument();
  expect(
    within(section).getByText(/each admission checks its case and payer lineage/),
  ).toBeInTheDocument();
  expect(within(section).getByText(/outcome parity is not proven/i)).toBeInTheDocument();
  expect(within(section).queryByRole('checkbox')).not.toBeInTheDocument();
});

it('requires explicit payer-context acknowledgment and retries the frozen command', async () => {
  const { services, user, id, section } = await fixture('policy.publisher');
  vi.spyOn(services.ops.healthFinancePolicy, 'previewAdmissionPayerActivation').mockResolvedValue(
    preview(id),
  );
  const activate = vi
    .spyOn(services.ops.healthFinancePolicy, 'activateAdmissionPayer')
    .mockRejectedValueOnce(new Error('lost response'))
    .mockResolvedValue({ activationId: crypto.randomUUID(), headRevisionId: id });
  await user.click(within(section).getByRole('button', { name: 'Check activation readiness' }));
  await within(section).findByText('Ready for explicit activation');
  await user.selectOptions(within(section).getByLabelText('Reason'), 'OPERATING_REQUIREMENT');
  const reviewButton = within(section).getByRole('button', { name: 'Review activation' });
  expect(reviewButton).toBeDisabled();
  await user.click(
    within(section).getByRole('checkbox', {
      name: /payer lineage is checked before its date window/,
    }),
  );
  expect(reviewButton).toBeEnabled();
  await user.click(reviewButton);
  const dialog = screen.getByRole('dialog', { name: 'Review admission payer activation' });
  await user.click(
    within(dialog).getByRole('button', { name: 'Activate payer-specific admission windows' }),
  );
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(1));
  await user.click(within(section).getByRole('button', { name: 'Retry same request' }));
  await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
  expect(activate.mock.calls[0]).toEqual(activate.mock.calls[1]);
  expect(activate.mock.calls[0]?.[1]).toMatchObject({
    expectedHeadRevisionId: id,
    tenantZone: 'Europe/Istanbul',
    contextVersion: 'admission-payer-context-v1',
  });
});
