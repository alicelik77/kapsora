// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from './App';
import { createServices } from './services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  api.reset();
});
afterAll(() => server.close());

async function mount(path = '/requests') {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByRole('heading', { name: 'Taleplerim' });
  return { services, history, user };
}

it('uses validated URL status and cursor, and retries a failed page in the same provider scope', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const actual = services.ops.requests.list.bind(services.ops.requests);
  const list = vi.spyOn(services.ops.requests, 'list');
  let failOlder = true;
  list.mockImplementation(async (tenantId, query) => {
    const page = await actual(tenantId, { limit: 50, status: 'PENDING_REVIEW' });
    if (query?.cursor === 'older') {
      if (failOlder) {
        failOlder = false;
        throw new Error('Page unavailable');
      }
      return { items: page.items.slice(1, 2), nextCursor: null };
    }
    return { items: page.items.slice(0, 1), nextCursor: 'older' };
  });
  const history = createMemoryHistory({ initialEntries: ['/requests?status=PENDING_REVIEW'] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const filter = await screen.findByRole('combobox', { name: 'Durum' });
  expect(filter).toHaveValue('PENDING_REVIEW');
  const first = await screen.findByTestId('my-requests-table');
  expect(within(first).getAllByRole('link')).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: 'Sonraki sayfa' }));
  await screen.findByText(/Beklenmeyen bir hata oluştu/);
  expect(screen.queryByTestId('my-requests-table')).toBeNull();
  expect(screen.getByRole('button', { name: 'Önceki sayfa' })).toBeEnabled();
  await user.click(screen.getByRole('button', { name: 'Yeniden dene' }));
  await waitFor(() => expect(list).toHaveBeenCalledTimes(3));
  expect(list.mock.calls.map(([_, query]) => query)).toEqual([
    { limit: 50, status: 'PENDING_REVIEW' },
    { limit: 50, status: 'PENDING_REVIEW', cursor: 'older' },
    { limit: 50, status: 'PENDING_REVIEW', cursor: 'older' },
  ]);
  expect(new Set(list.mock.calls.map(([tenantId]) => tenantId)).size).toBe(1);
  expect(list.mock.calls.every(([_, query]) => !query?.providerOrganizationId)).toBe(true);
  expect(new URLSearchParams(history.location.search).get('cursor')).toBe('older');
  expect(new URLSearchParams(history.location.search).get('status')).toBe('PENDING_REVIEW');
  await user.click(screen.getByRole('button', { name: 'Önceki sayfa' }));
  await waitFor(() => expect(history.location.search).toBe('?status=PENDING_REVIEW'));
}, 20_000);

it('renders a single card control set on narrow screens and clears cursor when status changes', async () => {
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
  const { history, user } = await mount('/requests?status=PENDING_REVIEW');
  const cards = await screen.findByTestId('my-requests-cards');
  expect(screen.queryByTestId('my-requests-table')).toBeNull();
  expect(within(cards).getAllByRole('link').length).toBeGreaterThan(0);
  expect(
    within(cards)
      .getAllByRole('link')
      .every((link) => link.hasAttribute('data-tour')),
  ).toBe(true);
  await user.selectOptions(screen.getByRole('combobox', { name: 'Durum' }), 'APPROVED');
  await waitFor(() => expect(history.location.search).toBe('?status=APPROVED'));
  expect(screen.getByRole('combobox', { name: 'Durum' })).toHaveValue('APPROVED');
}, 20_000);
