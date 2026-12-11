import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => api.reset());
afterAll(() => server.close());

async function mount(claimId: string) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/claims/${claimId}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
}

/** A decided claim of billing.a's own provider, every line of its current version decided. */
function decidedClaim() {
  const account = api.world.accounts.find((a) => a.username === 'billing.a')!;
  const provider = account.memberships[0]!.scopes!.find((s) => s.type === 'ORGANIZATION')!.id;
  const claim = api.world.claims.find(
    (c) => c.providerOrganizationId === provider && c.status === 'APPROVED',
  );
  expect(claim, 'fixture: billing.a has no approved claim').toBeDefined();
  return claim!;
}

it('reads back the decided totals the claim carries once it has moved past its decision', async () => {
  const claim = decidedClaim();
  // Invoiced: the readiness card is gone, and the claim's own totals say what was approved.
  claim.status = 'INVOICED';
  await mount(claim.id);
  const block = await screen.findByTestId('claim-decided-totals');
  expect(within(block).getByText('Karar toplamları')).toBeInTheDocument();
  expect(within(block).getByTestId('claim-total-approved').textContent).toMatch(
    /^[\d.]+,\d{2} TRY$/,
  );
  expect(within(block).getByTestId('claim-total-payer').textContent).toMatch(/ TRY$/);
  expect(within(block).getByTestId('claim-total-member').textContent).toMatch(/ TRY$/);
  expect(
    within(block).getByText('Tüm satırların son kararlarının toplamıdır.'),
  ).toBeInTheDocument();
});

/** Writes a CUT on the claim, as an icmal decision spreads one over the invoice's claims. */
function cutClaim(claim: ReturnType<typeof decidedClaim>, amount: string) {
  api.world.claimAdjustments.push({
    id: api.world.nextId(),
    tenantId: claim.tenantId,
    claimId: claim.id,
    versionNo: claim.currentVersionNo,
    claimLineId: null,
    adjustmentType: 'CUT',
    amount,
    payerAmount: amount,
    memberAmount: '0',
    currencyCode: 'TRY',
    reasonCode: 'TARIFF_EXCEEDED',
    reasonText: null,
    sourceType: 'REVIEW',
    sourceId: null,
    reversesAdjustmentId: null,
    createdBy: null,
    createdAt: new Date().toISOString(),
  });
}

it('reads a claim cut after its decision as lines, cut, then the net approved total', async () => {
  const claim = decidedClaim();
  claim.status = 'INVOICED';
  api.world.claimAdjustments = api.world.claimAdjustments.filter((a) => a.claimId !== claim.id);
  cutClaim(claim, '1');
  await mount(claim.id);
  const block = await screen.findByTestId('claim-decided-totals');
  const terms = [...block.querySelectorAll('dt')].map((dt) => dt.textContent);
  expect(terms.slice(0, 3)).toEqual([
    'Satırların onaylanan toplamı',
    expect.stringContaining('Kesinti / düzeltme'),
    'Net onaylanan toplam',
  ]);
  expect(within(block).getByTestId('claim-total-adjustment').textContent).toBe('-1,00 TRY');
  expect(within(block).getByTestId('claim-total-approved').textContent).not.toBe(
    within(block).getByTestId('claim-total-lines').textContent,
  );
  expect(within(block).getByTestId('claim-total-payer').textContent).toMatch(/ TRY$/);
  expect(within(block).getByTestId('claim-total-adjusted')).toHaveTextContent(
    /karardan sonra .*kesinti/,
  );
});

it('says a correction that gave money back raised the approved amount', async () => {
  const claim = decidedClaim();
  claim.status = 'INVOICED';
  api.world.claimAdjustments = api.world.claimAdjustments.filter((a) => a.claimId !== claim.id);
  cutClaim(claim, '-1');
  await mount(claim.id);
  const block = await screen.findByTestId('claim-decided-totals');
  expect(within(block).getByTestId('claim-total-adjustment').textContent).toBe('+1,00 TRY');
  expect(within(block).getByTestId('claim-total-adjusted')).toHaveTextContent(/arttı/);
});

it('leaves an approved claim’s totals to its readiness card instead of printing them twice', async () => {
  const claim = decidedClaim();
  await mount(claim.id);
  await screen.findByTestId('readiness');
  expect(screen.queryByTestId('claim-decided-totals')).toBeNull();
});

it('prints no total while a line of the current version is undecided', async () => {
  const claim = decidedClaim();
  claim.status = 'PENDING_FINANCIAL';
  const version = api.world.claimVersions.find(
    (v) => v.claimId === claim.id && v.versionNo === claim.currentVersionNo,
  )!;
  const line = api.world.claimLines.find((l) => l.versionId === version.id)!;
  api.world.claimLineDecisions = api.world.claimLineDecisions.filter((d) => d.lineId !== line.id);
  await mount(claim.id);
  await screen.findByTestId('claim-lines');
  expect(screen.queryByTestId('claim-decided-totals')).toBeNull();
});
