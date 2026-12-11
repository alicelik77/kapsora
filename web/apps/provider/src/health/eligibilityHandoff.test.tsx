import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { StrictMode } from 'react';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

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

it('keeps the exact eligibility quantity and can create after StrictMode effect replay', async () => {
  const tenant = api.world.tenants.find((entry) => entry.code === 'DEMO_A')!;
  const person = api.world.people.find(
    (entry) =>
      entry.tenantId === tenant.id &&
      entry.status === 'ACTIVE' &&
      api.world.enrollments.filter(
        (enrollment) => enrollment.personId === entry.id && enrollment.status === 'ACTIVE',
      ).length === 1,
  )!;
  const name = [person.firstName, person.middleName, person.lastName].filter(Boolean).join(' ');
  const services = createServices({ baseUrl: 'http://mock.test' });
  let release!: () => void;
  const pending = new Promise<Awaited<ReturnType<typeof services.ops.health.createCase>>>(
    (resolve) => {
      release = () =>
        resolve({ data: { id: 'new-case' } } as Awaited<
          ReturnType<typeof services.ops.health.createCase>
        >);
    },
  );
  const create = vi.spyOn(services.ops.health, 'createCase').mockReturnValue(pending);
  const history = createMemoryHistory({ initialEntries: ['/eligibility'] });
  render(
    <StrictMode>
      <App services={services} history={history} />
    </StrictMode>,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await user.type(await screen.findByLabelText('Ada göre ara'), name.slice(0, 3));
  await user.click(await screen.findByRole('button', { name }));
  const service = screen.getByRole('combobox', { name: /^Hizmet/ });
  await waitFor(() => expect(within(service).getAllByRole('option').length).toBeGreaterThan(1));
  await user.selectOptions(
    service,
    (within(service).getAllByRole('option')[1] as HTMLOptionElement).value,
  );
  await user.clear(screen.getByLabelText(/^Miktar/));
  await user.type(screen.getByLabelText(/^Miktar/), '2.00');
  await user.click(await screen.findByRole('button', { name: 'Bu kişi için vaka aç' }));
  await waitFor(() => expect(history.location.pathname).toBe('/cases/new'));
  expect(history.location.search).toMatch(/eligibilityDraft=[0-9a-f-]+/);
  expect(history.location.search).not.toContain(person.id);
  expect(screen.getByLabelText(/^Miktar/)).toHaveValue('2.00');
  await screen.findByRole('button', { name: 'Vakayı aç' });
  await user.click(screen.getByRole('button', { name: 'Vakayı aç' }));
  await waitFor(() => expect(create).toHaveBeenCalledOnce());
  expect(screen.getByLabelText(/^Miktar/)).toBeDisabled();
  expect(create.mock.calls[0]?.[1]).toMatchObject({
    personId: person.id,
    enrollmentId: api.world.enrollments.find(
      (entry) => entry.personId === person.id && entry.status === 'ACTIVE',
    )!.id,
  });
  expect(create.mock.calls[0]?.[1]).not.toHaveProperty('serviceRequestId');
  const token = new URLSearchParams(history.location.search).get('eligibilityDraft')!;
  const context = services.store.getState().activeTenant!;
  await act(async () => {
    services.store.setState({
      activeTenant: {
        ...context,
        permissions: context.permissions.filter(
          (permission) => permission !== 'health.case.manage',
        ),
      },
    });
  });
  expect(services.eligibilityDrafts.read(token)).toBeNull();
  await act(async () => release());
  expect(history.location.pathname).toBe('/cases/new');
  expect(screen.queryByText('Vaka açıldı.')).toBeNull();
}, 20_000);

it('shows an expired draft without opening an empty form, while requestId takes precedence', async () => {
  const account = api.world.accounts.find((entry) => entry.username === 'provider.a')!;
  const provider = account.memberships[0]!.scopes!.find(
    (entry) => entry.type === 'ORGANIZATION',
  )!.id;
  const request = api.world.serviceRequests.find(
    (entry) => entry.providerOrganizationId === provider,
  )!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: ['/cases/new?eligibilityDraft=expired'] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  expect(await screen.findByRole('link', { name: 'Uygunluk sorgusuna dön' })).toHaveAttribute(
    'href',
    '/eligibility',
  );
  expect(screen.queryByLabelText('Ada göre ara')).toBeNull();
  await act(async () =>
    history.push(`/cases/new?requestId=${request.id}&eligibilityDraft=expired`),
  );
  await waitFor(() => expect(document.querySelector('input[name="member"]')).not.toBeNull());
  expect(screen.queryByText(/bağlantısının süresi doldu/)).toBeNull();
}, 20_000);
