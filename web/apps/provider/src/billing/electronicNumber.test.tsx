// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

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

function ownInvoice() {
  const account = api.world.accounts.find((row) => row.username === 'billing.a')!;
  const providerId = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id!;
  const invoice = api.world.invoices.find((row) => row.providerOrganizationId === providerId);
  expect(invoice, 'fixture: billing.a has no invoice').toBeDefined();
  return invoice!;
}

it('reads an invoice without an electronic number as "none yet", once, with no error', async () => {
  const invoice = ownInvoice();
  const services = createServices({ baseUrl: 'http://mock.test' });
  const read = vi.spyOn(services.ops.billing, 'getElectronicNumber');
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/billing/invoices/${invoice.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıc. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));

  // The server answers 404: the panel says there is none yet and shows no problem box.
  const none = await screen.findByText('Henüz elektronik fatura numarası kaydedilmedi.');
  const panel = none.closest('section, div[class*="rounded"]') ?? none.parentElement!;
  expect(panel.querySelector('[role="alert"]')).toBeNull();
  // An expected 404 is an answer, not a failure to retry.
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  await new Promise((resolve) => setTimeout(resolve, 50));
  expect(read).toHaveBeenCalledTimes(1);
});
