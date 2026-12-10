// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { StrictMode } from 'react';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const BASE = 'http://mock.test';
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

function mount(strict = false) {
  const services = createServices({ baseUrl: BASE });
  const history = createMemoryHistory({ initialEntries: ['/billing'] });
  const app = <App services={services} history={history} />;
  render(strict ? <StrictMode>{app}</StrictMode> : app);
  return { services, history };
}

async function login() {
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return user;
}

function providerId() {
  const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
  return account.memberships[0]!.scopes!.find((scope) => scope.type === 'ORGANIZATION')!.id!;
}

async function openSelected(strict = false) {
  const { services, history } = mount(strict);
  const user = await login();
  const tenantId = services.store.getState().activeTenant!.tenant.id;
  const earnings = await services.ops.billing.earnings(tenantId, providerId(), {});
  const bucket = earnings.currencies.find((row) => row.invoiceableClaimIds.length >= 2)!;
  expect(bucket).toBeDefined();
  const [firstId, secondId] = bucket.invoiceableClaimIds;
  await act(async () =>
    history.push(`/billing/invoices/new?currency=${bucket.currencyCode}&claims=${firstId}`),
  );
  await screen.findByTestId('selected-claims');
  await waitFor(() => expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled());
  const header = screen.getByTestId('invoice-header');
  fireEvent.change(header.querySelector('[name="invoiceNumber"]')!, {
    target: { value: 'PREP-REVIEW-1' },
  });
  fireEvent.change(header.querySelector('[name="lineExtensionAmount"]')!, {
    target: { value: '81.23' },
  });
  fireEvent.change(header.querySelector('[name="taxAmount"]')!, { target: { value: '0' } });
  fireEvent.change(header.querySelector('[name="payableAmount"]')!, { target: { value: '81.23' } });
  await user.selectOptions(header.querySelector('[name="domainCode"]')!, 'HEALTH');
  await user.selectOptions(header.querySelector('[name="payerChoice"]')!, '__tenant__');
  expect(screen.getByRole('button', { name: 'Kaydet' })).toBeEnabled();
  return {
    services,
    history,
    user,
    tenantId,
    firstId: firstId!,
    secondId: secondId!,
    currency: bucket.currencyCode,
    header,
  };
}

describe('selected invoice preparation at Save', () => {
  it('requires an explicit payer on a new invoice without source claims', async () => {
    const { services, history } = mount();
    await login();
    await act(async () => history.push('/billing/invoices/new'));
    const header = await screen.findByTestId('invoice-header');
    const create = vi.spyOn(services.ops.billing, 'createInvoice');
    fireEvent.change(header.querySelector('[name="invoiceNumber"]')!, {
      target: { value: 'PAYER-REQUIRED-1' },
    });
    fireEvent.change(header.querySelector('[name="lineExtensionAmount"]')!, {
      target: { value: '10' },
    });
    fireEvent.change(header.querySelector('[name="taxAmount"]')!, { target: { value: '0' } });
    fireEvent.change(header.querySelector('[name="payableAmount"]')!, { target: { value: '10' } });
    fireEvent.change(header.querySelector('[name="domainCode"]')!, { target: { value: 'HEALTH' } });
    expect(header.querySelector('[name="payerChoice"]')).toHaveValue('');
    expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
    fireEvent.submit(header);
    expect(create).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent(/ödeyen seçin/i);
  });

  it('uses an explicitly selected named payer without organization or contract reads', async () => {
    const { services, user, tenantId } = await openSelected();
    const options = await services.ops.billing.listInvoicePayerOptions(tenantId, providerId());
    const named = options.items[0]!;
    expect(named).toBeDefined();
    await waitFor(() =>
      expect(
        screen.getByTestId('invoice-header').querySelector(`option[value="${named.id}"]`),
      ).not.toBeNull(),
    );
    const organizations = vi.spyOn(services.ops.organizations, 'list');
    const contracts = vi.spyOn(services.ops.contracts, 'list');
    const create = vi.spyOn(services.ops.billing, 'createInvoice');
    await user.selectOptions(
      screen.getByTestId('invoice-header').querySelector('[name="payerChoice"]')!,
      named.id,
    );
    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(create.mock.calls[0]![1].payerOrganizationId).toBe(named.id);
    expect(organizations).not.toHaveBeenCalled();
    expect(contracts).not.toHaveBeenCalled();
  });

  it('blocks a named invoice payer removed by fresh lookup before POST', async () => {
    const { services, user, tenantId } = await openSelected();
    const named = (await services.ops.billing.listInvoicePayerOptions(tenantId, providerId()))
      .items[0]!;
    await waitFor(() =>
      expect(
        screen.getByTestId('invoice-header').querySelector(`option[value="${named.id}"]`),
      ).not.toBeNull(),
    );
    await user.selectOptions(
      screen.getByTestId('invoice-header').querySelector('[name="payerChoice"]')!,
      named.id,
    );
    vi.spyOn(services.ops.billing, 'listInvoicePayerOptions').mockResolvedValue({ items: [] });
    const create = vi.spyOn(services.ops.billing, 'createInvoice');
    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await screen.findByText(/artık yok/i);
    expect(create).not.toHaveBeenCalled();
  });

  it('does not create after a late payer lookup returns on another route', async () => {
    const { services, history, user, tenantId } = await openSelected();
    const named = (await services.ops.billing.listInvoicePayerOptions(tenantId, providerId()))
      .items[0]!;
    await waitFor(() =>
      expect(
        screen.getByTestId('invoice-header').querySelector(`option[value="${named.id}"]`),
      ).not.toBeNull(),
    );
    await user.selectOptions(
      screen.getByTestId('invoice-header').querySelector('[name="payerChoice"]')!,
      named.id,
    );
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const original = services.ops.billing.listInvoicePayerOptions.bind(services.ops.billing);
    const lookup = vi
      .spyOn(services.ops.billing, 'listInvoicePayerOptions')
      .mockImplementation(async (...args) => {
        await gate;
        return original(...args);
      });
    const create = vi.spyOn(services.ops.billing, 'createInvoice');
    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(lookup).toHaveBeenCalled());
    await act(async () => history.push('/billing'));
    await act(async () => release());
    expect(create).not.toHaveBeenCalled();
  });

  it('loads more than 100 invoice payer references across pages without duplicate choices', async () => {
    const source = api.world.invoices.find((row) => row.providerOrganizationId === providerId())!;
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
    const { history } = mount();
    await login();
    await act(async () => history.push('/billing/invoices/new'));
    const header = await screen.findByTestId('invoice-header');
    await waitFor(() =>
      expect(header.querySelectorAll('[name="payerChoice"] option').length).toBeGreaterThan(101),
    );
    const values = [...header.querySelectorAll('[name="payerChoice"] option')].map(
      (option) => (option as HTMLOptionElement).value,
    );
    expect(new Set(values).size).toBe(values.length);
    expect(added.every((id) => values.includes(id))).toBe(true);
  });

  it('revalidates and creates a selected invoice under StrictMode', async () => {
    const { services, history, user, firstId } = await openSelected(true);
    const earnings = vi.spyOn(services.ops.billing, 'earnings');
    const create = vi.spyOn(services.ops.billing, 'createInvoice');

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(earnings).toHaveBeenCalled();
    await waitFor(() => expect(history.location.pathname).toMatch(/^\/billing\/invoices\/[^/]+$/));
    expect(history.location.search).toContain(firstId);
  });

  it('deduplicates a multi-claim selection and uses verified server currency without a hint', async () => {
    const { services, history, user, firstId, secondId, currency } = await openSelected(true);
    await act(async () =>
      history.push(`/billing/invoices/new?claims=${firstId},${secondId},${firstId}`),
    );
    const selected = await screen.findByTestId('selected-claims');
    expect(within(selected).getAllByRole('listitem')).toHaveLength(2);
    const header = screen.getByTestId('invoice-header');
    fireEvent.change(header.querySelector('[name="invoiceNumber"]')!, {
      target: { value: 'PREP-MULTI-1' },
    });
    fireEvent.change(header.querySelector('[name="lineExtensionAmount"]')!, {
      target: { value: '100.00' },
    });
    fireEvent.change(header.querySelector('[name="taxAmount"]')!, { target: { value: '0' } });
    fireEvent.change(header.querySelector('[name="payableAmount"]')!, {
      target: { value: '100.00' },
    });
    await user.selectOptions(header.querySelector('[name="domainCode"]')!, 'HEALTH');
    await user.selectOptions(header.querySelector('[name="payerChoice"]')!, '__tenant__');
    const create = vi.spyOn(services.ops.billing, 'createInvoice');

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(create.mock.calls[0]![1].currencyCode).toBe(currency);
    await waitFor(() => expect(history.location.pathname).toMatch(/^\/billing\/invoices\/[^/]+$/));
    expect(new URLSearchParams(history.location.search).get('claims')).toBe(
      `${firstId},${secondId}`,
    );
  });

  it('blocks create when fresh earnings has lost the claim after entry validation', async () => {
    const { services, user, firstId } = await openSelected();
    const original = services.ops.billing.earnings.bind(services.ops.billing);
    const earnings = vi
      .spyOn(services.ops.billing, 'earnings')
      .mockImplementation(async (tenant, provider, query) => {
        const fresh = await original(tenant, provider, query);
        return {
          ...fresh,
          currencies: fresh.currencies.map((row) => ({
            ...row,
            invoiceableClaimIds: row.invoiceableClaimIds.filter((id) => id !== firstId),
          })),
        };
      });
    const create = vi.spyOn(services.ops.billing, 'createInvoice');
    const before = api.world.invoices.length;

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(earnings).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument());
    expect(create).not.toHaveBeenCalled();
    expect(api.world.invoices).toHaveLength(before);
  });

  it.each(['not-a-uuid', ''])(
    'keeps claims=%s in selected mode without financial reads or a regular Save',
    async (raw) => {
      const { services, history } = mount();
      await login();
      await waitFor(() => expect(services.store.getState().activeTenant).toBeDefined());
      const earnings = vi.spyOn(services.ops.billing, 'earnings');
      const claim = vi.spyOn(services.ops.claims, 'get');
      const readiness = vi.spyOn(services.ops.claims, 'readiness');
      const create = vi.spyOn(services.ops.billing, 'createInvoice');

      await act(async () => history.push(`/billing/invoices/new?claims=${raw}`));
      expect(await screen.findByTestId('invoice-preparation')).toBeInTheDocument();
      expect(screen.getByRole('alert')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
      expect(earnings).not.toHaveBeenCalled();
      expect(claim).not.toHaveBeenCalled();
      expect(readiness).not.toHaveBeenCalled();
      fireEvent.submit(screen.getByTestId('invoice-header'));
      expect(create).not.toHaveBeenCalled();
    },
  );

  it('requires claim.read before looking up a selected claim', async () => {
    const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
    account.memberships[0]!.permissions = ['invoice.read', 'invoice.manage'];
    const { services, history } = mount();
    await login();
    await waitFor(() => expect(services.store.getState().activeTenant).toBeDefined());
    const id = api.world.claims.find((row) => row.providerOrganizationId === providerId())!.id;
    expect(id).toBeDefined();
    const claim = vi.spyOn(services.ops.claims, 'get');
    const readiness = vi.spyOn(services.ops.claims, 'readiness');
    const create = vi.spyOn(services.ops.billing, 'createInvoice');

    await act(async () => history.push(`/billing/invoices/new?claims=${id}`));
    expect(await screen.findByTestId('invoice-preparation')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
    expect(claim).not.toHaveBeenCalled();
    expect(readiness).not.toHaveBeenCalled();
    fireEvent.submit(screen.getByTestId('invoice-header'));
    expect(create).not.toHaveBeenCalled();
  });

  it('hides a previous prepared verdict when refresh fails and recovers on retry', async () => {
    const { services, user, firstId } = await openSelected();
    const original = services.ops.claims.readiness.bind(services.ops.claims);
    const readiness = vi
      .spyOn(services.ops.claims, 'readiness')
      .mockRejectedValueOnce(new Error('Readiness unavailable'));
    const panel = screen.getByTestId('invoice-preparation');

    await user.click(within(panel).getByRole('button', { name: 'Hazırlığı yenile' }));
    await waitFor(() => expect(screen.queryByTestId('selected-claims')).toBeNull());
    expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
    await user.click(within(panel).getByRole('button', { name: 'Yeniden dene' }));
    expect(await screen.findByTestId('selected-claims')).toBeInTheDocument();
    expect(readiness).toHaveBeenCalledWith(expect.any(String), firstId);
    readiness.mockImplementation(original);
  });

  it('refetches a cached selected source when returning through earnings', async () => {
    const { services, history, user, firstId, currency } = await openSelected();
    const earnings = vi.spyOn(services.ops.billing, 'earnings');
    await user.click(
      within(screen.getByTestId('invoice-preparation')).getByRole('link', {
        name: 'Cari hesaba dön',
      }),
    );
    await waitFor(() => expect(history.location.pathname).toBe('/billing'));
    earnings.mockClear();
    await act(async () =>
      history.push(`/billing/invoices/new?currency=${currency}&claims=${firstId}`),
    );
    expect(await screen.findByTestId('selected-claims')).toBeInTheDocument();
    await waitFor(() =>
      expect(earnings).toHaveBeenCalledWith(expect.any(String), providerId(), {}),
    );
  });

  it('ignores late Save validation when the selected source changes', async () => {
    const { services, history, user, firstId, secondId, currency } = await openSelected();
    const original = services.ops.claims.readiness.bind(services.ops.claims);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const readiness = vi
      .spyOn(services.ops.claims, 'readiness')
      .mockImplementation(async (tenant, id) => {
        if (id === firstId) await gate;
        return original(tenant, id);
      });
    const create = vi.spyOn(services.ops.billing, 'createInvoice');

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(readiness).toHaveBeenCalledWith(expect.any(String), firstId));
    await act(async () =>
      history.push(`/billing/invoices/new?currency=${currency}&claims=${secondId}`),
    );
    await act(async () => release());
    await screen.findByTestId('selected-claims');
    expect(create).not.toHaveBeenCalled();
    expect(history.location.search).toContain(secondId);
  });

  it('starts a fresh fiscal header when the selected source changes on the same route', async () => {
    const { history, secondId, currency } = await openSelected();
    await act(async () =>
      history.push(`/billing/invoices/new?currency=${currency}&claims=${secondId}`),
    );
    await screen.findByTestId('selected-claims');
    const header = screen.getByTestId('invoice-header');
    expect(header.querySelector('[name="invoiceNumber"]')).toHaveValue('');
    expect(header.querySelector('[name="lineExtensionAmount"]')).toHaveValue('');
    expect(header.querySelector('[name="payableAmount"]')).toHaveValue('');
    expect(header.querySelector('[name="domainCode"]')).toHaveValue('');
    expect(header.querySelector('[name="payerChoice"]')).toHaveValue('');
    expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
  });

  it('locks the fiscal header and freezes its exact strings while create is pending', async () => {
    const { services, user, header, firstId, currency } = await openSelected();
    const original = services.ops.billing.createInvoice.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const create = vi
      .spyOn(services.ops.billing, 'createInvoice')
      .mockImplementation(async (...args) => {
        await gate;
        return original(...args);
      });

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(within(header).getByDisplayValue('PREP-REVIEW-1')).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Kaydet' })).toBeDisabled();
    fireEvent.submit(header);
    expect(create).toHaveBeenCalledTimes(1);
    expect(create.mock.calls[0]![1]).toMatchObject({
      invoiceNumber: 'PREP-REVIEW-1',
      lineExtensionAmount: '81.23',
      taxAmount: '0',
      payableAmount: '81.23',
      currencyCode: currency,
      providerOrganizationId: providerId(),
      payerOrganizationId: null,
    });
    await act(async () => release());
    expect(firstId).toBeDefined();
  });

  it('does not navigate from a late create response after leaving and returning', async () => {
    const { services, history, user, secondId, currency } = await openSelected();
    const original = services.ops.billing.createInvoice.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const create = vi
      .spyOn(services.ops.billing, 'createInvoice')
      .mockImplementation(async (...args) => {
        await gate;
        return original(...args);
      });

    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    await act(async () => history.push('/billing'));
    await act(async () =>
      history.push(`/billing/invoices/new?currency=${currency}&claims=${secondId}`),
    );
    await screen.findByTestId('selected-claims');
    await act(async () => release());
    await waitFor(() =>
      expect(api.world.invoices.some((row) => row.invoiceNumber === 'PREP-REVIEW-1')).toBe(true),
    );
    expect(history.location.pathname).toBe('/billing/invoices/new');
    expect(history.location.search).toContain(secondId);
    expect(
      screen.getByTestId('invoice-header').querySelector('[name="invoiceNumber"]'),
    ).toHaveValue('');
  });
});
