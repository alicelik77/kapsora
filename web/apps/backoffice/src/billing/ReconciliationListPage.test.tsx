// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { ApiError, type ReconciliationRun, type ReconciliationRunPage } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';
import { reconciliationListSearch } from './listSearch';

const { api, server } = createMockServer();
const run = (n: number): ReconciliationRun =>
  ({
    id: `00000000-0000-4000-8010-${String(n).padStart(12, '0')}`,
    periodFrom: '2026-11-01',
    runNo: n,
    status: 'BALANCED',
    scope: 'TENANT',
    differenceCount: 0,
    difference: '0.01',
    settledTotal: '99999999999999.99',
    paidTotal: '0.01',
    currencyCode: 'TRY',
    ranAt: '2026-11-02T12:00:00Z',
  }) as ReconciliationRun;
const page = (
  items: ReconciliationRun[],
  nextCursor: string | null = null,
): ReconciliationRunPage => ({
  items,
  nextCursor,
});

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.stubGlobal('matchMedia', undefined);
  api.reset();
});
afterAll(() => server.close());

async function open(
  path: string,
  configure: (services: ReturnType<typeof createServices>) => void,
) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  configure(services);
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  return { services, history, user };
}

it('validates reconciliation status, scope, and cursor', () => {
  expect(
    reconciliationListSearch({ status: 'FAILED', scope: 'PROVIDER', cursor: 'page-2' }),
  ).toEqual({
    status: 'FAILED',
    scope: 'PROVIDER',
    cursor: 'page-2',
  });
  expect(reconciliationListSearch({ status: 'UNKNOWN', scope: 'OTHER', cursor: '%bad' })).toEqual(
    {},
  );
});

it('continues beyond 100 runs and restores filter and cursor through history', async () => {
  const seen: Array<{ status?: string; scope?: string; cursor?: string; limit?: number }> = [];
  const { history, user } = await open('/billing/reconciliation', (services) => {
    vi.spyOn(services.ops.report, 'listRuns').mockImplementation(async (_tenant, query) => {
      seen.push(query ?? {});
      return query?.cursor
        ? page([run(101)])
        : page(
            Array.from({ length: 100 }, (_, i) => run(i + 1)),
            'next-run',
          );
    });
  });
  expect(await screen.findByTestId('run-next')).toBeEnabled();
  expect(within(screen.getByTestId('run-table')).getAllByTestId('run-row')).toHaveLength(100);
  await user.click(screen.getByTestId('run-next'));
  expect(await screen.findByText(/101/)).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=next-run');
  expect(seen).toContainEqual({ limit: 100, cursor: 'next-run' });
  expect(screen.getByTestId('run-row')).toHaveTextContent('99.999.999.999.999,99');
  await user.click(within(screen.getByTestId('run-row')).getByRole('link'));
  await waitFor(() => expect(history.location.pathname).toContain('/billing/reconciliation/'));
  await act(async () => history.back());
  expect(await screen.findByTestId('run-row')).toHaveTextContent('101');
  expect(history.location.search).toBe('?cursor=next-run');
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'FAILED');
  await waitFor(() => expect(history.location.search).toBe('?status=FAILED'));
  expect(seen.at(-1)).toEqual({ limit: 100, status: 'FAILED' });
  await user.selectOptions(screen.getByRole('combobox', { name: /Kapsam/ }), 'PROVIDER');
  await waitFor(() => expect(history.location.search).toContain('scope=PROVIDER'));
  expect(seen.at(-1)).toEqual({ limit: 100, status: 'FAILED', scope: 'PROVIDER' });
  await act(async () => history.back());
  expect(screen.getByRole('combobox', { name: /Kapsam/ })).toHaveValue('');
});

it('offers First page for a deep cursor and retries a transient continuation', async () => {
  let fail = true;
  const { history, user } = await open('/billing/reconciliation?cursor=deep', (services) => {
    vi.spyOn(services.ops.report, 'listRuns').mockImplementation(async (_tenant, query) => {
      if (query?.cursor === 'later' && fail) throw new Error('temporary read failure');
      return query?.cursor === 'deep' ? page([run(1)], 'later') : page([run(2)]);
    });
  });
  expect(await screen.findByTestId('run-next')).toBeEnabled();
  expect(screen.getByTestId('run-previous')).toHaveTextContent('İlk sayfa');
  await user.click(screen.getByTestId('run-next'));
  await waitFor(() => expect(screen.getByTestId('run-retained-notice')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.getByTestId('run-row')).toHaveTextContent('1');
  fail = false;
  await user.click(screen.getByTestId('run-retry'));
  await waitFor(() => expect(screen.getByTestId('run-row')).toHaveTextContent('2'));
  await user.click(screen.getByTestId('run-previous'));
  await waitFor(() => expect(history.location.search).toBe('?cursor=deep'));
});

it('hides cached rows and navigation after a forbidden refetch or permission loss', async () => {
  let denied: 401 | 403 | null = null;
  const { services } = await open('/billing/reconciliation', (client) => {
    vi.spyOn(client.ops.report, 'listRuns').mockImplementation(async () => {
      if (denied)
        throw new ApiError({
          type: 'about:blank',
          title: 'Forbidden',
          status: denied,
          code: 'PERMISSION_DENIED',
          traceId: 'test-trace',
        });
      return page([run(1)], 'next-run');
    });
  });
  expect(await screen.findByTestId('run-row')).toBeInTheDocument();
  denied = 403;
  await act(async () => services.queryClient.invalidateQueries({ queryKey: ['billing'] }));
  await waitFor(() => expect(screen.getByTestId('run-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByTestId('run-row')).toBeNull();
  expect(screen.queryByTestId('run-next')).toBeNull();
  denied = 401;
  await act(async () => services.queryClient.invalidateQueries({ queryKey: ['billing'] }));
  expect(screen.queryByTestId('run-row')).toBeNull();
  expect(screen.queryByTestId('run-next')).toBeNull();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter((p) => p !== 'report.read'),
      },
    }),
  );
  expect(screen.queryByTestId('run-retry')).toBeNull();
});

it('drops rows on a same-actor scope change while the new read is pending', async () => {
  let resolveNarrow!: (result: ReconciliationRunPage) => void;
  let reads = 0;
  const { services } = await open('/billing/reconciliation', (client) => {
    vi.spyOn(client.ops.report, 'listRuns').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? page([run(1)])
        : new Promise<ReconciliationRunPage>((resolve) => {
            resolveNarrow = resolve;
          });
    });
  });
  expect(await screen.findByTestId('run-row')).toBeInTheDocument();
  const active = services.store.getState().activeTenant!;
  expect(active.scopes?.length ?? 0).toBeGreaterThan(0);
  await act(async () => services.store.setState({ activeTenant: { ...active, scopes: [] } }));
  await waitFor(() => expect(reads).toBe(2));
  expect(screen.queryByTestId('run-row')).toBeNull();
  await act(async () => resolveNarrow(page([])));
});

it('drops rows when the actor changes while the replacement read is pending', async () => {
  let resolveNext!: (result: ReconciliationRunPage) => void;
  let reads = 0;
  const { services } = await open('/billing/reconciliation', (client) => {
    vi.spyOn(client.ops.report, 'listRuns').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? page([run(1)])
        : new Promise<ReconciliationRunPage>((resolve) => {
            resolveNext = resolve;
          });
    });
  });
  expect(await screen.findByTestId('run-row')).toBeInTheDocument();
  const session = services.store.getState().session!;
  await act(async () =>
    services.store.setState({ session: { ...session, actorId: 'another-actor' } }),
  );
  await waitFor(() => expect(reads).toBe(2));
  expect(screen.queryByTestId('run-row')).toBeNull();
  await act(async () => resolveNext(page([])));
});

it('drops rows when the active tenant changes while the replacement read is pending', async () => {
  let resolveNext!: (result: ReconciliationRunPage) => void;
  let reads = 0;
  const { services } = await open('/billing/reconciliation', (client) => {
    vi.spyOn(client.ops.report, 'listRuns').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? page([run(1)])
        : new Promise<ReconciliationRunPage>((resolve) => {
            resolveNext = resolve;
          });
    });
  });
  expect(await screen.findByTestId('run-row')).toBeInTheDocument();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        tenant: { ...active.tenant, id: '00000000-0000-4000-8000-000000000999' },
      },
    }),
  );
  await waitFor(() => expect(reads).toBe(2));
  expect(screen.queryByTestId('run-row')).toBeNull();
  await act(async () => resolveNext(page([])));
});

it('exposes narrow cards and labeled page controls', async () => {
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  );
  const { user } = await open('/billing/reconciliation', (services) => {
    vi.spyOn(services.ops.report, 'listRuns').mockResolvedValue(page([run(1)], 'next-run'));
  });
  expect(await screen.findByTestId('run-row')).toBeInTheDocument();
  expect(screen.getByTestId('run-table').tagName).toBe('UL');
  expect(screen.getByRole('link', { name: /1/ })).toBeInTheDocument();
  const pages = screen.getByRole('navigation', { name: 'Mutabakat sayfaları' });
  expect(within(pages).getByRole('button', { name: 'Sonraki' })).toBeEnabled();
  await user.selectOptions(screen.getByRole('combobox', { name: /Kapsam/ }), 'TENANT');
  expect(screen.getByRole('combobox', { name: /Kapsam/ })).toHaveValue('TENANT');
});
