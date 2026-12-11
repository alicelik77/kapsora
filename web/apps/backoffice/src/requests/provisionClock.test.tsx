import type { Authorization, components } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
type ProvisionArtifact = components['schemas']['ProvisionArtifact'];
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

it('omits client time when backoffice records provision collection', async () => {
  const tenant = api.world.tenants.find((row) => row.code === 'DEMO_A')!;
  const request = api.world.serviceRequests.find(
    (row) => row.tenantId === tenant.id && row.providerOrganizationId,
  )!;
  request.status = 'APPROVED';
  const authorization = {
    id: api.world.nextId(),
    requestId: request.id,
    reference: 'AUTH-CLOCK',
    rowVersion: 1,
    status: 'ACTIVE',
    validTo: new Date(Date.now() + 86_400_000).toISOString(),
  } as Authorization;
  const artifact = {
    id: api.world.nextId(),
    authorizationId: authorization.id,
    requestId: request.id,
    revision: 1,
    generatedAt: new Date().toISOString(),
  } as ProvisionArtifact;
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.authorizations, 'list').mockResolvedValue({
    items: [authorization],
    nextCursor: null,
  });
  vi.spyOn(services.ops.authorizations, 'listProvisions').mockResolvedValue({ items: [artifact] });
  const signed = vi
    .spyOn(services.ops.authorizations, 'recordProvisionSignature')
    .mockResolvedValue({
      id: api.world.nextId(),
      recipientName: 'Synthetic Recipient',
      collectedAt: new Date().toISOString(),
      collectedBy: api.world.accounts.find((row) => row.username === 'doctor.a')!.actorId,
    });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/requests/${request.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'doctor.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const revision = await screen.findByTestId('provision-revision-1');
  await user.type(
    within(revision).getByRole('textbox', { name: /Teslim alan/ }),
    'Synthetic Recipient',
  );
  await user.click(within(revision).getByRole('button', { name: /İmza teslimini kaydet/ }));
  await waitFor(() => expect(signed).toHaveBeenCalledOnce());
  expect(signed.mock.calls[0]?.[3]).toEqual({ recipientName: 'Synthetic Recipient' });
});
