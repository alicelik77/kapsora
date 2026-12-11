// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { StrictMode } from 'react';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';
import { batchDates } from './BatchPage';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

async function open(createOnly = false, strict = false) {
  if (createOnly) {
    const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
    account.memberships[0]!.permissions = ['batch.create'];
  }
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: ['/billing/batches/new'] });
  const app = <App services={services} history={history} />;
  render(strict ? <StrictMode>{app}</StrictMode> : app);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('batch-form');
  return { services, history, user };
}

function field(name: string): HTMLInputElement | HTMLSelectElement {
  return document.querySelector(`[name="${name}"]`)!;
}

function validForm() {
  fireEvent.change(field('periodFrom'), { target: { value: '2026-03-01' } });
  fireEvent.change(field('periodTo'), { target: { value: '2026-03-31' } });
  fireEvent.change(field('domainCode'), { target: { value: 'EDUCATION' } });
  fireEvent.change(field('currencyCode'), { target: { value: 'eur' } });
  fireEvent.change(field('payerChoice'), { target: { value: '__tenant__' } });
}

describe('batch creation lifecycle', () => {
  it('requires an explicit payer and creates a named batch from provider billing choices', async () => {
    const { services, history } = await open(true);
    const providerId = services.store
      .getState()
      .activeTenant!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id;
    const page = await services.ops.billing.listBatchPayerOptions(
      services.store.getState().activeTenant!.tenant.id,
      providerId!,
    );
    expect(page.items.length).toBeGreaterThan(0);
    const named = page.items[0]!;
    await waitFor(() =>
      expect(field('payerChoice').querySelector(`option[value="${named.id}"]`)).not.toBeNull(),
    );
    const originalCreate = services.ops.billing.createBatch.bind(services.ops.billing);
    const create = vi
      .spyOn(services.ops.billing, 'createBatch')
      .mockImplementation(async (...args) => {
        const created = await originalCreate(...args);
        return { ...created, data: { ...created.data, payerName: 'Stored payer name' } };
      });
    validForm();
    fireEvent.change(field('payerChoice'), { target: { value: '' } });
    fireEvent.submit(screen.getByTestId('batch-form'));
    expect(create).not.toHaveBeenCalled();
    fireEvent.change(field('payerChoice'), { target: { value: named.id } });
    fireEvent.submit(screen.getByTestId('batch-form'));
    await screen.findByTestId('batch-created-receipt');
    expect(create).toHaveBeenCalledTimes(1);
    expect(create.mock.calls[0]![1].payerOrganizationId).toBe(named.id);
    expect(screen.getByTestId('batch-created-receipt')).toHaveTextContent('Stored payer name');
    expect(screen.getByTestId('batch-created-receipt')).toHaveAttribute('data-payer-id', named.id);
    expect(history.location.pathname).toBe('/billing/batches/new');
  });

  it('rejects a named choice removed by a fresh lookup before POST', async () => {
    const { services } = await open(true);
    const providerId = services.store
      .getState()
      .activeTenant!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id;
    const page = await services.ops.billing.listBatchPayerOptions(
      services.store.getState().activeTenant!.tenant.id,
      providerId!,
    );
    const named = page.items[0]!;
    expect(named).toBeDefined();
    const lookup = vi
      .spyOn(services.ops.billing, 'listBatchPayerOptions')
      .mockResolvedValue({ items: [] });
    const create = vi.spyOn(services.ops.billing, 'createBatch');
    validForm();
    fireEvent.change(field('payerChoice'), { target: { value: named.id } });
    fireEvent.submit(screen.getByTestId('batch-form'));
    await waitFor(() => expect(lookup).toHaveBeenCalled());
    await screen.findByText(/artık yok/i);
    expect(create).not.toHaveBeenCalled();
  });

  it('loads more than 100 known choices across pages without duplicate ids', async () => {
    const billing = api.world.accounts.find((row) => row.username === 'billing.a')!;
    const providerId = billing.memberships[0]!.scopes!.find(
      (scope) => scope.type === 'ORGANIZATION',
    )!.id;
    const source = api.world.invoices.find((row) => row.providerOrganizationId === providerId)!;
    const payer = api.world.relationships.find(
      (row) => row.id === api.world.contracts[0]!.payerOrganizationId,
    )!;
    const added: string[] = [];
    for (let i = 0; i < 105; i += 1) {
      const id = api.world.nextId();
      added.push(id);
      api.world.relationships.push({ ...payer, id });
      api.world.invoices.push({ ...source, id: api.world.nextId(), payerOrganizationId: id });
    }
    const { services } = await open(true);
    const lookup = vi.spyOn(services.ops.billing, 'listBatchPayerOptions');
    await waitFor(() =>
      expect(field('payerChoice').querySelectorAll('option').length).toBeGreaterThan(101),
    );
    const values = [...field('payerChoice').querySelectorAll('option')].map(
      (option) => option.value,
    );
    expect(new Set(values).size).toBe(values.length);
    expect(added.every((id) => values.includes(id))).toBe(true);
    // A fresh complete read at submission also traverses page two.
    validForm();
    fireEvent.change(field('payerChoice'), { target: { value: added.at(-1)! } });
    fireEvent.submit(screen.getByTestId('batch-form'));
    await screen.findByTestId('batch-created-receipt');
    expect(lookup.mock.calls.some((call) => !!call[2]?.cursor)).toBe(true);
  });

  it('keeps the explicit unnamed choice when no known payer references exist', async () => {
    api.world.invoices.forEach((row) => {
      row.payerOrganizationId = null;
    });
    api.world.contracts.length = 0;
    api.world.claims.length = 0;
    const { services } = await open(true);
    await screen.findByText(/bilinen ödeyen seçeneği bulunamadı/i);
    expect(field('payerChoice')).toHaveValue('');
    expect(field('payerChoice').querySelectorAll('option')).toHaveLength(2);
    const create = vi.spyOn(services.ops.billing, 'createBatch');
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    await screen.findByTestId('batch-created-receipt');
    expect(create.mock.calls[0]![1].payerOrganizationId).toBeNull();
  });

  it('discards a late payer lookup after the provider scope changes', async () => {
    const { services } = await open();
    const providerId = services.store
      .getState()
      .activeTenant!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id!;
    const first = await services.ops.billing.listBatchPayerOptions(
      services.store.getState().activeTenant!.tenant.id,
      providerId,
    );
    const named = first.items[0]!;
    await waitFor(() =>
      expect(field('payerChoice').querySelector(`option[value="${named.id}"]`)).not.toBeNull(),
    );
    fireEvent.change(field('payerChoice'), { target: { value: named.id } });
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.spyOn(services.ops.billing, 'listBatchPayerOptions').mockImplementation(async () => {
      await gate;
      return first;
    });
    await act(async () => {
      void services.queryClient.invalidateQueries({
        queryKey: [
          'provider',
          services.store.getState().activeTenant!.tenant.id,
          'billing',
          'batch-payer-options',
        ],
      });
    });
    const tenant = services.store.getState().activeTenant!;
    act(() => services.store.setState({ activeTenant: { ...tenant, scopes: [] } }));
    await act(async () => release());
    expect(field('payerChoice')).toHaveValue('');
  });

  it('uses one tenant calendar day for both default dates at a UTC midnight boundary', () => {
    const instant = new Date('2026-04-01T00:30:00Z');
    expect(batchDates('America/Los_Angeles', instant)).toEqual({
      periodFrom: '2026-03-01',
      periodTo: '2026-03-31',
    });
    expect(batchDates('Europe/Istanbul', instant)).toEqual({
      periodFrom: '2026-04-01',
      periodTo: '2026-04-01',
    });
  });

  it('creates an explicitly chosen non-health, non-TRY batch without payer or extra reads', async () => {
    const { services, history } = await open(true);
    const create = vi.spyOn(services.ops.billing, 'createBatch');
    const batches = vi.spyOn(services.ops.billing, 'listBatches');
    const detail = vi.spyOn(services.ops.billing, 'getBatch');
    const earnings = vi.spyOn(services.ops.billing, 'earnings');
    const invoices = vi.spyOn(services.ops.billing, 'listInvoices');
    const organizations = vi.spyOn(services.ops.organizations, 'list');
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    await screen.findByTestId('batch-created-receipt');
    expect(create).toHaveBeenCalledTimes(1);
    expect(create.mock.calls[0]![1]).toEqual({
      providerOrganizationId: services.store
        .getState()
        .activeTenant!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id,
      periodFrom: '2026-03-01',
      periodTo: '2026-03-31',
      domainCode: 'EDUCATION',
      currencyCode: 'EUR',
      payerOrganizationId: null,
    });
    expect(batches).not.toHaveBeenCalled();
    expect(detail).not.toHaveBeenCalled();
    expect(earnings).not.toHaveBeenCalled();
    expect(invoices).not.toHaveBeenCalled();
    expect(organizations).not.toHaveBeenCalled();
    expect(history.location.pathname).toBe('/billing/batches/new');
    expect(screen.getByTestId('batch-created-receipt')).toHaveTextContent(/İcmal oluşturuldu/);
    expect(field('domainCode')).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Yeni icmal' }));
    expect(screen.queryByTestId('batch-created-receipt')).toBeNull();
    expect(field('domainCode')).toHaveValue('');
    expect(field('payerChoice')).toHaveValue('');
  });

  it.each([
    ['2026-02-30', '2026-03-31'],
    ['2026-03-20', '2026-03-01'],
    ['', '2026-03-31'],
  ])('does not POST an invalid period %s to %s', async (from, to) => {
    const { services } = await open();
    const create = vi.spyOn(services.ops.billing, 'createBatch');
    validForm();
    fireEvent.change(field('periodFrom'), { target: { value: from } });
    fireEvent.change(field('periodTo'), { target: { value: to } });
    fireEvent.submit(screen.getByTestId('batch-form'));
    expect(create).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toBeInTheDocument();
  });

  it('freezes one payload and blocks synchronous duplicate submits and edits while pending', async () => {
    const { services, history } = await open();
    const original = services.ops.billing.createBatch.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const create = vi
      .spyOn(services.ops.billing, 'createBatch')
      .mockImplementation(async (...args) => {
        await gate;
        return original(...args);
      });
    const providerId = services.store
      .getState()
      .activeTenant!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id;
    const payer = (
      await services.ops.billing.listBatchPayerOptions(
        services.store.getState().activeTenant!.tenant.id,
        providerId!,
      )
    ).items[0]!;
    await waitFor(() =>
      expect(field('payerChoice').querySelector(`option[value="${payer.id}"]`)).not.toBeNull(),
    );
    validForm();
    fireEvent.change(field('payerChoice'), { target: { value: payer.id } });
    act(() => {
      fireEvent.submit(screen.getByTestId('batch-form'));
      fireEvent.submit(screen.getByTestId('batch-form'));
      fireEvent.change(field('currencyCode'), { target: { value: 'USD' } });
    });
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(create.mock.calls[0]![1].currencyCode).toBe('EUR');
    expect(create.mock.calls[0]![1].payerOrganizationId).toBe(payer.id);
    expect(field('currencyCode')).toBeDisabled();
    expect(field('payerChoice')).toBeDisabled();
    expect(field('domainCode')).toBeDisabled();
    expect(field('periodFrom')).toBeDisabled();
    await act(async () => release());
    await waitFor(() =>
      expect(history.location.pathname).toMatch(/^\/billing\/batches\/[0-9a-f-]+$/),
    );
  });

  it('ignores a late result after leaving the create route', async () => {
    const { services, history } = await open();
    const original = services.ops.billing.createBatch.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.spyOn(services.ops.billing, 'createBatch').mockImplementation(async (...args) => {
      await gate;
      return original(...args);
    });
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    await act(async () => history.push('/billing/batches'));
    await act(async () => release());
    expect(history.location.pathname).toBe('/billing/batches');
  });

  it('ignores a late result after the create grant disappears', async () => {
    const { services, history } = await open();
    const original = services.ops.billing.createBatch.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.spyOn(services.ops.billing, 'createBatch').mockImplementation(async (...args) => {
      await gate;
      return original(...args);
    });
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    const tenant = services.store.getState().activeTenant!;
    act(() =>
      services.store.setState({
        activeTenant: {
          ...tenant,
          permissions: tenant.permissions.filter((permission) => permission !== 'batch.create'),
        },
      }),
    );
    await act(async () => release());
    expect(history.location.pathname).toBe('/billing/batches/new');
    expect(screen.getByTestId('provider-route-denied')).toBeInTheDocument();
  });

  it('discards a draft and a pending result when the organization scope changes', async () => {
    const { services, history } = await open();
    const original = services.ops.billing.createBatch.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.spyOn(services.ops.billing, 'createBatch').mockImplementation(async (...args) => {
      await gate;
      return original(...args);
    });
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    const tenant = services.store.getState().activeTenant!;
    act(() => services.store.setState({ activeTenant: { ...tenant, scopes: [] } }));
    expect(field('domainCode')).toHaveValue('');
    expect(field('currencyCode')).toHaveValue('');
    await act(async () => release());
    expect(history.location.pathname).toBe('/billing/batches/new');
    expect(screen.queryByTestId('batch-created-receipt')).toBeNull();
  });

  it('creates successfully under StrictMode', async () => {
    const { services, history } = await open(false, true);
    const create = vi.spyOn(services.ops.billing, 'createBatch');
    validForm();
    fireEvent.submit(screen.getByTestId('batch-form'));
    await waitFor(() =>
      expect(history.location.pathname).toMatch(/^\/billing\/batches\/[0-9a-f-]+$/),
    );
    expect(create).toHaveBeenCalledTimes(1);
  });
});
