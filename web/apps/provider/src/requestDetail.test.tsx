// @vitest-environment jsdom
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from './App';
import { createServices } from './services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

it('gives read-only staff a draft inspection step without offering edit or submit', async () => {
  const account = api.world.accounts.find((candidate) => candidate.username === 'provider.a')!;
  const provider = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id;
  const draft = api.world.serviceRequests.find(
    (request) => request.providerOrganizationId === provider && request.status === 'DRAFT',
  )!;
  account.memberships[0]!.permissions = ['service_request.read', 'catalog.read'];

  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/requests/${draft.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const next = await screen.findByTestId('request-next-action');
  expect(within(next).getByText('Taslak ayrıntılarını ve belgeleri inceleyin.')).toBeTruthy();
  expect(
    within(next).getByRole('link', { name: 'Taslak ayrıntılarını görüntüle' }),
  ).toHaveAttribute('href', '#request-correction');
  expect(within(next).getByRole('link', { name: 'Belgelere git' })).toHaveAttribute(
    'href',
    '#request-documents',
  );
  const form = await screen.findByTestId('request-correction');
  await waitFor(() => expect(within(form).queryByRole('button', { name: /gönder/i })).toBeNull());
  expect(within(form).queryByRole('button', { name: /kaydet/i })).toBeNull();
});
