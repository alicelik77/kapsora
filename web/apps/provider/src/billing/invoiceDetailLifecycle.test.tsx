// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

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

function drafts() {
  const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
  const providerId = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id!;
  const rows = api.world.invoices.filter(
    (row) => row.status === 'DRAFT' && row.providerOrganizationId === providerId,
  );
  expect(rows.length).toBeGreaterThanOrEqual(2);
  return [rows[0]!, rows[1]!] as const;
}

async function open(path: string) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıc. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('invoice-header');
  const tenantId = services.store.getState().activeTenant!.tenant.id;
  return { services, history, user, tenantId };
}

function headerInput(name: string): HTMLInputElement {
  return screen.getByTestId('invoice-header').querySelector(`[name="${name}"]`)!;
}

function allocationInput(reference: string): HTMLInputElement {
  return screen.getByRole('textbox', { name: `Dağıtılan ${reference}` }) as HTMLInputElement;
}

describe('invoice detail edit lifecycle', () => {
  it('clears a named draft payer with explicit null and preserves the captured ETag', async () => {
    const [draft] = drafts();
    const named = api.world.contracts[0]!.payerOrganizationId;
    draft.payerOrganizationId = named;
    const { services, user } = await open(`/billing/invoices/${draft.id}`);
    expect(headerInput('payerChoice')).toHaveValue(named);
    const original = await services.ops.billing.getInvoice(
      services.store.getState().activeTenant!.tenant.id,
      draft.id,
    );
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    fireEvent.change(headerInput('payerChoice'), { target: { value: '__tenant__' } });
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
    expect(patch.mock.calls[0]![2]).toBe(original.etag);
    expect(patch.mock.calls[0]![3].payerOrganizationId).toBeNull();
    await waitFor(() => expect(draft.payerOrganizationId).toBeNull());
    expect(headerInput('payerChoice')).toHaveValue('__tenant__');
  });

  it('sets a named draft payer and renders the persisted header identity', async () => {
    const [draft] = drafts();
    draft.payerOrganizationId = null;
    const { services, user, tenantId } = await open(`/billing/invoices/${draft.id}`);
    const named = (
      await services.ops.billing.listInvoicePayerOptions(tenantId, draft.providerOrganizationId)
    ).items[0]!;
    await waitFor(() =>
      expect(
        headerInput('payerChoice').querySelector(`option[value="${named.id}"]`),
      ).not.toBeNull(),
    );
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    fireEvent.change(headerInput('payerChoice'), { target: { value: named.id } });
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
    expect(patch.mock.calls[0]![3].payerOrganizationId).toBe(named.id);
    await waitFor(() => expect(draft.payerOrganizationId).toBe(named.id));
    expect(screen.getAllByText(new RegExp(named.displayName)).length).toBeGreaterThan(0);
  });

  it('blocks a draft named payer removed by fresh lookup before PATCH', async () => {
    const [draft] = drafts();
    draft.payerOrganizationId = null;
    const { services, user, tenantId } = await open(`/billing/invoices/${draft.id}`);
    const named = (
      await services.ops.billing.listInvoicePayerOptions(tenantId, draft.providerOrganizationId)
    ).items[0]!;
    await waitFor(() =>
      expect(
        headerInput('payerChoice').querySelector(`option[value="${named.id}"]`),
      ).not.toBeNull(),
    );
    fireEvent.change(headerInput('payerChoice'), { target: { value: named.id } });
    vi.spyOn(services.ops.billing, 'listInvoicePayerOptions').mockResolvedValue({ items: [] });
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await screen.findByText(/artık yok/i);
    expect(patch).not.toHaveBeenCalled();
  });

  it('keeps an unchanged persisted same-tenant payer while editing another header field', async () => {
    const [draft] = drafts();
    const tenantId = draft.tenantId;
    const linked = new Set([
      ...api.world.contracts.map((row) => row.payerOrganizationId),
      ...api.world.programs.map((row) => row.payerOrganizationId),
      ...api.world.invoices
        .filter((row) => row.providerOrganizationId === draft.providerOrganizationId)
        .map((row) => row.payerOrganizationId),
    ]);
    const unlisted = api.world.relationships.find(
      (row) =>
        row.tenantId === tenantId && row.id !== draft.providerOrganizationId && !linked.has(row.id),
    )!;
    expect(unlisted).toBeDefined();
    draft.payerOrganizationId = unlisted.id;
    const { services, user } = await open(`/billing/invoices/${draft.id}`);
    expect(headerInput('payerChoice')).toHaveValue(unlisted.id);
    await waitFor(() =>
      expect(headerInput('payerChoice').querySelectorAll('option').length).toBeGreaterThan(3),
    );
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    fireEvent.change(headerInput('invoiceNumber'), { target: { value: 'UNLISTED-HEADER-EDIT' } });
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
    expect(patch.mock.calls[0]![3].payerOrganizationId).toBe(unlisted.id);
    expect(draft.payerOrganizationId).toBe(unlisted.id);
  });

  it.each(['not-a-uuid', '%20'])(
    'fails closed on a nonempty invalid detail claims source (%s)',
    async (raw) => {
      const [draft] = drafts();
      const { services } = await open(`/billing/invoices/${draft.id}?claims=${raw}`);
      const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
      const put = vi.spyOn(services.ops.billing, 'putInvoiceAllocations');
      const submit = vi.spyOn(services.ops.billing, 'submitInvoice');
      expect(screen.getByRole('alert')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Başlığı kaydet' })).toBeDisabled();
      expect(screen.queryByRole('button', { name: 'Dağıtımı kaydet' })).toBeNull();
      expect(screen.getByTestId('invoice-submit')).toBeDisabled();
      fireEvent.submit(screen.getByTestId('invoice-header'));
      fireEvent.click(screen.getByTestId('invoice-submit'));
      expect(patch).not.toHaveBeenCalled();
      expect(put).not.toHaveBeenCalled();
      expect(submit).not.toHaveBeenCalled();
    },
  );

  it('starts a fresh header and allocations when the invoice route changes', async () => {
    const [first, second] = drafts();
    const firstAllocation = api.world.invoiceAllocations.find((row) => row.invoiceId === first.id)!;
    const firstReference = api.world.claims.find(
      (row) => row.id === firstAllocation.claimId,
    )!.reference;
    const { history } = await open(`/billing/invoices/${first.id}`);
    fireEvent.change(headerInput('invoiceNumber'), { target: { value: 'UNSAVED-FIRST' } });
    fireEvent.change(allocationInput(firstReference), { target: { value: '123.456789' } });

    await act(async () => history.push(`/billing/invoices/${second.id}`));
    await waitFor(() => expect(headerInput('invoiceNumber')).toHaveValue(second.invoiceNumber));
    expect(screen.queryByDisplayValue('UNSAVED-FIRST')).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue('123.456789')).not.toBeInTheDocument();
    expect(screen.getByTestId('allocation-table')).not.toHaveTextContent(firstReference);
  });

  it('holds a dirty header against a refetched ETag until explicit reload', async () => {
    const [draft] = drafts();
    const { services, tenantId, user } = await open(`/billing/invoices/${draft.id}`);
    fireEvent.change(headerInput('invoiceNumber'), { target: { value: 'LOCAL-EDIT' } });
    draft.invoiceNumber = 'REMOTE-EDIT';
    draft.rowVersion += 1;
    await act(async () => {
      await services.queryClient.refetchQueries({
        queryKey: ['provider', tenantId, 'billing', 'invoice', draft.id],
      });
    });
    expect(headerInput('invoiceNumber')).toHaveValue('LOCAL-EDIT');
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    expect(patch).not.toHaveBeenCalled();
    await user.click(screen.getByTestId('invoice-reload'));
    await waitFor(() => expect(headerInput('invoiceNumber')).toHaveValue('REMOTE-EDIT'));
  });

  it('locks both editors and freezes exact allocation strings during a pending PUT', async () => {
    const [draft] = drafts();
    const allocation = api.world.invoiceAllocations.find((row) => row.invoiceId === draft.id)!;
    const reference = api.world.claims.find((row) => row.id === allocation.claimId)!.reference;
    const { services, user } = await open(`/billing/invoices/${draft.id}`);
    const exact = '123.45678901234567890123456789';
    fireEvent.change(allocationInput(reference), { target: { value: exact } });
    const original = services.ops.billing.putInvoiceAllocations.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const put = vi
      .spyOn(services.ops.billing, 'putInvoiceAllocations')
      .mockImplementation(async (...args) => {
        await gate;
        return original(...args);
      });
    await user.click(screen.getByRole('button', { name: 'Dağıtımı kaydet' }));
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![3].allocations).toContainEqual({
      claimId: allocation.claimId,
      allocatedAmount: exact,
    });
    expect(allocationInput(reference)).toBeDisabled();
    expect(headerInput('invoiceNumber')).toBeDisabled();
    expect(screen.getByTestId('invoice-submit')).toBeDisabled();
    await user.click(screen.getByRole('button', { name: 'Dağıtımı kaydet' }));
    expect(put).toHaveBeenCalledTimes(1);
    await act(async () => release());
  });

  it('keeps every persisted allocation string in a PUT when there are more than three rows', async () => {
    const [draft] = drafts();
    const existing = api.world.invoiceAllocations.find((row) => row.invoiceId === draft.id)!;
    const extraClaims = api.world.claims
      .filter(
        (claim) =>
          claim.providerOrganizationId === draft.providerOrganizationId &&
          claim.id !== existing.claimId,
      )
      .slice(0, 4);
    expect(extraClaims).toHaveLength(4);
    for (const [index, claim] of extraClaims.entries()) {
      api.world.invoiceAllocations.push({
        ...existing,
        id: api.world.nextId(),
        claimId: claim.id,
        allocatedAmount: `${index + 1}.123456`,
      });
    }
    const { services, user } = await open(`/billing/invoices/${draft.id}`);
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const all = (await services.ops.billing.getInvoice(tenantId, draft.id)).data.allocations.map(
      (row) => ({ claimId: row.claimId, allocatedAmount: row.allocatedAmount }),
    );
    expect(all.slice(1).map((row) => row.allocatedAmount)).toEqual(
      extraClaims.map((_, index) => `${index + 1}.123456`),
    );
    expect(
      within(screen.getByTestId('allocation-table')).getAllByTestId('allocation-row').length,
    ).toBeGreaterThan(3);
    const put = vi.spyOn(services.ops.billing, 'putInvoiceAllocations');
    await user.click(screen.getByRole('button', { name: 'Dağıtımı kaydet' }));
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![3].allocations).toEqual(all);
  });

  it('does not PUT after candidate validation finishes on a different invoice route', async () => {
    const [first, second] = drafts();
    const { services, history, user, tenantId } = await open(`/billing/invoices/${first.id}`);
    const earnings = await services.ops.billing.earnings(
      tenantId,
      first.providerOrganizationId,
      {},
    );
    const allocated = new Set(api.world.invoiceAllocations.map((row) => row.claimId));
    const candidateId = earnings.currencies
      .flatMap((row) => row.invoiceableClaimIds)
      .find((id) => !allocated.has(id))!;
    expect(candidateId).toBeDefined();
    const candidate = api.world.claims.find((row) => row.id === candidateId)!;
    await act(async () => history.push(`/billing/invoices/${first.id}?claims=${candidateId}`));
    await screen.findByTestId('invoice-header');
    await waitFor(() => expect(allocationInput(candidate.reference)).toBeInTheDocument());
    fireEvent.change(allocationInput(candidate.reference), { target: { value: '1.23' } });
    const original = services.ops.claims.get.bind(services.ops.claims);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const getClaim = vi.spyOn(services.ops.claims, 'get').mockImplementation(async (...args) => {
      if (args[1] === candidateId) await gate;
      return original(...args);
    });
    const readiness = vi.spyOn(services.ops.claims, 'readiness');
    const put = vi.spyOn(services.ops.billing, 'putInvoiceAllocations');

    await user.click(screen.getByRole('button', { name: 'Dağıtımı kaydet' }));
    await waitFor(() => expect(getClaim).toHaveBeenCalledWith(tenantId, candidateId));
    expect(put).not.toHaveBeenCalled();
    await act(async () => history.push(`/billing/invoices/${second.id}`));
    await waitFor(() => expect(headerInput('invoiceNumber')).toHaveValue(second.invoiceNumber));
    await act(async () => release());
    expect(readiness).not.toHaveBeenCalledWith(tenantId, candidateId);
    expect(put).not.toHaveBeenCalled();
    expect(history.location.pathname).toBe(`/billing/invoices/${second.id}`);
  });

  it('blocks Submit while a selected new claim is pending and after verification fails', async () => {
    const [draft] = drafts();
    const { services, history, tenantId } = await open(`/billing/invoices/${draft.id}`);
    const earnings = await services.ops.billing.earnings(
      tenantId,
      draft.providerOrganizationId,
      {},
    );
    const allocated = new Set(api.world.invoiceAllocations.map((row) => row.claimId));
    const candidateId = earnings.currencies
      .flatMap((row) => row.invoiceableClaimIds)
      .find((id) => !allocated.has(id))!;
    expect(candidateId).toBeDefined();
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const originalReadiness = services.ops.claims.readiness.bind(services.ops.claims);
    const readiness = vi
      .spyOn(services.ops.claims, 'readiness')
      .mockImplementation(async (...args) => {
        if (args[1] === candidateId) {
          await gate;
          throw new Error('Readiness unavailable');
        }
        return originalReadiness(...args);
      });
    const submit = vi.spyOn(services.ops.billing, 'submitInvoice');
    await act(async () => history.push(`/billing/invoices/${draft.id}?claims=${candidateId}`));
    await waitFor(() => expect(readiness).toHaveBeenCalledWith(tenantId, candidateId));
    expect(screen.getByTestId('invoice-submit')).toBeDisabled();
    fireEvent.click(screen.getByTestId('invoice-submit'));
    expect(submit).not.toHaveBeenCalled();
    await act(async () => release());
    await waitFor(() => expect(screen.getAllByRole('alert').length).toBeGreaterThan(0));
    expect(screen.getByTestId('invoice-submit')).toBeDisabled();
    expect(submit).not.toHaveBeenCalled();
  });

  it('blocks Submit while the header is dirty, then submits with the saved ETag', async () => {
    const [draft] = drafts();
    const { services, user } = await open(`/billing/invoices/${draft.id}`);
    const patch = vi.spyOn(services.ops.billing, 'patchInvoiceDraft');
    const submit = vi.spyOn(services.ops.billing, 'submitInvoice');
    fireEvent.change(headerInput('invoiceNumber'), { target: { value: 'SAVED-BEFORE-SUBMIT' } });
    expect(screen.getByTestId('invoice-submit')).toBeDisabled();
    fireEvent.click(screen.getByTestId('invoice-submit'));
    expect(submit).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
    const saved = await patch.mock.results[0]!.value;
    await waitFor(() => expect(screen.getByTestId('invoice-submit')).toBeEnabled());
    await user.click(screen.getByTestId('invoice-submit'));
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1));
    expect(submit.mock.calls[0]![2]).toBe(saved.etag);
  });

  it('does not replace a newer refetch with an older delayed Save response', async () => {
    const [draft] = drafts();
    const { services, user, tenantId } = await open(`/billing/invoices/${draft.id}`);
    const original = services.ops.billing.patchInvoiceDraft.bind(services.ops.billing);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const patch = vi
      .spyOn(services.ops.billing, 'patchInvoiceDraft')
      .mockImplementation(async (...args) => {
        const saved = await original(...args);
        await gate;
        return saved;
      });
    fireEvent.change(headerInput('invoiceNumber'), { target: { value: 'OLDER-SAVE' } });
    await user.click(screen.getByRole('button', { name: 'Başlığı kaydet' }));
    await waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(draft.invoiceNumber).toBe('OLDER-SAVE'));
    draft.invoiceNumber = 'NEWER-REMOTE';
    draft.rowVersion += 1;
    await act(async () => {
      await services.queryClient.refetchQueries({
        queryKey: ['provider', tenantId, 'billing', 'invoice', draft.id],
      });
    });
    await act(async () => release());
    const cached = services.queryClient.getQueryData<{ data: { invoiceNumber: string } }>([
      'provider',
      tenantId,
      'billing',
      'invoice',
      draft.id,
    ]);
    expect(cached?.data.invoiceNumber).toBe('NEWER-REMOTE');
    await user.click(screen.getByTestId('invoice-reload'));
    expect(headerInput('invoiceNumber')).toHaveValue('NEWER-REMOTE');
  });
});
