import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { HttpResponse, http } from 'msw';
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
  server.resetHandlers();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function author() {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'policy.author');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('health-finance-policy-page');
  return { services, user };
}

async function pendingSubmit(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Boş ilk öneriyi başlat' }));
  await user.selectOptions(screen.getAllByLabelText('Gerekçe').at(-1)!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Önerinin tamamını gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
}

it('discards a pending step-up command across tenant and permission context changes', async () => {
  const { services, user } = await author();
  const submit = vi.spyOn(services.ops.healthFinancePolicy, 'submitSchedule');
  await pendingSubmit(user);
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(1)); // rejected for missing step-up
  const original = services.store.getState().activeTenant!;
  const away = {
    ...original,
    tenant: api.tenantByCode('DEMO_B')!,
    permissions: [],
    canReadHealthFinancePolicy: false,
    canDraftHealthFinancePolicy: false,
    canPublishHealthFinancePolicy: false,
  };
  act(() => services.store.setState({ activeTenant: away }));
  await waitFor(() =>
    expect(screen.queryByTestId('health-finance-policy-page')).not.toBeInTheDocument(),
  );
  act(() => services.store.setState({ activeTenant: original }));
  await screen.findByTestId('health-finance-policy-page');
  expect(screen.queryByRole('dialog', { name: 'Parolanızı doğrulayın' })).not.toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Aynı isteği yeniden dene' }),
  ).not.toBeInTheDocument();
  expect(submit).toHaveBeenCalledTimes(1);

  await pendingSubmit(user);
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(2));
  act(() =>
    services.store.setState({ activeTenant: { ...original, canDraftHealthFinancePolicy: false } }),
  );
  await waitFor(() =>
    expect(screen.queryByRole('dialog', { name: 'Parolanızı doğrulayın' })).not.toBeInTheDocument(),
  );
  act(() => services.store.setState({ activeTenant: original }));
  expect(submit).toHaveBeenCalledTimes(2);
});

it('copies all 51 head intervals and submits them against the pinned original ETag', async () => {
  const scheduleId = crypto.randomUUID();
  const authorId = crypto.randomUUID();
  const entries = Array.from({ length: 51 }, (_, index) => {
    const from = new Date(Date.UTC(2026, 0, index + 1)).toISOString().slice(0, 10);
    const to = new Date(Date.UTC(2026, 0, index + 2)).toISOString().slice(0, 10);
    return {
      contentVersionId: crypto.randomUUID(),
      key: 'health.inpatient.backdate_days',
      kind: 'integer',
      scope: 'tenant',
      payerId: null,
      currency: null,
      value: '8',
      authorId,
      effectiveFrom: from,
      effectiveTo: to,
    };
  });
  server.use(
    http.get('*/api/v1/admin/health-finance-policy/head', () =>
      HttpResponse.json(
        {
          headRevisionId: scheduleId,
          schedule: {
            scheduleRevisionId: scheduleId,
            expectedHeadId: null,
            headRevisionId: scheduleId,
            authorId,
            published: true,
            entries,
          },
        },
        { headers: { ETag: `"${scheduleId}"`, 'Cache-Control': 'no-store' } },
      ),
    ),
  );
  const { services, user } = await author();
  const copy = await screen.findByRole('button', {
    name: 'Yayımlanmış kural sürümünün tamamını kopyala',
  });
  await user.click(copy);
  expect(screen.getAllByLabelText(/^Geçerlilik başlangıcı /)).toHaveLength(51);

  const originalContext = directoryContextKey(services.store.getState());
  act(() =>
    services.queryClient.setQueryData(['admin-health-finance-policy', originalContext, 'head'], {
      data: { headRevisionId: crypto.randomUUID(), schedule: null },
      etag: '"background-change"',
    }),
  );
  const submit = vi.spyOn(services.ops.healthFinancePolicy, 'submitSchedule').mockResolvedValue({
    contentVersionId: null,
    scheduleRevisionId: crypto.randomUUID(),
    headRevisionId: null,
  });
  await user.selectOptions(screen.getAllByLabelText('Gerekçe').at(-1)!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Önerinin tamamını gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(review).toHaveTextContent('51 aralığın tamamını');
  expect(review).toHaveTextContent(entries[50]!.contentVersionId);
  expect(review).toHaveTextContent('2026-02-20');
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(1));
  expect(submit.mock.calls[0]?.[2]).toBe(`"${scheduleId}"`);
  expect(submit.mock.calls[0]?.[1].entries).toHaveLength(51);
  expect(submit.mock.calls[0]?.[1].entries[50]?.contentVersionId).toBe(
    entries[50]!.contentVersionId,
  );
});
