// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import {
  ApiError,
  type Reimbursement,
  type ReimbursementPage,
  type Settlement,
  type SettlementPage,
} from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';
import { reimbursementListSearch, settlementListSearch } from './listSearch';

const { api, server } = createMockServer();
const settlement = (n: number): Settlement =>
  ({
    id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`,
    reference: `SET-PAGE-${String(n).padStart(3, '0')}`,
    status: 'APPROVED',
    providerName: 'Synthetic provider',
    batchReference: 'BAT-1',
    dueDate: '2026-11-30',
    payableAmount: '99999999999999.99',
    paidAmount: '0.01',
    currencyCode: 'TRY',
  }) as unknown as Settlement;
const reimbursement = (n: number, status: Reimbursement['status']): Reimbursement =>
  ({
    id: `00000000-0000-4000-8001-${String(n).padStart(12, '0')}`,
    reference: `RMB-PAGE-${n}`,
    personId: '11111111-1111-4111-8111-111111111112',
    serviceDate: '2026-11-01',
    status,
    requestedAmount: '90071992547409.91',
    approvedAmount: '1.02',
    currencyCode: 'TRY',
  }) as unknown as Reimbursement;
const settlementPage = (items: Settlement[], nextCursor: string | null = null): SettlementPage => ({
  items,
  nextCursor,
});
const reimbursementPage = (
  items: Reimbursement[],
  nextCursor: string | null = null,
): ReimbursementPage => ({ items, nextCursor });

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

it('validates both list URLs without accepting draft reimbursements or arbitrary cursors', () => {
  expect(settlementListSearch({ status: 'PAID', cursor: 'page-2' })).toEqual({
    status: 'PAID',
    cursor: 'page-2',
  });
  expect(settlementListSearch({ status: 'UNKNOWN', cursor: '%bad' })).toEqual({});
  expect(reimbursementListSearch({ status: 'DRAFT', cursor: 'ok' })).toEqual({ cursor: 'ok' });
  expect(reimbursementListSearch({ status: 'PAID', cursor: 'x'.repeat(8193) })).toEqual({
    status: 'PAID',
  });
});

it('continues beyond 100 settlements, preserves exact amounts and browser status history', async () => {
  const first = Array.from({ length: 100 }, (_, i) => settlement(i + 1));
  const seen: Array<{ status?: string; cursor?: string; limit?: number }> = [];
  const { history, user } = await open('/billing/settlements', (services) => {
    vi.spyOn(services.ops.billing, 'listSettlements').mockImplementation(async (_tenant, query) => {
      seen.push(query ?? {});
      return query?.cursor
        ? settlementPage([settlement(101)])
        : settlementPage(first, 'settlement-next');
    });
  });
  expect(await screen.findByText('SET-PAGE-001')).toBeInTheDocument();
  expect(
    within(screen.getByTestId('settlement-table')).getAllByTestId('settlement-row'),
  ).toHaveLength(100);
  await user.click(screen.getByTestId('settlement-next'));
  expect(await screen.findByText('SET-PAGE-101')).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=settlement-next');
  expect(seen).toContainEqual({ limit: 100, cursor: 'settlement-next' });
  const row = screen.getByText('SET-PAGE-101').closest('tr')!;
  expect(row).toHaveTextContent('99.999.999.999.999,99');
  expect(row).toHaveTextContent('0,01');
  await user.click(screen.getByRole('link', { name: 'SET-PAGE-101' }));
  await waitFor(() => expect(history.location.pathname).toContain('/billing/settlements/'));
  await act(async () => history.back());
  expect(await screen.findByText('SET-PAGE-101')).toBeInTheDocument();
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'PAID');
  await waitFor(() => expect(history.location.search).toBe('?status=PAID'));
  expect(seen.at(-1)?.status).toBe('PAID');
  expect(seen.at(-1)?.cursor).toBeUndefined();
  await act(async () => history.back());
  await waitFor(() => expect(history.location.search).toBe('?cursor=settlement-next'));
  expect(screen.getByRole('combobox', { name: /Durum/ })).toHaveValue('');
});

it('keeps reimbursement continuation when an entire page contains only excluded drafts', async () => {
  const seen: Array<{ cursor?: string; status?: string }> = [];
  const { history, user } = await open('/billing/reimbursements', (services) => {
    vi.spyOn(services.ops.billing, 'listReimbursements').mockImplementation(
      async (_tenant, query) => {
        seen.push(query ?? {});
        return query?.cursor
          ? reimbursementPage([reimbursement(2, 'SUBMITTED')])
          : reimbursementPage([reimbursement(1, 'DRAFT')], 'reimbursement-next');
      },
    );
  });
  expect(await screen.findByTestId('reimbursement-next')).toBeEnabled();
  expect(screen.queryByText('RMB-PAGE-1')).toBeNull();
  expect(screen.getByText('Bu sayfada gönderilmiş geri ödeme bulunamadı.')).toBeInTheDocument();
  await user.click(screen.getByTestId('reimbursement-next'));
  expect(await screen.findByText('RMB-PAGE-2')).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=reimbursement-next');
  expect(seen.at(-1)?.cursor).toBe('reimbursement-next');
  const row = screen.getByText('RMB-PAGE-2').closest('tr')!;
  expect(row).toHaveTextContent('90.071.992.547.409,91');
  expect(row).toHaveTextContent('1,02');
  await user.click(screen.getByTestId('reimbursement-previous'));
  expect(
    await screen.findByText('Bu sayfada gönderilmiş geri ödeme bulunamadı.'),
  ).toBeInTheDocument();
});

it('retains a failed settlement page only for transient errors and recovers on retry', async () => {
  let nextFails = true;
  const { user } = await open('/billing/settlements', (services) => {
    vi.spyOn(services.ops.billing, 'listSettlements').mockImplementation(async (_tenant, query) => {
      if (!query?.cursor) return settlementPage([settlement(1)], 'settlement-next');
      if (nextFails) throw new Error('temporary read failure');
      return settlementPage([settlement(2)]);
    });
  });
  expect(await screen.findByText('SET-PAGE-001')).toBeInTheDocument();
  await user.click(screen.getByTestId('settlement-next'));
  await waitFor(
    () => expect(screen.getByTestId('settlement-retained-notice')).toBeInTheDocument(),
    { timeout: 4_000 },
  );
  expect(screen.getByText('SET-PAGE-001')).toBeInTheDocument();
  nextFails = false;
  await user.click(screen.getByTestId('settlement-retry'));
  expect(await screen.findByText('SET-PAGE-002')).toBeInTheDocument();
});

it('retries a reimbursement continuation and clears its cursor on status change', async () => {
  let failNext = true;
  const seen: Array<{ cursor?: string; status?: string }> = [];
  const { history, user } = await open('/billing/reimbursements', (services) => {
    vi.spyOn(services.ops.billing, 'listReimbursements').mockImplementation(
      async (_tenant, query) => {
        seen.push(query ?? {});
        if (query?.cursor && failNext) throw new Error('temporary read failure');
        return query?.cursor
          ? reimbursementPage([reimbursement(3, 'APPROVED')])
          : reimbursementPage([reimbursement(2, 'SUBMITTED')], 'reimbursement-next');
      },
    );
  });
  expect(await screen.findByText('RMB-PAGE-2')).toBeInTheDocument();
  await user.click(screen.getByTestId('reimbursement-next'));
  await waitFor(
    () => expect(screen.getByTestId('reimbursement-retained-notice')).toBeInTheDocument(),
    { timeout: 4_000 },
  );
  expect(screen.getByText('RMB-PAGE-2')).toBeInTheDocument();
  failNext = false;
  await user.click(screen.getByTestId('reimbursement-retry'));
  expect(await screen.findByText('RMB-PAGE-3')).toBeInTheDocument();
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'PAID');
  await waitFor(() => expect(history.location.search).toBe('?status=PAID'));
  expect(seen.at(-1)?.status).toBe('PAID');
  expect(seen.at(-1)?.cursor).toBeUndefined();
});

it('hides reimbursement cached rows after a forbidden refetch and after grant loss', async () => {
  let denied = false;
  const { services } = await open('/billing/reimbursements', (services) => {
    vi.spyOn(services.ops.billing, 'listReimbursements').mockImplementation(async () => {
      if (denied)
        throw new ApiError({
          type: 'about:blank',
          title: 'Forbidden',
          status: 403,
          code: 'PERMISSION_DENIED',
          traceId: 'test-trace',
        });
      return reimbursementPage([reimbursement(2, 'SUBMITTED')], 'next-page');
    });
  });
  expect(await screen.findByText('RMB-PAGE-2')).toBeInTheDocument();
  denied = true;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['billing'] });
  });
  await waitFor(() => expect(screen.getByTestId('reimbursement-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByText('RMB-PAGE-2')).toBeNull();
  expect(screen.queryByTestId('reimbursement-next')).toBeNull();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter(
          (permission) => permission !== 'claim.financial.review',
        ),
      },
    }),
  );
  expect(screen.queryByTestId('reimbursement-retry')).toBeNull();
});

it('drops settlement rows when the same actor keeps read permission but loses scope', async () => {
  let resolveNarrow!: (result: SettlementPage) => void;
  let reads = 0;
  const { services } = await open('/billing/settlements', (client) => {
    vi.spyOn(client.ops.billing, 'listSettlements').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? settlementPage([settlement(1)])
        : new Promise<SettlementPage>((resolve) => {
            resolveNarrow = resolve;
          });
    });
  });
  expect(await screen.findByText('SET-PAGE-001')).toBeInTheDocument();
  const before = services.store.getState();
  expect(before.activeTenant!.scopes?.length ?? 0).toBeGreaterThan(0);
  await act(async () =>
    services.store.setState({
      activeTenant: { ...before.activeTenant!, scopes: [] },
    }),
  );
  expect(services.store.getState().session?.actorId).toBe(before.session?.actorId);
  expect(services.store.getState().activeTenant?.permissions).toEqual(
    before.activeTenant?.permissions,
  );
  await waitFor(() => expect(reads).toBe(2));
  expect(screen.queryByText('SET-PAGE-001')).toBeNull();
  await act(async () => resolveNarrow(settlementPage([])));
});

it('drops reimbursement rows when the same actor keeps review permission but loses scope', async () => {
  let resolveNarrow!: (result: ReimbursementPage) => void;
  let reads = 0;
  const { services } = await open('/billing/reimbursements', (client) => {
    vi.spyOn(client.ops.billing, 'listReimbursements').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? reimbursementPage([reimbursement(2, 'SUBMITTED')])
        : new Promise<ReimbursementPage>((resolve) => {
            resolveNarrow = resolve;
          });
    });
  });
  expect(await screen.findByText('RMB-PAGE-2')).toBeInTheDocument();
  const before = services.store.getState();
  expect(before.activeTenant!.scopes?.length ?? 0).toBeGreaterThan(0);
  await act(async () =>
    services.store.setState({
      activeTenant: { ...before.activeTenant!, scopes: [] },
    }),
  );
  expect(services.store.getState().session?.actorId).toBe(before.session?.actorId);
  expect(services.store.getState().activeTenant?.permissions).toEqual(
    before.activeTenant?.permissions,
  );
  await waitFor(() => expect(reads).toBe(2));
  expect(screen.queryByText('RMB-PAGE-2')).toBeNull();
  await act(async () => resolveNarrow(reimbursementPage([])));
});
