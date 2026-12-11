import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

type SourceLine = Record<string, unknown>;

/** Signs in as the billing clerk and opens the claim form for a case with the given lines. */
async function openClaimForm(
  lines: (service: { id: string; code: string; name: string }) => SourceLine[],
) {
  const anchor = api.world.claims.find((row) => row.status === 'APPROVED')!;
  const service = api.world.serviceDefinitions.find((row) => row.tenantId === anchor.tenantId)!;
  const caseId = crypto.randomUUID();
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/claims/${anchor.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByRole('button', { name: 'Yeni taslak olarak tekrarla' });
  await act(async () => {
    services.queryClient.setQueryData(['provider', anchor.tenantId, 'claim-source', caseId], {
      data: {
        source: {
          caseId,
          openedAt: '2026-09-20T09:00:00Z',
          serviceDate: '2026-09-21',
          requestReference: 'REQ-PHYSIO',
          personDisplayName: 'Test Member',
          rowVersion: 1,
        },
        lines: lines(service),
      },
      etag: '"1"',
    });
    await history.push(`/claims/new?caseId=${caseId}`);
  });
  return { user, form: await screen.findByTestId('case-claim-form') };
}

it('says before submit how much of the authorization a charge uses and what it leaves', async () => {
  const { user, form } = await openClaimForm((service) => [
    {
      serviceDefinitionId: service.id,
      serviceCode: service.code,
      serviceName: service.name,
      unitType: 'SESSION',
      quantity: '6.000000',
    },
  ]);
  expect(within(form).getByTestId('claim-charge-consequence')).toHaveTextContent(
    'Bu hasar provizyondan 6 seans kullanır; provizyonda 0 seans kalır.',
  );
  const quantity = form.querySelector<HTMLInputElement>('[name="lines.0.quantity"]')!;
  await user.clear(quantity);
  await user.type(quantity, '4');
  expect(within(form).getByTestId('claim-charge-consequence')).toHaveTextContent(
    'Bu hasar provizyondan 4 seans kullanır; provizyonda 2 seans kalır.',
  );
  // More than the authorization still holds: no sentence that would promise it.
  await user.clear(quantity);
  await user.type(quantity, '7');
  expect(within(form).queryByTestId('claim-charge-consequence')).toBeNull();
  // A charge left out takes nothing.
  await user.click(within(form).getByRole('checkbox'));
  expect(within(form).queryByTestId('claim-charge-consequence')).toBeNull();
});

it('says nothing about the authorization on a stay line, whose quantity is nights of the stay', async () => {
  const { form } = await openClaimForm((service) => [
    {
      serviceDefinitionId: service.id,
      serviceCode: service.code,
      serviceName: service.name,
      unitType: 'DAY',
      quantity: '3',
      stayBillingEvidence: {
        stayBillableServiceId: crypto.randomUUID(),
        profileId: crypto.randomUUID(),
        profileVersionNo: 1,
        basis: 'INCLUSIVE_CIVIL_DAYS',
        tenantZone: 'Europe/Istanbul',
        startDate: '2026-09-21',
        endDate: '2026-09-23',
        billingQuantity: '3',
        entitlementQuantity: '3',
        authorizationId: crypto.randomUUID(),
        sourceRevision: 2,
        sourceHash: 'a'.repeat(64),
      },
    },
  ]);
  expect(within(form).getByText(/Faturalandırılabilir miktar/)).toBeInTheDocument();
  expect(within(form).queryByTestId('claim-charge-consequence')).toBeNull();
});

it('names the money an authorization holds and says the claim draws only the payer amount', async () => {
  const { user, form } = await openClaimForm((service) => [
    {
      serviceDefinitionId: service.id,
      serviceCode: service.code,
      serviceName: service.name,
      unitType: 'SESSION',
      quantity: '4.000000',
      heldAmount: '1000.000000',
      currencyCode: 'TRY',
    },
  ]);
  expect(within(form).getByTestId('claim-charge-consequence')).toHaveTextContent(
    'Bu hasar provizyondan 4 seans kullanır; provizyonda 0 seans kalır. Provizyon bu hizmet için bütçeden 1.000,00 TRY ayırdı; bütçeden yalnızca ödeyen tutarı düşer, üye payı düşmez.',
  );
  const quantity = form.querySelector<HTMLInputElement>('[name="lines.0.quantity"]')!;
  await user.clear(quantity);
  await user.type(quantity, '3');
  // The held amount is the server's figure; the screen does not divide it by the quantity.
  expect(within(form).getByTestId('claim-charge-consequence')).toHaveTextContent(
    'Bu hasar provizyondan 3 seans kullanır; provizyonda 1 seans kalır. Provizyon bu hizmet için bütçeden 1.000,00 TRY ayırdı;',
  );
  // More sessions than the authorization still holds: no sentence that would promise them.
  await user.clear(quantity);
  await user.type(quantity, '5');
  expect(within(form).queryByTestId('claim-charge-consequence')).toBeNull();
});
