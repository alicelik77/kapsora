import { ApiError } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { formatMoney, initI18n, localToday } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { createServices } from './services';

/**
 * The provider's billing desk against the mock world, as billing.a: the earnings the
 * invoice is checked against, the invoice with the server's allocation difference beside its
 * total and the refusal when they differ, the returned invoice's correction, and the icmal
 * built from submitted invoices and sent.
 */
const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const BASE = 'http://mock.test';
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

function mount(path: string) {
  const services = createServices({ baseUrl: BASE });
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  return { services, history };
}

async function login(username = 'billing.a') {
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return user;
}

function providerId(): string {
  const account = api.world.accounts.find((a) => a.username === 'billing.a')!;
  return account.memberships[0]!.scopes!.find((s) => s.type === 'ORGANIZATION')!.id!;
}

describe('earnings', () => {
  it('shows the invoiceable figure the server computed and opens a new invoice on it', async () => {
    const { services } = mount('/billing');
    await login();
    fireEvent.change(await screen.findByLabelText(/^Başlangıç/), {
      target: { value: '2026-01-01' },
    });
    const card = await screen.findByTestId('earnings-currency');
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const earnings = await services.ops.billing.earnings(tenantId, providerId(), {
      from: '2026-01-01',
      to: localToday(),
    });
    const currency = earnings.currencies.find((c) => c.currencyCode === 'TRY')!;
    expect(within(card).getByTestId('invoiceable-total')).toHaveTextContent(
      formatMoney(currency.invoiceableTotal, 'TRY'),
    );
    expect(within(card).getByRole('button', { name: 'Yeni fatura' })).toBeInTheDocument();
  });

  it('carries one selected claim through billing using unfiltered invoiceable membership', async () => {
    const { services, history } = mount('/billing');
    const user = await login();
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const unfiltered = await services.ops.billing.earnings(tenantId, providerId(), {});
    const [claimId, nextClaimId] = unfiltered.currencies.flatMap((row) => row.invoiceableClaimIds);
    expect(claimId).toBeDefined();
    expect(nextClaimId).toBeDefined();
    const before = api.world.invoices.length;

    await act(async () => history.push(`/claims/${claimId}`));
    await user.click(await screen.findByRole('link', { name: 'Hakediş ve faturalama' }));
    expect(await screen.findByTestId('selected-claim-context')).toBeInTheDocument();
    fireEvent.change(document.querySelector('[name="from"]')!, {
      target: { value: '2100-01-01' },
    });
    fireEvent.change(document.querySelector('[name="to"]')!, {
      target: { value: '2100-12-31' },
    });
    expect(
      await screen.findByRole('button', { name: 'Bu hasar için fatura hazırla' }),
    ).toBeInTheDocument();
    await act(async () => history.push(`/billing?claimId=${nextClaimId}`));
    await waitFor(() =>
      expect(
        within(screen.getByTestId('selected-claim-context')).getByText(
          api.world.claims.find((row) => row.id === nextClaimId)!.reference,
        ),
      ).toBeInTheDocument(),
    );
    await user.click(await screen.findByRole('button', { name: 'Bu hasar için fatura hazırla' }));
    expect(await screen.findByTestId('invoice-header')).toBeInTheDocument();
    expect(history.location.search).toContain(`claims=${nextClaimId}`);
    expect(history.location.search).not.toContain(claimId!);
    expect(history.location.search).not.toContain(',');
    expect(api.world.invoices).toHaveLength(before);
  });

  it('hides a cached ready verdict when refresh fails and recovers on retry', async () => {
    const claim = api.world.claims.find((row) => row.status === 'APPROVED')!;
    const { services } = mount(`/claims/${claim.id}`);
    const read = services.ops.claims.readiness.bind(services.ops.claims);
    const readiness = vi.spyOn(services.ops.claims, 'readiness').mockImplementation(read);
    const user = await login();
    expect(await screen.findByTestId('readiness-verdict')).toBeInTheDocument();

    readiness.mockRejectedValueOnce(new Error('Readiness unavailable'));
    await user.click(screen.getByRole('button', { name: 'Hazırlığı yenile' }));
    await waitFor(() => expect(screen.queryByTestId('readiness-verdict')).toBeNull());
    await user.click(await screen.findByRole('button', { name: 'Yeniden dene' }));
    expect(await screen.findByTestId('readiness-verdict')).toBeInTheDocument();
  });

  it('rechecks cached selected membership on revisit before offering invoice preparation', async () => {
    const { services, history } = mount('/billing');
    const user = await login();
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const original = services.ops.billing.earnings.bind(services.ops.billing);
    const unfiltered = await original(tenantId, providerId(), {});
    const claimId = unfiltered.currencies.flatMap((row) => row.invoiceableClaimIds)[0]!;
    expect(claimId).toBeDefined();

    await act(async () => history.push(`/billing?claimId=${claimId}`));
    expect(
      await screen.findByRole('button', { name: 'Bu hasar için fatura hazırla' }),
    ).toBeInTheDocument();
    await act(async () => history.push(`/claims/${claimId}`));
    const reread = vi
      .spyOn(services.ops.billing, 'earnings')
      .mockImplementation(async (tenant, provider, query) => {
        const result = await original(tenant, provider, query);
        return Object.keys(query ?? {}).length === 0
          ? {
              ...result,
              currencies: result.currencies.map((row) => ({
                ...row,
                invoiceableClaimIds: row.invoiceableClaimIds.filter((id) => id !== claimId),
              })),
            }
          : result;
      });
    await user.click(await screen.findByRole('link', { name: 'Hakediş ve faturalama' }));
    await waitFor(() =>
      expect(reread.mock.calls.some(([, , query]) => Object.keys(query ?? {}).length === 0)).toBe(
        true,
      ),
    );
    expect(await screen.findByTestId('selected-claim-unavailable')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Bu hasar için fatura hazırla' })).toBeNull();
  });

  it('does not offer selected invoice preparation without invoice.read', async () => {
    const billing = api.world.accounts.find((row) => row.username === 'billing.a')!;
    billing.memberships[0]!.permissions = ['claim.read', 'invoice.manage'];
    const { services, history } = mount('/billing');
    await login();
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const unfiltered = await services.ops.billing.earnings(tenantId, providerId(), {});
    const claimId = unfiltered.currencies.flatMap((row) => row.invoiceableClaimIds)[0]!;
    expect(claimId).toBeDefined();

    await act(async () => history.push(`/billing?claimId=${claimId}`));
    expect(await screen.findByTestId('selected-claim-context')).toBeInTheDocument();
    await waitFor(() =>
      expect(
        services.queryClient.getQueryState([
          'provider',
          tenantId,
          'billing',
          'earnings',
          providerId(),
          {},
          claimId,
        ])?.status,
      ).toBe('success'),
    );
    expect(screen.queryByRole('button', { name: 'Bu hasar için fatura hazırla' })).toBeNull();
  });
});

describe('the invoice', () => {
  it.each(['HEALTH', 'ACCOMMODATION'])(
    'requires and stores the chosen %s domain on a new invoice',
    async (domainCode) => {
      mount('/billing/invoices/new?currency=TRY');
      const user = await login();
      const header = await screen.findByTestId('invoice-header');
      expect(within(header).getByText('Hizmet alanı seçin')).toBeInTheDocument();
      const field = (name: string) => header.querySelector(`[name="${name}"]`)!;
      fireEvent.change(field('invoiceNumber'), { target: { value: `PC05-${domainCode}` } });
      fireEvent.change(field('lineExtensionAmount'), { target: { value: '100' } });
      fireEvent.change(field('taxAmount'), { target: { value: '0' } });
      fireEvent.change(field('payableAmount'), { target: { value: '100' } });
      await user.selectOptions(field('payerChoice'), '__tenant__');
      const save = screen.getByRole('button', { name: 'Kaydet' });
      expect(save).toBeDisabled();
      const before = api.world.invoices.length;
      fireEvent.submit(header);
      expect(api.world.invoices).toHaveLength(before);
      await user.selectOptions(field('domainCode'), domainCode);
      await user.click(save);
      await waitFor(() => expect(api.world.invoices).toHaveLength(before + 1));
      expect(
        api.world.invoices.find((i) => i.invoiceNumber === `PC05-${domainCode}`)?.domainCode,
      ).toBe(domainCode);
      expect(await screen.findByTestId('invoice-status')).toHaveTextContent('Taslak');
    },
  );

  it('lets the provider repair an existing generic draft domain', async () => {
    const draft = api.world.invoices.find(
      (i) => i.status === 'DRAFT' && i.supersedesInvoiceId === null,
    )!;
    draft.domainCode = 'GENERIC';
    mount(`/billing/invoices/${draft.id}`);
    const user = await login();
    const header = await screen.findByTestId('invoice-header');
    const domain = header.querySelector('[name="domainCode"]')!;
    expect(domain).toHaveValue('GENERIC');
    await user.selectOptions(domain, 'HEALTH');
    await user.click(screen.getByRole('button', { name: 'Ba\u015fl\u0131\u011f\u0131 kaydet' }));
    await waitFor(() =>
      expect(api.world.invoices.find((i) => i.id === draft.id)?.domainCode).toBe('HEALTH'),
    );
  });

  it('preserves the accommodation domain when correcting a returned invoice', async () => {
    const returned = api.world.invoices.find(
      (i) => i.status === 'RETURNED' && !i.supersededByInvoiceId,
    )!;
    returned.domainCode = 'ACCOMMODATION';
    for (const invoice of api.world.invoices) {
      if (invoice.supersedesInvoiceId === returned.id) invoice.status = 'CANCELLED';
    }
    const beforeIds = new Set(api.world.invoices.map((i) => i.id));
    mount(`/billing/invoices/${returned.id}`);
    const user = await login();
    // A returned invoice is read, not edited: its header is a summary, not disabled inputs.
    const summary = await screen.findByTestId('invoice-header-summary');
    expect(within(summary).getByText('Konaklama')).toBeTruthy();
    expect(summary.querySelector('[name="domainCode"]')).toBeNull();
    await user.click(screen.getByTestId('invoice-correct'));
    await waitFor(() =>
      expect(
        api.world.invoices.find(
          (i) => i.supersedesInvoiceId === returned.id && !beforeIds.has(i.id),
        ),
      ).toBeDefined(),
    );
    expect(
      api.world.invoices.find((i) => i.supersedesInvoiceId === returned.id && !beforeIds.has(i.id))
        ?.domainCode,
    ).toBe('ACCOMMODATION');
  });

  it('hydrates invoice candidates in small batches and keeps earlier rows', async () => {
    const draft = api.world.invoices.find((invoice) => invoice.status === 'DRAFT')!;
    const { services, history } = mount('/billing');
    const user = await login();
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const available = await services.ops.billing.earnings(
      tenantId,
      draft.providerOrganizationId,
      {},
    );
    const candidateIds =
      available.currencies.find((bucket) => bucket.currencyCode === draft.currencyCode)
        ?.invoiceableClaimIds ?? [];
    expect(candidateIds.length).toBeGreaterThanOrEqual(3);
    const firstThree = candidateIds
      .slice(0, 3)
      .map((id) => api.world.claims.find((claim) => claim.id === id)!);
    const getClaim = vi.spyOn(services.ops.claims, 'get');
    const getReadiness = vi.spyOn(services.ops.claims, 'readiness');
    await act(async () =>
      history.push(
        `/billing/invoices/${draft.id}?claims=${firstThree.map((claim) => claim.id).join(',')}`,
      ),
    );
    await screen.findByText(firstThree[1]!.reference);
    await waitFor(() => {
      expect(getClaim).toHaveBeenCalledTimes(2);
      expect(getReadiness).toHaveBeenCalledTimes(2);
    });
    expect(getClaim.mock.calls.map((call) => call[1])).toEqual(
      firstThree.slice(0, 2).map((claim) => claim.id),
    );
    expect(getReadiness.mock.calls.map((call) => call[1])).toEqual(
      firstThree.slice(0, 2).map((claim) => claim.id),
    );
    await user.click(screen.getByTestId('allocation-show-more'));
    await screen.findByText(firstThree[2]!.reference);
    expect(screen.getByText(firstThree[0]!.reference)).toBeInTheDocument();
    expect(getClaim.mock.calls.map((call) => call[1])).toContain(firstThree[2]!.id);
    expect(getClaim).toHaveBeenCalledTimes(getReadiness.mock.calls.length);
    expect(getClaim.mock.calls.length).toBeLessThanOrEqual(5);
    const hydratedBeforeSave = getClaim.mock.calls.length;
    fireEvent.change(screen.getByLabelText(`Dağıtılan ${firstThree[0]!.reference}`), {
      target: { value: '1.25' },
    });
    await user.click(screen.getByRole('button', { name: 'Dağıtımı kaydet' }));
    await waitFor(() => expect(getClaim.mock.calls.length).toBeGreaterThan(hydratedBeforeSave));
  });

  it('shows every persisted allocation on a read-only invoice without claim hydration', async () => {
    const submitted = api.world.invoices.find((invoice) => invoice.status === 'SUBMITTED')!;
    const existing = api.world.invoiceAllocations.filter((row) => row.invoiceId === submitted.id);
    expect(existing).toHaveLength(2);
    const existingIds = new Set(existing.map((row) => row.claimId));
    const extraClaims = api.world.claims
      .filter(
        (claim) =>
          claim.providerOrganizationId === submitted.providerOrganizationId &&
          !existingIds.has(claim.id),
      )
      .slice(0, 2);
    expect(extraClaims).toHaveLength(2);
    for (const [index, claim] of extraClaims.entries()) {
      api.world.invoiceAllocations.push({
        ...existing[0]!,
        id: `00000000-0000-4000-8000-${String(index + 1).padStart(12, '0')}`,
        claimId: claim.id,
        allocatedAmount: '0',
      });
    }
    const { services } = mount(`/billing/invoices/${submitted.id}`);
    const getClaim = vi.spyOn(services.ops.claims, 'get');
    const getReadiness = vi.spyOn(services.ops.claims, 'readiness');
    await login();
    await waitFor(() => expect(screen.getAllByTestId('allocation-row')).toHaveLength(4));
    expect(getClaim).not.toHaveBeenCalled();
    expect(getReadiness).not.toHaveBeenCalled();
    expect(screen.queryByTestId('allocation-show-more')).not.toBeInTheDocument();
  });

  it('shows the allocation difference the server computed and is refused while it is not zero', async () => {
    const mismatch = api.world.invoices.find(
      (i) => i.status === 'DRAFT' && i.supersedesInvoiceId === null,
    )!;
    mount(`/billing/invoices/${mismatch.id}`);
    const user = await login();
    expect(await screen.findByTestId('invoice-status')).toHaveTextContent('Taslak');
    const totals = await screen.findByTestId('allocation-totals');
    expect(within(totals).getByTestId('allocation-difference').textContent).not.toBe(
      formatMoney('0', 'TRY'),
    );
    await user.click(screen.getByTestId('invoice-submit'));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByTestId('invoice-status')).toHaveTextContent('Taslak');
  });

  it('offers a correction on a returned invoice and shows the chain', async () => {
    const returned = api.world.invoices.find((i) => i.status === 'RETURNED')!;
    mount(`/billing/invoices/${returned.id}`);
    await login();
    expect(await screen.findByTestId('invoice-status')).toHaveTextContent('İade edildi');
    expect(screen.getByTestId('invoice-correct')).toBeInTheDocument();
    const chain = await screen.findByTestId('invoice-chain');
    expect(within(chain).getAllByRole('listitem').length).toBeGreaterThan(1);
  });

  it('tells the story of a cut invoice: sent, approved, the cut and its reason, no empty card', async () => {
    const member = api.world.batchInvoices.find((row) => row.decision === 'CUT')!;
    const invoice = api.world.invoices.find((row) => row.id === member.invoiceId)!;
    mount(`/billing/invoices/${invoice.id}`);
    await login();
    const card = await screen.findByTestId('invoice-decision');
    expect(within(card).getByTestId('invoice-decision-submitted')).toHaveTextContent(
      formatMoney(member.submittedAmount, invoice.currencyCode),
    );
    expect(within(card).getByTestId('invoice-decision-approved')).toHaveTextContent(
      formatMoney(member.approvedAmount!, invoice.currencyCode),
    );
    expect(within(card).getByTestId('invoice-decision-badge')).toHaveTextContent('Kesinti');
    // The cut is the server's cutAmount (submitted minus approved), printed as it came.
    const cents = (text: string) => {
      const [whole, fraction = ''] = text.split('.');
      return BigInt(whole!) * 100n + BigInt((fraction + '00').slice(0, 2));
    };
    const cut = cents(member.submittedAmount) - cents(member.approvedAmount!);
    expect(within(card).getByTestId('invoice-decision-cut-amount')).toHaveTextContent(
      formatMoney(`${cut / 100n}.${String(cut % 100n).padStart(2, '0')}`, invoice.currencyCode),
    );
    expect(within(card).getByTestId('invoice-decision-reason')).toHaveTextContent('Tarife aşımı');
    // A decided invoice's header is read back, formatted, with no greyed input to type into.
    const header = screen.getByTestId('invoice-header-summary');
    expect(within(header).getByTestId('invoice-header-payable')).toHaveTextContent(
      formatMoney(invoice.payableAmount, invoice.currencyCode),
    );
    expect(screen.queryByTestId('invoice-header')).toBeNull();
    expect(document.querySelector('[name="payableAmount"]')).toBeNull();
    expect(within(card).getByTestId('invoice-decision-cut')).toHaveTextContent(
      'hasarların onaylı toplamı bu yüzden düştü',
    );
    // A read-only allocation explains the approved total instead of the entry rule.
    expect(
      screen.getByText(/İcmal kararındaki bir kesinti hasarların onaylı toplamını düşürür/),
    ).toBeInTheDocument();
    expect(
      screen.queryByText('Onaylı toplamın üstünde dağıtım sunucu tarafından reddedilir.'),
    ).toBeNull();
    // Nothing to submit, correct or cancel: no empty command card at the foot.
    expect(screen.queryByTestId('invoice-actions')).toBeNull();
  });

  it('shows no cut on an invoice the payer approved in full', async () => {
    const member = api.world.batchInvoices.find((row) => row.decision === 'APPROVE');
    expect(member, 'fixture: no fully approved invoice').toBeDefined();
    const invoice = api.world.invoices.find((row) => row.id === member!.invoiceId)!;
    mount(`/billing/invoices/${invoice.id}`);
    await login();
    const card = await screen.findByTestId('invoice-decision');
    expect(within(card).getByTestId('invoice-decision-approved')).toHaveTextContent(
      formatMoney(member!.approvedAmount!, invoice.currencyCode),
    );
    expect(within(card).queryByTestId('invoice-decision-cut-amount')).toBeNull();
  });

  it.each(['REJECTED', 'SUBMITTED'] as const)(
    'does not offer a correction on a %s invoice',
    async (status) => {
      const invoice = api.world.invoices.find(
        (row) => row.status === status && row.providerOrganizationId === providerId(),
      )!;
      expect(invoice).toBeDefined();
      mount(`/billing/invoices/${invoice.id}`);
      await login();
      expect(await screen.findByTestId('invoice-status')).toBeInTheDocument();
      expect(screen.queryByTestId('invoice-correct')).not.toBeInTheDocument();
    },
  );
});

describe('the icmal', () => {
  it('restarts candidate annotations after an epoch conflict and preserves chosen IDs at the same batch ETag', async () => {
    const draft = api.world.batches.find((batch) => batch.status === 'DRAFT')!;
    const { services } = mount(`/billing/batches/${draft.id}`);
    const original = services.ops.billing.listBatchInvoiceCandidates.bind(services.ops.billing);
    let firstPages = 0;
    vi.spyOn(services.ops.billing, 'listBatchInvoiceCandidates').mockImplementation(
      async (tenant, batchId, query) => {
        if (query?.cursor)
          throw new ApiError({
            type: 'about:blank',
            title: 'Stale cursor',
            status: 409,
            code: 'BATCH_CANDIDATE_CURSOR_STALE',
            traceId: '',
          });
        const page = await original(tenant, batchId, query);
        firstPages += 1;
        return { ...page, nextCursor: firstPages === 1 ? 'old-epoch' : null };
      },
    );
    const user = await login();
    const list = await screen.findByTestId('membership-list');
    const candidate = api.world.invoices.find(
      (invoice) =>
        invoice.status === 'SUBMITTED' &&
        invoice.providerOrganizationId === draft.providerOrganizationId &&
        invoice.payerOrganizationId === draft.payerOrganizationId &&
        invoice.domainCode === draft.domainCode &&
        !api.world.batchInvoices.some((member) => member.invoiceId === invoice.id),
    )!;
    const checkbox = await within(list).findByLabelText(new RegExp(candidate.invoiceNumber));
    await user.click(checkbox);
    await user.click(screen.getByRole('button', { name: 'Daha fazla yükle' }));
    await screen.findByText(/Uygunluk kuralları değişti/);
    await waitFor(() => expect(firstPages).toBe(2));
    expect(checkbox).toBeChecked();
  });

  it('loads an invoice past the first 100 and saves it with the existing members', async () => {
    const draft = api.world.batches.find((batch) => batch.status === 'DRAFT')!;
    const template = api.world.invoices.find(
      (invoice) =>
        invoice.status === 'SUBMITTED' &&
        invoice.providerOrganizationId === draft.providerOrganizationId &&
        (invoice.payerOrganizationId ?? null) === (draft.payerOrganizationId ?? null) &&
        invoice.currencyCode === draft.currencyCode &&
        invoice.domainCode === draft.domainCode &&
        invoice.batchId === null,
    )!;
    const extra = Array.from({ length: 101 }, (_, index) => ({
      ...template,
      id: api.world.nextId(),
      invoiceNumber: `PAGED-${String(index).padStart(3, '0')}`,
      createdAt: index === 100 ? '2099-01-01T00:00:00Z' : '2000-01-01T00:00:00Z',
    }));
    api.world.invoices.push(...extra);
    api.world.invoices.push({
      ...template,
      id: api.world.nextId(),
      invoiceNumber: 'WRONG-PAYER',
      payerOrganizationId: api.world.nextId(),
      createdAt: '2099-01-01T00:00:00Z',
    });
    const target = extra[100]!;
    const originalMembers = api.world.batchInvoices
      .filter((member) => member.batchId === draft.id)
      .map((member) => member.invoiceId);
    const { services } = mount(`/billing/batches/${draft.id}`);
    const listCandidates = vi.spyOn(services.ops.billing, 'listBatchInvoiceCandidates');
    const user = await login();
    const list = await screen.findByTestId('membership-list');
    expect(within(list).queryByLabelText(/PAGED-100/)).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Daha fazla yükle' }));
    expect(within(list).queryByLabelText(/WRONG-PAYER/)).toBeNull();
    await user.click(await within(list).findByLabelText(/PAGED-100/));
    await user.click(screen.getByRole('button', { name: 'Faturaları kaydet' }));
    await waitFor(() =>
      expect(
        api.world.batchInvoices
          .filter((member) => member.batchId === draft.id)
          .map((member) => member.invoiceId),
      ).toEqual([...originalMembers, target.id]),
    );
    expect(listCandidates.mock.calls[0]).toMatchObject([
      expect.any(String),
      draft.id,
      { pageSize: 100 },
    ]);
    expect(listCandidates.mock.calls[1]![2]).toMatchObject({ cursor: expect.any(String) });
  }, 90_000);

  it('keeps selected rows through a failed later page and deduplicates its retry', async () => {
    const draft = api.world.batches.find((batch) => batch.status === 'DRAFT')!;
    const { services } = mount(`/billing/batches/${draft.id}`);
    const listCandidates = services.ops.billing.listBatchInvoiceCandidates.bind(
      services.ops.billing,
    );
    let firstRow: Awaited<ReturnType<typeof listCandidates>>['items'][number] | undefined;
    let attempts = 0;
    vi.spyOn(services.ops.billing, 'listBatchInvoiceCandidates').mockImplementation(
      async (tenantId, batchId, query) => {
        if (query?.cursor === 'later-page') {
          attempts += 1;
          if (attempts === 1) throw new Error('Later page unavailable');
          return {
            items: [
              firstRow!,
              { ...firstRow!, invoiceId: 'later-invoice', invoiceNumber: 'LATER-INVOICE' },
            ],
            nextCursor: null,
            batchETag: '"1"',
            eligibilityEpoch: { active: false },
          };
        }
        const page = await listCandidates(tenantId, batchId, query);
        firstRow = page.items.find(
          (invoice) =>
            !api.world.batchInvoices.some((member) => member.invoiceId === invoice.invoiceId),
        )!;
        return { ...page, nextCursor: 'later-page' };
      },
    );
    const user = await login();
    const list = await screen.findByTestId('membership-list');
    await waitFor(() => expect(firstRow).toBeDefined());
    const checkbox = await within(list).findByLabelText(new RegExp(firstRow!.invoiceNumber));
    await user.click(checkbox);
    await user.click(screen.getByRole('button', { name: 'Daha fazla yükle' }));
    await screen.findByRole('alert');
    expect(checkbox).toBeChecked();
    expect(within(list).getAllByLabelText(new RegExp(firstRow!.invoiceNumber))).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: 'Yeniden dene' }));
    expect(await within(list).findByLabelText(/LATER-INVOICE/)).toBeInTheDocument();
    expect(checkbox).toBeChecked();
    expect(within(list).getAllByLabelText(new RegExp(firstRow!.invoiceNumber))).toHaveLength(1);
    expect(attempts).toBe(2);
  });

  it('preserves unsaved choices and blocks writes when the batch version changes until explicitly reloaded', async () => {
    const draft = api.world.batches.find((batch) => batch.status === 'DRAFT')!;
    const originalMembers = api.world.batchInvoices
      .filter((member) => member.batchId === draft.id)
      .map((member) => member.invoiceId);
    const candidate = api.world.invoices.find(
      (invoice) =>
        invoice.status === 'SUBMITTED' &&
        invoice.providerOrganizationId === draft.providerOrganizationId &&
        (invoice.payerOrganizationId ?? null) === (draft.payerOrganizationId ?? null) &&
        invoice.currencyCode === draft.currencyCode &&
        !originalMembers.includes(invoice.id),
    )!;
    const { services } = mount(`/billing/batches/${draft.id}`);
    const putInvoices = vi.spyOn(services.ops.billing, 'putBatchInvoices');
    const user = await login();
    const checkbox = await within(await screen.findByTestId('membership-list')).findByLabelText(
      new RegExp(candidate.invoiceNumber),
    );
    await user.click(checkbox);
    expect(checkbox).toBeChecked();
    draft.rowVersion += 1;
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    await services.queryClient.refetchQueries({
      queryKey: ['provider', tenantId, 'billing', 'batch', draft.id],
    });
    await waitFor(() => expect(screen.getByTestId('batch-version-conflict')).toBeInTheDocument());
    expect(checkbox).toBeChecked();
    expect(screen.getByTestId('batch-save-membership')).toBeDisabled();
    expect(screen.getByTestId('batch-submit')).toBeDisabled();
    expect(putInvoices).not.toHaveBeenCalled();
    await user.click(screen.getByTestId('batch-discard-changes'));
    await waitFor(() => expect(checkbox).not.toBeChecked());
    await waitFor(() =>
      expect(
        api.world.batchInvoices
          .filter((member) => member.batchId === draft.id)
          .map((member) => member.invoiceId),
      ).toEqual(originalMembers),
    );
  });

  it('lists the submitted invoices in the draft and sends it', async () => {
    const draft = api.world.batches.find((b) => b.status === 'DRAFT')!;
    // The real API freezes invoiceCount at submit; draft membership lives in invoices.
    draft.invoiceCount = 0;
    mount(`/billing/batches/${draft.id}`);
    const user = await login();
    expect(await screen.findByTestId('batch-status')).toHaveTextContent('Taslak');
    const list = await screen.findByTestId('membership-list');
    const members = api.world.batchInvoices.filter((m) => m.batchId === draft.id);
    expect(within(list).getAllByRole('checkbox', { checked: true }).length).toBe(members.length);
    expect(screen.getByTestId('batch-submit')).toBeEnabled();
    await user.click(screen.getByTestId('batch-submit'));
    await waitFor(() => expect(screen.getByTestId('batch-status')).toHaveTextContent('Gönderildi'));
    const rows = within(await screen.findByTestId('decision-table')).getAllByTestId('decision-row');
    expect(rows.length).toBe(members.length);
    expect(rows[0]).toHaveTextContent('Karar bekliyor');
  });
});

describe('cari ekstre', () => {
  it('shows the period totals the server computed and the invoices behind them', async () => {
    const { services } = mount('/billing/statement');
    await login();
    fireEvent.change(await screen.findByLabelText(/^Dönem başı/), {
      target: { value: '2026-01-01' },
    });
    const totals = await screen.findByTestId('statement-totals');
    const tenantId = services.store.getState().activeTenant!.tenant.id;
    const statement = await services.ops.report.statement(tenantId, providerId(), {
      periodFrom: '2026-01-01',
      periodTo: localToday(),
    });
    expect(within(totals).getByTestId('total-invoiced')).toHaveTextContent(
      formatMoney(statement.totals.invoicedTotal, statement.currencyCode),
    );
    expect(within(totals).getByTestId('total-open')).toHaveTextContent(
      formatMoney(statement.totals.openBalance, statement.currencyCode),
    );
    const rows = within(screen.getByTestId('statement-invoices')).getAllByTestId(
      'statement-invoice',
    );
    expect(rows.length).toBe(statement.invoices.length);
    expect(screen.getByTestId('statement-decided-only')).toHaveTextContent(
      'dönemde karara bağlanan icmallerin toplamıdır',
    );
    // A decision is the provider's to read from the moment it is taken; no decision is a dash.
    statement.invoices.forEach((inv, i) => {
      const approved = within(rows[i]!).getByTestId('statement-approved');
      if (inv.batchDecision) {
        expect(approved).toHaveTextContent(formatMoney(inv.approvedAmount, inv.currencyCode));
      } else {
        expect(approved.textContent).toBe('—');
      }
    });
  });
});

describe('the statement as a file', () => {
  it('queues the statement of the provider, shows it ready, and downloads it with the watermark', async () => {
    const opened = vi.fn();
    window.open = opened as unknown as typeof window.open;
    mount('/billing/statement');
    const user = await login();
    await user.click(await screen.findByTestId('statement-export-request'));
    await waitFor(() =>
      expect(screen.getByTestId('statement-export-status')).toHaveTextContent('Hazır'),
    );
    const created = api.world.exports.find(
      (x) =>
        x.kind === 'PROVIDER_STATEMENT' &&
        x.downloadCount === 0 &&
        x.providerOrganizationId === providerId(),
    )!;
    expect(created).toBeDefined();
    await user.click(screen.getByTestId('statement-export-download'));
    await waitFor(() => expect(opened).toHaveBeenCalledTimes(1));
    expect(await screen.findByTestId('statement-export-watermark')).toHaveTextContent(
      'Burak Faturalama',
    );
  });
});
