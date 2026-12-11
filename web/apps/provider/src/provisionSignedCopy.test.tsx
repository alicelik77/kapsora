import type { Authorization, Document } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from './App';
import { createServices } from './services';

type ProvisionArtifact = Awaited<
  ReturnType<ReturnType<typeof createServices>['ops']['authorizations']['listProvisions']>
>['items'][number];

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

it('offers only clean linked health scans and binds selection to the chosen revision', async () => {
  const tenant = api.world.tenants.find((row) => row.code === 'DEMO_A')!;
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  const providerId = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id;
  const request = api.world.serviceRequests.find(
    (row) => row.tenantId === tenant.id && row.providerOrganizationId === providerId,
  )!;
  request.status = 'APPROVED';
  const authorization = {
    id: api.world.nextId(),
    requestId: request.id,
    reference: 'AUTH-TEST',
    rowVersion: 1,
    status: 'ACTIVE',
    validTo: new Date(Date.now() + 86_400_000).toISOString(),
  } as Authorization;
  const artifacts = [1, 2].map((revision) => ({
    id: api.world.nextId(),
    authorizationId: authorization.id,
    requestId: request.id,
    revision,
    generatedAt: new Date().toISOString(),
  })) as ProvisionArtifact[];
  const link = (id: string, type = 'SIGNED_PROVISION') => ({
    id: api.world.nextId(),
    objectId: id,
    aggregateType: 'SERVICE_REQUEST',
    aggregateId: request.id,
    documentTypeCode: type,
  });
  const document = (
    name: string,
    status: Document['scanStatus'],
    classification: Document['classification'],
    type = 'SIGNED_PROVISION',
  ) => {
    const id = api.world.nextId();
    return {
      id,
      originalFilename: name,
      scanStatus: status,
      classification,
      downloadable: status === 'CLEAN',
      links: [link(id, type)],
    } as unknown as Document;
  };
  const good = document('imzali.pdf', 'CLEAN', 'HEALTH');
  const badScan = document('taranmamis.pdf', 'PENDING', 'HEALTH');
  const badClass = document('kisisel.pdf', 'CLEAN', 'PERSONAL');
  const badLink = document('baska-tip.pdf', 'CLEAN', 'HEALTH', 'OTHER');
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.authorizations, 'list').mockResolvedValue({
    items: [authorization],
    nextCursor: null,
  });
  vi.spyOn(services.ops.authorizations, 'listProvisions').mockResolvedValue({ items: artifacts });
  vi.spyOn(services.ops.documents, 'list').mockResolvedValue({
    items: [good, badScan, badClass, badLink],
    nextCursor: null,
  });
  const signed = vi
    .spyOn(services.ops.authorizations, 'recordProvisionSignature')
    .mockResolvedValue({
      id: api.world.nextId(),
      recipientName: 'Receiver',
      collectedAt: new Date().toISOString(),
      collectedBy: account.actorId,
    });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/requests/${request.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const skipTour = screen.queryByRole('button', { name: 'Turu atla' });
  if (skipTour) await user.click(skipTour);
  const first = await screen.findByTestId('provision-revision-1');
  const second = await screen.findByTestId('provision-revision-2');
  const picker = within(second).getByRole('combobox', { name: /İmzalı tarama/ });
  expect(within(picker).getAllByRole('option')).toHaveLength(2);
  expect(within(picker).getByRole('option', { name: 'imzali.pdf' })).toBeInTheDocument();
  await user.selectOptions(picker, good.id);
  expect(within(first).getByRole('combobox', { name: /İmzalı tarama/ })).toHaveValue('');
  await user.type(within(second).getByRole('textbox', { name: /Teslim alan/ }), 'Receiver');
  await user.click(within(second).getByRole('button', { name: /İmza teslimini kaydet/ }));
  await waitFor(() => expect(signed).toHaveBeenCalledOnce());
  expect(signed.mock.calls[0]?.[2]).toBe(2);
  expect(signed.mock.calls[0]?.[3].signedDocumentId).toBe(good.id);
  expect(signed.mock.calls[0]?.[3]).not.toHaveProperty('collectedAt');
  await user.selectOptions(within(first).getByRole('combobox', { name: /İmzalı tarama/ }), good.id);
  await act(async () =>
    services.store.setState((state) => ({
      session: { ...state.session!, actorId: 'different-actor' },
    })),
  );
  await waitFor(() =>
    expect(
      within(screen.getByTestId('provision-revision-1')).getByRole('combobox', {
        name: /İmzalı tarama/,
      }),
    ).toHaveValue(''),
  );
}, 20_000);
