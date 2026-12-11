import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => api.reset());
afterAll(() => server.close());

async function mount(path: string, username = 'financial.reviewer') {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
}

function approvedClaim() {
  const tenantId = api.world.tenants[0]!.id;
  const claim = api.world.claims.find((c) => c.tenantId === tenantId && c.status === 'APPROVED');
  expect(claim, 'fixture: no approved claim').toBeDefined();
  return claim!;
}

it('shows the decided totals the claim carries under its lines once it is invoiced', async () => {
  const claim = approvedClaim();
  claim.status = 'INVOICED';
  await mount(`/claims/${claim.id}`);
  const block = await screen.findByTestId('claim-decided-totals');
  expect(within(block).getByText('Karar toplamları')).toBeInTheDocument();
  expect(within(block).getByTestId('claim-total-approved').textContent).toMatch(
    /^[\d.]+,\d{2} TRY$/,
  );
  expect(within(block).getByTestId('claim-total-payer').textContent).toMatch(/ TRY$/);
  expect(within(block).getByTestId('claim-total-member').textContent).toMatch(/ TRY$/);
});

it('names the service of each line from the claim, with its code beside it', async () => {
  const claim = approvedClaim();
  const version = api.world.claimVersions.find(
    (v) => v.claimId === claim.id && v.versionNo === claim.currentVersionNo,
  )!;
  const line = api.world.claimLines.find((l) => l.versionId === version.id)!;
  const definition = api.world.serviceDefinitions.find((d) => d.id === line.serviceDefinitionId)!;
  await mount(`/claims/${claim.id}`);
  const lines = await screen.findByTestId('claim-lines');
  expect(within(lines).getAllByText(definition.name).length).toBeGreaterThan(0);
  expect(within(lines).getAllByText(definition.code).length).toBeGreaterThan(0);
  expect(lines.textContent).not.toContain(line.serviceDefinitionId);
});
