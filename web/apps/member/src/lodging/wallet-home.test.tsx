import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';
import { exactQuantity } from './words';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
  window.localStorage.clear();
  window.sessionStorage.clear();
});
afterAll(() => server.close());

async function openHome(configure?: (services: ReturnType<typeof createServices>) => void) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  configure?.(services);
  const history = createMemoryHistory({ initialEntries: ['/'] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'member.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return { services, user };
}

it('shows every returned account in API order with separate exact balances and benefit metadata', async () => {
  await openHome((services) => {
    const list = services.ops.entitlements.listPersonEntitlements.bind(services.ops.entitlements);
    vi.spyOn(services.ops.entitlements, 'listPersonEntitlements').mockImplementation(
      async (...args) => {
        const accounts = await list(...args);
        const base = accounts[0]!;
        return [
          {
            ...base,
            id: 'money',
            // End-exclusive on the wire: the account covers 2026 and nothing of 2027.
            benefitPeriodFrom: '2026-01-01',
            benefitPeriodTo: '2027-01-01',
            definition: {
              ...base.definition,
              name: 'Sağlık bütçesi',
              unitType: 'MONEY' as const,
              currencyCode: 'TRY',
            },
            available: '39874.500000',
            reserved: '0.000001',
            consumed: '125.500000',
            shared: true,
          },
          {
            ...base,
            id: 'sessions',
            definition: { ...base.definition, name: 'Fizyoterapi', unitType: 'SESSION' as const },
            available: '1.250000',
            reserved: '0.000000',
            consumed: '2.500000',
            shared: false,
          },
          {
            ...base,
            id: 'nights',
            definition: {
              ...base.definition,
              name: 'Konaklama gecesi',
              unitType: 'NIGHT' as const,
            },
            available: '0.000000',
            reserved: '0.000000',
            consumed: '7.000000',
            shared: false,
          },
        ];
      },
    );
  });
  const rows = within(await screen.findByTestId('remaining-list')).getAllByTestId('remaining-row');
  expect(rows.map((row) => row.querySelector('h3')?.textContent)).toEqual([
    'Sağlık bütçesi',
    'Fizyoterapi',
    'Konaklama gecesi',
  ]);
  expect(within(rows[0]!).getByTestId('balance-available')).toHaveTextContent('39.874,50 TRY');
  expect(within(rows[0]!).getByTestId('balance-reserved')).toHaveTextContent('0,000001 TRY');
  expect(within(rows[0]!).getByTestId('balance-consumed')).toHaveTextContent('125,50 TRY');
  expect(rows[0]).toHaveTextContent('Aile ile paylaşımlı');
  expect(rows[0]).toHaveTextContent('Dönem: 01.01.2026 – 31.12.2026');
  expect(rows[0]).not.toHaveTextContent('01.01.2027');
  expect(within(rows[1]!).getByTestId('balance-available')).toHaveTextContent('1,25 seans');
  expect(within(rows[2]!).getByTestId('balance-available')).toHaveTextContent('0 gece');
  expect(screen.getByTestId('home-reimbursements')).toHaveAttribute('href', '/reimbursements');
  expect(screen.getAllByRole('link', { name: 'Geri ödemelerim' }).length).toBeGreaterThan(0);
  expect(screen.getAllByRole('link', { name: 'Konaklama ara' }).length).toBeGreaterThan(0);
});

it('never rounds a ledger decimal through JavaScript Number', () => {
  expect(exactQuantity('9007199254740993.000001', 'tr')).toBe('9.007.199.254.740.993,000001');
  expect(exactQuantity('0.000000', 'tr')).toBe('0');
  expect(exactQuantity('0.000001', 'tr', 2)).toBe('0,000001');
});

it('hides stale balances during refresh and then shows the returned empty state', async () => {
  let release!: (
    value: Awaited<
      ReturnType<ReturnType<typeof createServices>['ops']['entitlements']['listPersonEntitlements']>
    >,
  ) => void;
  let calls = 0;
  const { services } = await openHome((services) => {
    services.queryClient.setDefaultOptions({ queries: { retry: false } });
    const list = services.ops.entitlements.listPersonEntitlements.bind(services.ops.entitlements);
    vi.spyOn(services.ops.entitlements, 'listPersonEntitlements').mockImplementation(
      async (...args) => {
        calls++;
        if (calls === 1) return list(...args);
        if (calls === 2)
          return new Promise((resolve) => {
            release = resolve;
          });
        return list(...args);
      },
    );
  });
  await screen.findByTestId('remaining-list');
  act(() => {
    void services.queryClient.invalidateQueries({ queryKey: ['member'] });
  });
  expect(await screen.findByText('Haklarınız yenileniyor…')).toBeInTheDocument();
  expect(screen.queryByTestId('remaining-list')).toBeNull();
  await act(async () => {
    release([]);
  });
  expect(await screen.findByText('Bu dönem için hak hesabı görünmüyor.')).toBeInTheDocument();
});

it('shows a failed wallet read with an explicit retry', async () => {
  let calls = 0;
  const { user } = await openHome((services) => {
    services.queryClient.setDefaultOptions({ queries: { retry: false } });
    const list = services.ops.entitlements.listPersonEntitlements.bind(services.ops.entitlements);
    vi.spyOn(services.ops.entitlements, 'listPersonEntitlements').mockImplementation(
      async (...args) => {
        if (++calls === 1) throw new Error('wallet unavailable');
        return list(...args);
      },
    );
  });
  expect(await screen.findByRole('button', { name: 'Yeniden dene' })).toBeInTheDocument();
  expect(screen.queryByTestId('remaining-list')).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Yeniden dene' }));
  expect(await screen.findByTestId('remaining-list')).toBeInTheDocument();
});

it('clears a prior wallet when the active person becomes unbound and does not request another person wallet', async () => {
  const { services } = await openHome();
  await screen.findByTestId('remaining-list');
  const list = vi.spyOn(services.ops.entitlements, 'listPersonEntitlements');
  const active = services.store.getState().activeTenant!;
  const oldWalletKey = [
    'member',
    active.tenant.id,
    'entitlements',
    services.store.getState().me!.actorId,
    active.personId,
  ];
  act(() => services.store.setState({ activeTenant: { ...active, personId: null } }));
  expect(await screen.findByText(/henüz bir hak sahibine bağlanmamış/)).toBeInTheDocument();
  expect(screen.queryByTestId('remaining-list')).toBeNull();
  expect(services.queryClient.getQueryData(oldWalletKey)).toBeUndefined();
  expect(list).not.toHaveBeenCalled();
});

it('does not call the person entitlement endpoint for a member with no person binding', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  await services.store.login('member.a', 'demo parola 2026 kapsora');
  const active = services.store.getState().activeTenant!;
  services.store.setState({ activeTenant: { ...active, personId: null } });
  const list = vi.spyOn(services.ops.entitlements, 'listPersonEntitlements');
  render(<App services={services} history={createMemoryHistory({ initialEntries: ['/'] })} />);
  expect(await screen.findByText(/henüz bir hak sahibine bağlanmamış/)).toBeInTheDocument();
  expect(screen.queryByTestId('remaining-list')).toBeNull();
  expect(list).not.toHaveBeenCalled();
});

it('drops the old wallet immediately when the active tenant changes', async () => {
  const { services } = await openHome();
  await screen.findByTestId('remaining-list');
  const previous = services.store.getState().activeTenant!;
  const oldWalletKey = [
    'member',
    previous.tenant.id,
    'entitlements',
    services.store.getState().me!.actorId,
    previous.personId,
  ];
  const list = vi
    .spyOn(services.ops.entitlements, 'listPersonEntitlements')
    .mockImplementation(() => new Promise(() => {}));
  act(() =>
    services.store.setState({
      activeTenant: { ...previous, tenant: { ...previous.tenant, id: 'other-tenant' } },
    }),
  );
  expect(screen.queryByTestId('remaining-list')).toBeNull();
  expect(services.queryClient.getQueryData(oldWalletKey)).toBeUndefined();
  expect(list).toHaveBeenCalledWith('other-tenant', previous.personId);
});
