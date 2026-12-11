// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { formatMoney, initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const password = 'demo parola 2026 kapsora';
beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function mount(permissions?: string[]) {
  if (permissions) {
    api.world.accounts.find(
      (account) => account.username === 'financial.reviewer',
    )!.memberships[0]!.permissions = permissions;
  }
  const batch = api.world.batches.find((row) => row.status === 'UNDER_REVIEW')!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/billing/batches/${batch.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), password);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('review-table');
  return { batch, services, history, user };
}

async function openPending(user: ReturnType<typeof userEvent.setup>) {
  const row = within(screen.getByTestId('review-table'))
    .getAllByTestId('review-row')
    .find((item) => within(item).queryByText('Karar bekliyor'))!;
  await user.click(within(row).getByRole('button', { name: 'Fatura kararı' }));
  return screen.findByTestId('decision-form');
}

describe('batch review lifecycle', () => {
  it('keeps list status selection in the URL', async () => {
    const { history, user } = await mount();
    await act(async () => history.push('/billing/batches'));
    await screen.findByTestId('batch-table');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Durum' }), 'UNDER_REVIEW');
    await waitFor(() => expect(history.location.href).toContain('status=UNDER_REVIEW'));
    expect(screen.getByTestId('batch-list-guidance')).toHaveTextContent('Fatura kararı için');
    await user.click(screen.getByRole('button', { name: 'Tümü' }));
    await waitFor(() => expect(history.location.href).toBe('/billing/batches'));
  });

  it('keeps a dirty decision and optional note visible through invoice filtering', async () => {
    const { batch, services, user } = await mount();
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice');
    expect(screen.getByTestId('batch-workflow-guidance')).toHaveTextContent('karar bekliyor');
    await user.click(screen.getByTestId('next-invoice'));
    const form = await screen.findByTestId('decision-form');
    const pendingInvoice = api.world.batchInvoices.find(
      (item) => item.batchId === batch.id && !item.decision,
    )!;
    const number = api.world.invoices.find(
      (item) => item.id === pendingInvoice.invoiceId,
    )!.invoiceNumber;
    expect(within(form).getByTestId('deciding-for')).toHaveTextContent(number);
    expect(within(form).getByLabelText(/^Fatura kararı/)).toHaveValue('');
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'APPROVE');
    await user.click(within(form).getByTestId('optional-note-toggle'));
    await user.type(within(form).getByLabelText(/^Açıklama/), 'İncelendi');
    await user.click(within(form).getByTestId('optional-note-toggle'));
    await user.type(screen.getByTestId('invoice-search'), 'no-such-invoice');
    expect(screen.getByTestId('invoice-no-results')).toBeInTheDocument();
    expect(screen.getByTestId('decision-form')).toBe(form);
    await user.click(screen.getByTestId('pending-filter'));
    expect(screen.getByTestId('decision-form')).toBe(form);
    expect(write).not.toHaveBeenCalled();
    await user.click(within(form).getByTestId('optional-note-toggle'));
    expect(within(form).getByLabelText(/^Açıklama/)).toHaveValue('İncelendi');
    await user.click(screen.getByRole('button', { name: 'Fatura filtrelerini temizle' }));
    const total = api.world.batchInvoices.filter((item) => item.batchId === batch.id).length;
    expect(screen.getByTestId('invoice-filter-count')).toHaveTextContent(
      `${total} faturadan ${total}`,
    );
    await user.click(within(form).getByTestId('save-decision'));
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByTestId('decision-form')).toBeNull());
    expect(screen.getByTestId('batch-workflow-guidance')).toHaveTextContent(
      'Fatura kararları tamamlandı',
    );
    expect(screen.getByTestId('decide-batch')).toBeInTheDocument();
    expect(screen.getByText('Karar kaydedildi.', { selector: 'p[role="status"]' })).toHaveFocus();
  });

  it('identifies the header payer and keeps unnamed grouping distinct', async () => {
    const batch = api.world.batches.find((row) => row.status === 'UNDER_REVIEW')!;
    const payer = api.world.relationships.find(
      (row) => row.tenantId === batch.tenantId && row.relationshipRole === 'SPONSOR',
    )!;
    const name = api.world.organizations.get(payer.organizationId)!.displayName;
    batch.payerOrganizationId = payer.id;
    await mount();
    expect(screen.getByTestId('batch-payer')).toHaveTextContent(name);
    expect(screen.getByTestId('batch-payer')).not.toHaveTextContent('adı belirtilmemiş');
  });

  it('shows an unnamed header as an explicit grouping choice', async () => {
    const batch = api.world.batches.find((row) => row.status === 'UNDER_REVIEW')!;
    batch.payerOrganizationId = null;
    await mount();
    expect(screen.getByTestId('batch-payer')).toHaveTextContent('adı belirtilmemiş ödeyen');
  });

  it('shows the server’s cut beside an invoice approved below what was sent', async () => {
    const { batch } = await mount();
    const cut = api.world.batchInvoices.find(
      (item) => item.batchId === batch.id && item.decision === 'CUT',
    )!;
    const number = api.world.invoices.find((item) => item.id === cut.invoiceId)!.invoiceNumber;
    const cents = (text: string) => {
      const [whole, fraction = ''] = text.split('.');
      return BigInt(whole!) * 100n + BigInt((fraction + '00').slice(0, 2));
    };
    const difference = cents(cut.submittedAmount) - cents(cut.approvedAmount!);
    const expected = formatMoney(
      `${difference / 100n}.${String(difference % 100n).padStart(2, '0')}`,
      'TRY',
    );
    const row = within(screen.getByTestId('review-table'))
      .getAllByTestId('review-row')
      .find((item) => item.textContent?.includes(number))!;
    expect(within(row).getByTestId('row-cut')).toHaveTextContent(expected);
    // An unanswered invoice has no cut yet: a dash, never a zero.
    const pending = within(screen.getByTestId('review-table'))
      .getAllByTestId('review-row')
      .find((item) => within(item).queryByText('Karar bekliyor'))!;
    expect(within(pending).queryByText(formatMoney('0', 'TRY'))).toBeNull();
  });

  it('starts unanswered decisions blank and preserves the exact cut amount', async () => {
    const { services, user } = await mount();
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice');
    const form = await openPending(user);
    expect(within(form).getByLabelText(/^Fatura kararı/)).toHaveValue('');
    expect(within(form).getByTestId('save-decision')).toBeDisabled();
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'CUT');
    await user.type(within(form).getByLabelText(/^Onaylanan tutar/), '0.000001');
    await user.selectOptions(within(form).getByLabelText(/^Gerekçe/), 'TARIFF_EXCEEDED');
    await user.click(within(form).getByTestId('save-decision'));
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
    expect(write.mock.calls[0]![4]).toMatchObject({
      decision: 'CUT',
      approvedAmount: '0.000001',
      reasonCode: 'TARIFF_EXCEEDED',
    });
  });

  it('keeps a dirty draft when a new ETag arrives and requires discard before saving', async () => {
    const { batch, services, user } = await mount();
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice');
    const form = await openPending(user);
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'CUT');
    await user.type(within(form).getByLabelText(/^Onaylanan tutar/), '123.123456');
    batch.rowVersion += 1;
    await act(async () => {
      await services.queryClient.invalidateQueries({
        queryKey: ['billing', batch.tenantId, 'batch', batch.id],
      });
    });
    expect(await screen.findByTestId('decision-outdated')).toBeInTheDocument();
    expect(within(form).getByLabelText(/^Onaylanan tutar/)).toHaveValue('123.123456');
    expect(within(form).getByTestId('save-decision')).toBeDisabled();
    expect(write).not.toHaveBeenCalled();
    await user.click(within(form).getByRole('button', { name: 'Taslağı sil ve yeniden yükle' }));
    expect(screen.queryByTestId('decision-outdated')).toBeNull();
    expect(within(form).getByLabelText(/^Fatura kararı/)).toHaveValue('');
  });

  it('adopts the latest saved fields when an untouched editor is refreshed', async () => {
    const { batch, services, user } = await mount();
    const row = within(screen.getByTestId('review-table'))
      .getAllByTestId('review-row')
      .find((item) => within(item).getByTestId('row-decision').textContent === 'Kesinti')!;
    await user.click(within(row).getByRole('button', { name: 'Fatura kararı' }));
    const form = await screen.findByTestId('decision-form');
    const cut = api.world.batchInvoices.find(
      (item) => item.batchId === batch.id && item.decision === 'CUT',
    )!;
    cut.reasonText = 'Updated by another reviewer';
    batch.rowVersion += 1;
    await act(async () => {
      await services.queryClient.invalidateQueries({
        queryKey: ['billing', batch.tenantId, 'batch', batch.id],
      });
    });
    await waitFor(() =>
      expect(within(form).getByLabelText(/^Açıklama/)).toHaveValue('Updated by another reviewer'),
    );
    expect(screen.queryByTestId('decision-outdated')).toBeNull();
  });

  it('serializes duplicate save attempts and keeps finalization closed during an editor', async () => {
    const { services, user } = await mount();
    const original = services.ops.billing.reviewBatchInvoice.bind(services.ops.billing);
    let release: (() => Promise<void>) | undefined;
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice').mockImplementationOnce(
      (...args) =>
        new Promise((resolve, reject) => {
          release = async () => {
            try {
              resolve(await original(...args));
            } catch (error) {
              reject(error);
            }
          };
        }),
    );
    const form = await openPending(user);
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'APPROVE');
    fireEvent.submit(form);
    fireEvent.submit(form);
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
    expect(within(form).getByTestId('save-decision')).toBeDisabled();
    expect(screen.queryByTestId('decide-batch')).toBeNull();
    await act(async () => {
      await release?.();
    });
    await waitFor(() => expect(screen.queryByTestId('decision-form')).toBeNull());
  });

  it('does not close a new batch editor when an old review resolves late', async () => {
    const { services, history, user } = await mount();
    const original = services.ops.billing.reviewBatchInvoice.bind(services.ops.billing);
    let release: (() => Promise<void>) | undefined;
    vi.spyOn(services.ops.billing, 'reviewBatchInvoice').mockImplementationOnce(
      (...args) =>
        new Promise((resolve, reject) => {
          release = async () => {
            try {
              resolve(await original(...args));
            } catch (error) {
              reject(error);
            }
          };
        }),
    );
    const oldForm = await openPending(user);
    await user.selectOptions(within(oldForm).getByLabelText(/^Fatura kararı/), 'APPROVE');
    fireEvent.submit(oldForm);
    await waitFor(() => expect(release).toBeDefined());
    const next = api.world.batches.find((item) => item.status === 'SUBMITTED')!;
    await act(async () => history.push(`/billing/batches/${next.id}`));
    const rows = within(await screen.findByTestId('review-table')).getAllByTestId('review-row');
    await user.click(within(rows[0]!).getByRole('button', { name: 'Fatura kararı' }));
    const newForm = await screen.findByTestId('decision-form');
    expect(newForm).not.toBe(oldForm);
    await act(async () => {
      await release?.();
    });
    expect(screen.getByTestId('decision-form')).toBe(newForm);
  });

  it('can review without claim.read and never links clinical claims', async () => {
    const { services, user } = await mount(['invoice.read', 'batch.review']);
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice');
    const form = await openPending(user);
    const claims = await within(form).findByTestId('invoice-claims');
    expect(within(claims).queryByRole('link')).toBeNull();
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'APPROVE');
    await user.click(within(form).getByTestId('save-decision'));
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByTestId('decision-form')).toBeNull());
  });

  it('closes a clean editor before finalization and blocks review when permission is lost', async () => {
    const { services, user } = await mount();
    const form = await openPending(user);
    services.store.setState((state) => ({
      activeTenant: { ...state.activeTenant!, permissions: ['invoice.read'] },
    }));
    await waitFor(() => expect(screen.queryByTestId('decision-form')).toBeNull());
    expect(services.store.getState().activeTenant?.permissions).not.toContain('batch.review');
    expect(form.isConnected).toBe(false);
  });

  it('discards the draft and cached review projection when organization scope changes', async () => {
    const { services, user } = await mount();
    const write = vi.spyOn(services.ops.billing, 'reviewBatchInvoice');
    const form = await openPending(user);
    await user.selectOptions(within(form).getByLabelText(/^Fatura kararı/), 'CUT');
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        scopes: [{ type: 'ORGANIZATION', id: 'different-organization' }],
      },
    }));
    await waitFor(() => expect(screen.queryByTestId('decision-form')).toBeNull());
    expect(screen.queryByTestId('review-table')).toBeNull();
    expect(write).not.toHaveBeenCalled();
  });

  it('hides the old batch list while a changed scope is being read', async () => {
    const { services, history } = await mount();
    await act(async () => history.push('/billing/batches'));
    expect(await screen.findByTestId('batch-table')).toBeInTheDocument();
    const original = services.ops.billing.listBatches.bind(services.ops.billing);
    let release: (() => Promise<void>) | undefined;
    const read = vi.spyOn(services.ops.billing, 'listBatches').mockImplementationOnce(
      (...args) =>
        new Promise((resolve, reject) => {
          release = async () => {
            try {
              resolve(await original(...args));
            } catch (error) {
              reject(error);
            }
          };
        }),
    );
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        scopes: [{ type: 'ORGANIZATION', id: 'different-organization' }],
      },
    }));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    expect(screen.queryByTestId('batch-table')).toBeNull();
    await act(async () => {
      await release?.();
    });
  });

  it('shows a totals error with a retry that restores the server totals', async () => {
    const { batch, services, user } = await mount();
    const original = services.ops.billing.getBatchSummary.bind(services.ops.billing);
    const summary = vi
      .spyOn(services.ops.billing, 'getBatchSummary')
      .mockRejectedValueOnce(new Error('totals unavailable'))
      .mockRejectedValueOnce(new Error('totals unavailable'));
    await act(async () => {
      await services.queryClient.invalidateQueries({
        queryKey: ['billing', batch.tenantId, 'batch-summary', batch.id],
      });
    });
    const retry = await screen.findByRole('button', { name: 'Toplamları yeniden dene' });
    expect(screen.queryByTestId('batch-totals')).toBeNull();
    summary.mockImplementation(original);
    await user.click(retry);
    expect(await screen.findByTestId('batch-totals')).toBeInTheDocument();
  });
});
