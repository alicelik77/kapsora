// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { ApiError, type Claim, type ClaimPage, type ClaimStatus } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';
import { CLAIM_STATUSES } from './ClaimListPage';

const { api, server } = createMockServer();
const claim = (number: number, status: ClaimStatus = 'PENDING_FINANCIAL'): Claim =>
  ({
    id: `00000000-0000-4000-8000-${String(number).padStart(12, '0')}`,
    reference: `CLM-PAGE-${String(number).padStart(2, '0')}`,
    personId: '11111111-1111-4111-8111-111111111112',
    providerOrganizationId: '11111111-1111-4111-8111-111111111113',
    status,
    serviceDateFrom: '2026-11-01',
    serviceDateTo: '2026-11-01',
    lines: [],
  }) as unknown as Claim;
const page = (items: Claim[], nextCursor: string | null = null): ClaimPage => ({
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
  await screen.findByRole('combobox', { name: /Durum/ });
  return { services, history, user };
}

it('reaches records beyond 50, preserves cursor through detail return, and goes back', async () => {
  const first = Array.from({ length: 50 }, (_, i) => claim(i + 1));
  const second = claim(51);
  const seen: Array<{ cursor?: string; limit?: number }> = [];
  const { history, user } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
      seen.push(query ?? {});
      return query?.cursor ? page([second]) : page(first, 'cursor-one');
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  expect(within(screen.getByTestId('claim-table')).getAllByRole('row')).toHaveLength(51);
  await user.click(screen.getByTestId('claim-next'));
  expect(await screen.findByText('CLM-PAGE-51')).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=cursor-one');
  expect(seen).toContainEqual({ limit: 50, cursor: 'cursor-one' });
  await user.click(screen.getByRole('link', { name: 'CLM-PAGE-51' }));
  await waitFor(() => expect(history.location.pathname).toContain('/claims/'));
  await act(async () => history.back());
  expect(await screen.findByText('CLM-PAGE-51')).toBeInTheDocument();
  expect(history.location.search).toBe('?cursor=cursor-one');
  await user.click(screen.getByTestId('claim-previous'));
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  expect(history.location.search).toBe('');
});

it('labels a direct cursor return as first-page navigation when its trail is unknown', async () => {
  const { user, history } = await open('/claims?cursor=cursor-one', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockResolvedValue(page([claim(51)]));
  });
  expect(await screen.findByText('CLM-PAGE-51')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'İlk sayfa' }));
  await waitFor(() => expect(history.location.search).toBe(''));
});

it('identifies an empty later page without claiming the filtered list is empty', async () => {
  await open('/claims?status=SETTLED&cursor=cursor-one', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockResolvedValue(page([]));
  });
  expect(await screen.findByText('Bu sayfada hasar dosyası bulunamadı.')).toBeInTheDocument();
  expect(screen.queryByText('Bu durumda hasar dosyası bulunamadı.')).toBeNull();
  expect(screen.getByRole('button', { name: 'İlk sayfa' })).toBeEnabled();
});

it('offers every contract status, clears cursor on filter change, and ignores invalid search', async () => {
  const seen: Array<{ status?: string; cursor?: string }> = [];
  const { history, user } = await open('/claims?status=BOGUS&cursor=%25bad', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
      seen.push(query ?? {});
      return page([claim(1)], 'cursor-one');
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  expect(seen[0]?.status).toBeUndefined();
  expect(seen[0]?.cursor).toBeUndefined();
  const select = screen.getByRole('combobox', { name: /Durum/ });
  const values = within(select)
    .getAllByRole('option')
    .map((option) => (option as HTMLOptionElement).value);
  expect(values).toHaveLength(CLAIM_STATUSES.length + 1);
  for (const status of CLAIM_STATUSES) expect(values).toContain(status);
  await user.click(screen.getByTestId('claim-next'));
  await user.selectOptions(select, 'SETTLED');
  await waitFor(() => expect(history.location.search).toBe('?status=SETTLED'));
  expect(seen.at(-1)).toMatchObject({ status: 'SETTLED' });
  expect(seen.at(-1)?.cursor).toBeUndefined();
});

it('keeps a labeled same-context page after failure, then retries, but drops it on actor change', async () => {
  let nextAttempts = 0;
  const { services, user } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
      if (services.store.getState().session?.actorId === 'another-actor')
        throw new Error('new actor cannot read this page');
      if (!query?.cursor) return page([claim(1)], 'cursor-one');
      nextAttempts++;
      if (nextAttempts <= 2) throw new Error('temporary failure');
      return page([claim(51)]);
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  await user.click(screen.getByTestId('claim-next'));
  await waitFor(() => expect(screen.getByTestId('claim-retained-notice')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.getByText('CLM-PAGE-01')).toBeInTheDocument();
  await user.click(screen.getByTestId('claim-retry'));
  expect(await screen.findByText('CLM-PAGE-51')).toBeInTheDocument();
  expect(screen.queryByTestId('claim-retained-notice')).toBeNull();
  await act(async () =>
    services.store.setState((state) => ({
      session: { ...state.session!, actorId: 'another-actor' },
    })),
  );
  await waitFor(() => expect(screen.queryByText('CLM-PAGE-51')).toBeNull());
  expect(screen.queryByTestId('claim-retained-notice')).toBeNull();
});

it('labels a failed refetch and never carries its rows into a failed status filter', async () => {
  let failure: 'none' | 'refetch' | 'filter' = 'none';
  const { services, user } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
      if (failure === 'refetch' || (failure === 'filter' && query?.status === 'REJECTED'))
        throw new Error('temporary failure');
      return page([claim(1)]);
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  failure = 'refetch';
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['claims'] });
  });
  await waitFor(() => expect(screen.getByTestId('claim-retained-notice')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.getByText('CLM-PAGE-01')).toBeInTheDocument();
  failure = 'filter';
  await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'REJECTED');
  await waitFor(() => expect(screen.getByTestId('claim-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByText('CLM-PAGE-01')).toBeNull();
  expect(screen.queryByTestId('claim-retained-notice')).toBeNull();
});

it.each([401, 403])('hides a loaded page when a new read returns %i', async (status) => {
  let denied = false;
  const { services } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async () => {
      if (denied)
        throw new ApiError({
          type: 'about:blank',
          title: 'Access refused',
          status,
          code: status === 401 ? 'UNAUTHENTICATED' : 'PERMISSION_DENIED',
          traceId: 'test-trace',
        });
      return page([claim(1)], 'cursor-one');
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  denied = true;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['claims'] });
  });
  await waitFor(() => expect(screen.getByTestId('claim-retry')).toBeInTheDocument(), {
    timeout: 4_000,
  });
  expect(screen.queryByText('CLM-PAGE-01')).toBeNull();
  expect(screen.queryByTestId('claim-retained-notice')).toBeNull();
  expect(screen.queryByTestId('claim-next')).toBeNull();
});

it('immediately hides cached rows and stops reads when claim permission is removed', async () => {
  let reads = 0;
  const { services } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async () => {
      reads++;
      return page([claim(1)], 'cursor-one');
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter((value) => value !== 'claim.read'),
      },
    }),
  );
  expect(screen.queryByText('CLM-PAGE-01')).toBeNull();
  expect(screen.queryByTestId('claim-next')).toBeNull();
  expect(screen.queryByTestId('claim-retained-notice')).toBeNull();
  expect(screen.getByRole('alert')).toBeInTheDocument();
  const before = reads;
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['claims'] });
  });
  expect(reads).toBe(before);
});

it('drops cached claim rows when the same actor retains claim.read but loses scope', async () => {
  let resolveNarrow!: (result: ClaimPage) => void;
  let reads = 0;
  const { services } = await open('/claims', (client) => {
    vi.spyOn(client.ops.claims, 'list').mockImplementation(async () => {
      reads++;
      return reads === 1
        ? page([claim(1)])
        : new Promise<ClaimPage>((resolve) => {
            resolveNarrow = resolve;
          });
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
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
  expect(screen.queryByText('CLM-PAGE-01')).toBeNull();
  await act(async () => resolveNarrow(page([])));
});

it('refetches the actor-scoped list through the claim mutation invalidation prefix', async () => {
  let reads = 0;
  const { services } = await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async () => {
      reads++;
      return page([claim(1)]);
    });
  });
  expect(await screen.findByText('CLM-PAGE-01')).toBeInTheDocument();
  const tenant = services.store.getState().activeTenant!.tenant.id;
  await act(async () => {
    await services.queryClient.invalidateQueries({
      queryKey: ['claims', tenant, 'list'],
    });
  });
  await waitFor(() => expect(reads).toBeGreaterThan(1));
});

it('shows first-load retry, filtered emptiness, and narrow cards without restricted name reads', async () => {
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  );
  let fail = true;
  const { services, user } = await open('/claims?status=REJECTED', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockImplementation(async () => {
      if (fail) throw new Error('temporary failure');
      return page([]);
    });
  });
  const retry = await screen.findByTestId('claim-retry', {}, { timeout: 4_000 });
  fail = false;
  await user.click(retry);
  expect(await screen.findByTestId('claim-clear-filter')).toBeInTheDocument();
  const people = vi.spyOn(services.ops.people, 'get');
  const organizations = vi.spyOn(services.ops.organizations, 'get');
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        permissions: active.permissions.filter(
          (value) => value !== 'member.read' && value !== 'organization.read',
        ),
      },
    }),
  );
  vi.spyOn(services.ops.claims, 'list').mockResolvedValue(page([claim(1)]));
  await user.click(await screen.findByTestId('claim-clear-filter'));
  expect(await screen.findByTestId('claim-cards')).toBeInTheDocument();
  expect(screen.queryByTestId('claim-table')).toBeNull();
  expect(people).not.toHaveBeenCalled();
  expect(organizations).not.toHaveBeenCalled();
});

it('shows the decided total a claim carries and a dash for one still undecided', async () => {
  const decided = {
    ...claim(1, 'APPROVED'),
    approvedTotal: '1250.5',
    payerTotal: '1000',
    memberTotal: '250.5',
    currencyCode: 'TRY',
  } as Claim;
  const undecided = claim(2, 'PENDING_FINANCIAL');
  await open('/claims', (services) => {
    vi.spyOn(services.ops.claims, 'list').mockResolvedValue(page([decided, undecided]));
  });
  const table = await screen.findByTestId('claim-table');
  expect(within(table).getByRole('columnheader', { name: 'Onaylanan toplam' })).toBeInTheDocument();
  const totals = await within(table).findAllByTestId('claim-approved-total');
  // The figure is the server's sum, printed as sent; an undecided claim is a dash, not 0,00.
  expect(totals.map((cell) => cell.textContent)).toEqual(['1.250,50 TRY', '—']);
});
