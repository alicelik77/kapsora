// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { formatMoney, initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const BASE = 'http://mock.test';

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

async function mountSelected() {
  const services = createServices({ baseUrl: BASE });
  const history = createMemoryHistory({ initialEntries: ['/billing'] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const tenantId = services.store.getState().activeTenant!.tenant.id;
  const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
  const providerId = account.memberships[0]!.scopes!.find((s) => s.type === 'ORGANIZATION')!.id!;
  const unfiltered = await services.ops.billing.earnings(tenantId, providerId, {});
  const bucket = unfiltered.currencies.find((row) => row.invoiceableClaimIds.length >= 2)!;
  const [claimId, nextClaimId] = bucket.invoiceableClaimIds;
  await act(async () => history.push(`/billing?claimId=${claimId}`));
  const card = await screen.findByTestId('selected-claim-context');
  await within(card).findByTestId('selected-claim-figures');
  return {
    services,
    history,
    user,
    tenantId,
    claimId: claimId!,
    nextClaimId: nextClaimId!,
    card,
    bucket,
  };
}

describe('selected claim and period earnings', () => {
  it('shows server claim amounts separately from an empty filtered period', async () => {
    const { services, user, tenantId, claimId, card } = await mountSelected();
    const source = api.world.claims.find((row) => row.id === claimId)!;
    const readiness = await services.ops.claims.readiness(tenantId, claimId);
    expect(within(card).getByText(source.reference)).toBeInTheDocument();
    expect(within(card).getByRole('link', { name: 'Dosya ayrıntılarını aç' })).toHaveAttribute(
      'href',
      `/claims/${claimId}`,
    );
    const figures = within(card).getByTestId('selected-claim-figures');
    expect(figures).toHaveTextContent(formatMoney(readiness.approvedTotal, readiness.currencyCode));
    expect(figures).toHaveTextContent(formatMoney(readiness.payerTotal, readiness.currencyCode));
    expect(figures).toHaveTextContent(formatMoney(readiness.memberTotal, readiness.currencyCode));
    fireEvent.change(screen.getByLabelText(/^Başlangıç/), { target: { value: '2100-01-01' } });
    fireEvent.change(screen.getByLabelText(/^Bitiş/), { target: { value: '2100-12-31' } });
    await waitFor(() => expect(screen.queryAllByTestId('earnings-currency')).toHaveLength(0));
    expect(screen.getByTestId('selected-claim-period-note')).toHaveTextContent(
      'tarih ve para birimi',
    );
    expect(within(card).getByTestId('selected-claim-figures')).toHaveTextContent(
      formatMoney(readiness.approvedTotal, readiness.currencyCode),
    );
    expect(
      within(card).getByRole('button', { name: 'Bu claim için fatura hazırla' }),
    ).toBeInTheDocument();
    await user.click(within(card).getByTestId('selected-claim-clear'));
    await waitFor(() => expect(screen.queryByTestId('selected-claim-context')).toBeNull());
  });

  it('hides stale figures on readiness failure and recovers on refresh', async () => {
    const { services, user, card } = await mountSelected();
    const original = services.ops.claims.readiness.bind(services.ops.claims);
    const spy = vi.spyOn(services.ops.claims, 'readiness');
    spy.mockRejectedValueOnce(new Error('Readiness unavailable'));
    await user.click(within(card).getByTestId('selected-claim-refresh'));
    await waitFor(() => expect(within(card).queryByTestId('selected-claim-figures')).toBeNull());
    await waitFor(() => expect(within(card).getByRole('alert')).toBeInTheDocument());
    spy.mockImplementation(original);
    await user.click(within(card).getByTestId('selected-claim-refresh'));
    expect(await within(card).findByTestId('selected-claim-figures')).toBeInTheDocument();
  });

  it('updates the selected reference and figures when another same-currency claim is selected', async () => {
    const { history, claimId, nextClaimId, card } = await mountSelected();
    const first = api.world.claims.find((row) => row.id === claimId)!;
    const next = api.world.claims.find((row) => row.id === nextClaimId)!;
    await act(async () => history.push(`/billing?claimId=${nextClaimId}`));
    await waitFor(() => expect(within(card).getByText(next.reference)).toBeInTheDocument());
    expect(within(card).queryByText(first.reference)).toBeNull();
    expect(within(card).getByRole('link', { name: 'Dosya ayrıntılarını aç' })).toHaveAttribute(
      'href',
      `/claims/${nextClaimId}`,
    );
    expect(
      within(card).getByRole('button', { name: 'Bu claim için fatura hazırla' }),
    ).toBeInTheDocument();
  });
});
