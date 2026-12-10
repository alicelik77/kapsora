// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { ApiError, type Batch, type BatchPage } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer();
const batch = (number: number, status: Batch['status'] = 'SUBMITTED'): Batch =>
  ({
    id: `00000000-0000-4000-8000-${String(number).padStart(12, '0')}`,
    reference: `BAT-PAGE-${String(number).padStart(3, '0')}`,
    status,
    providerName: 'Demo Provider',
    periodFrom: '2026-11-01',
    periodTo: '2026-11-30',
    currencyCode: 'TRY',
    invoiceCount: 1,
    submittedTotal: '100.00',
  }) as Batch;
const page = (items: Batch[], nextCursor: string | null = null): BatchPage => ({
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
  api.reset();
});
afterAll(() => server.close());

async function open(
  path: string,
  configure: (services: ReturnType<typeof createServices>) => void,
  permissions?: string[],
) {
  if (permissions) {
    api.world.accounts.find(
      (account) => account.username === 'financial.reviewer',
    )!.memberships[0]!.permissions = permissions;
  }
  const services = createServices({ baseUrl: 'http://mock.test' });
  configure(services);
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  await screen.findByRole('combobox', { name: /Durum/ });
  return { services, history, user };
}

it('continues past a DRAFT-only first hundred, returns from detail, and preserves submitted totals', async () => {
  const first = Array.from({ length: 100 }, (_, i) => batch(i + 1, 'DRAFT'));
  const submitted = batch(101);
  const reads: Array<{ cursor?: string; limit?: number }> = [];
  const { history, user } = await open('/billing/batches', (services) => {
    vi.spyOn(services.ops.billing, 'listBatches').mockImplementation(async (_tenant, query) => {
      reads.push(query ?? {});
      return query?.cursor ? page([submitted]) : page(first, 'cursor-one');
    });
  });
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
  expect(screen.queryByTestId('batch-table')).toBeNull();
  await user.click(await screen.findByTestId('batch-next'));
  expect(await screen.findByText('BAT-PAGE-101')).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=cursor-one');
  expect(reads).toContainEqual({ limit: 100, cursor: 'cursor-one' });
  expect(screen.getByTestId('batch-row')).toHaveTextContent('100,00');
  await user.click(screen.getByRole('link', { name: 'BAT-PAGE-101' }));
  await waitFor(() => expect(history.location.pathname).toContain('/billing/batches/'));
  await act(async () => history.back());
  expect(await screen.findByText('BAT-PAGE-101')).toBeInTheDocument();
  await user.click(screen.getByTestId('batch-previous'));
  await waitFor(() => expect(history.location.search).toBe(''));
});

it('treats a direct cursor as unknown history and resets the cursor when status changes', async () => {
  const reads: Array<{ cursor?: string; status?: string }> = [];
  const { history, user } = await open('/billing/batches?cursor=cursor-one', (services) => {
    vi.spyOn(services.ops.billing, 'listBatches').mockImplementation(async (_tenant, query) => {
      reads.push(query ?? {});
      return page([batch(101)]);
    });
  });
  expect(await screen.findByText('BAT-PAGE-101')).toBeInTheDocument();
  await user.click(screen.getByTestId('batch-previous'));
  await waitFor(() => expect(history.location.search).toBe(''));
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'UNDER_REVIEW');
  await waitFor(() => expect(history.location.search).toBe('?status=UNDER_REVIEW'));
  expect(reads.at(-1)).toMatchObject({ status: 'UNDER_REVIEW' });
  expect(reads.at(-1)?.cursor).toBeUndefined();
});

it('labels an empty filtered terminal page without claiming the whole review list is empty', async () => {
  await open('/billing/batches?status=CLOSED&cursor=last-page', (services) => {
    vi.spyOn(services.ops.billing, 'listBatches').mockResolvedValue(page([]));
  });
  expect(await screen.findByText('Bu sayfada icmal bulunamadı.')).toBeInTheDocument();
  expect(screen.queryByText('Bu durumda icmal bulunamadı.')).toBeNull();
  expect(screen.getByTestId('batch-previous')).toBeEnabled();
});

it('allows an invoice.read viewer to open batches without review permission or commands', async () => {
  const read = vi.fn(async () => page([batch(1)]));
  const { services, history, user } = await open(
    '/billing/batches',
    (client) => vi.spyOn(client.ops.billing, 'listBatches').mockImplementation(read),
    ['invoice.read'],
  );
  const command = vi.spyOn(services.ops.billing, 'decideBatch');
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  expect(screen.getByTestId('batch-list-guidance')).toHaveTextContent('görmek için');
  await user.click(screen.getByRole('link', { name: 'BAT-PAGE-001' }));
  await waitFor(() => expect(history.location.pathname).toContain('/billing/batches/'));
  expect(read).toHaveBeenCalled();
  expect(command).not.toHaveBeenCalled();
});

it('retains only same-scope rows for a transient page failure and retries', async () => {
  let attempts = 0;
  const { user } = await open('/billing/batches', (services) => {
    vi.spyOn(services.ops.billing, 'listBatches').mockImplementation(async (_tenant, query) => {
      if (!query?.cursor) return page([batch(1)], 'cursor-one');
      attempts++;
      if (attempts < 3) throw new Error('temporary failure');
      return page([batch(101)]);
    });
  });
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  await user.click(screen.getByTestId('batch-next'));
  await waitFor(() => expect(screen.getByTestId('batch-retained-notice')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.getByText('BAT-PAGE-001')).toBeInTheDocument();
  await user.click(screen.getByTestId('batch-retry'));
  expect(await screen.findByText('BAT-PAGE-101')).toBeInTheDocument();
});

it('retains a failed refresh only within the same actor and status scope', async () => {
  let fail = false;
  const { services, user } = await open('/billing/batches', (client) => {
    vi.spyOn(client.ops.billing, 'listBatches').mockImplementation(async () => {
      if (fail) throw new Error('temporary failure');
      return page([batch(1)]);
    });
  });
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  fail = true;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['billing'] });
  });
  await waitFor(() => expect(screen.getByTestId('batch-retained-notice')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.getByText('BAT-PAGE-001')).toBeInTheDocument();
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'CLOSED');
  await waitFor(() => expect(screen.getByTestId('batch-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
  expect(screen.queryByTestId('batch-retained-notice')).toBeNull();
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), '');
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  await act(async () =>
    services.store.setState((state) => ({
      session: { ...state.session!, actorId: 'another-actor' },
    })),
  );
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
});

it('hides a loaded page after invoice.read loss and never retains rows on a 403', async () => {
  let denied = false;
  const { services } = await open('/billing/batches', (client) => {
    vi.spyOn(client.ops.billing, 'listBatches').mockImplementation(async () => {
      if (denied)
        throw new ApiError({
          type: 'about:blank',
          title: 'Access refused',
          status: 403,
          code: 'PERMISSION_DENIED',
          traceId: 'test-trace',
        });
      return page([batch(1)]);
    });
  });
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  denied = true;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['billing'] });
  });
  await waitFor(() => expect(screen.getByTestId('batch-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter((grant) => grant !== 'invoice.read'),
      },
    }),
  );
  expect(screen.queryByTestId('batch-retained-notice')).toBeNull();
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
});

it('hides cached rows immediately when invoice.read is lost', async () => {
  let reads = 0;
  const { services } = await open('/billing/batches', (client) => {
    vi.spyOn(client.ops.billing, 'listBatches').mockImplementation(async () => {
      reads++;
      return page([batch(1)], 'cursor-one');
    });
  });
  expect(await screen.findByText('BAT-PAGE-001')).toBeInTheDocument();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter((grant) => grant !== 'invoice.read'),
      },
    }),
  );
  expect(screen.queryByText('BAT-PAGE-001')).toBeNull();
  expect(screen.queryByTestId('batch-next')).toBeNull();
  const before = reads;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['billing'] });
  });
  expect(reads).toBe(before);
});
