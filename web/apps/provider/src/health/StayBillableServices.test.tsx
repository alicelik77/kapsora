// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';
import { resetAccessMemory } from '../../../backoffice/src/health/access';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  resetAccessMemory();
  api.reset();
});
afterAll(() => server.close());

it('uses a named published service choice and sends inclusive dates with the stay ETag', async () => {
  const stay = api.world.inpatientStays.find((item) => item.status === 'ADMITTED')!;
  const version = api.world.serviceRequestVersions.find(
    (item) => item.serviceRequestId === stay.serviceRequestId,
  )!;
  const serviceId = version.items[0]!.serviceDefinitionId;
  const service = api.world.serviceDefinitions.find((item) => item.id === serviceId)!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const choice = {
    profileId: api.world.nextId(),
    profileVersionNo: 1,
    serviceDefinitionId: service.id,
    serviceCode: service.code,
    serviceName: service.name,
    unitType: service.defaultUnitType,
    basis: 'INCLUSIVE_CIVIL_DAYS' as const,
    tenantZone: 'Europe/Istanbul',
    effectiveFrom: '2020-01-01',
  };
  vi.spyOn(services.ops.stays, 'quantityProfileChoices').mockResolvedValue({ items: [choice] });
  const put = vi
    .spyOn(services.ops.stays, 'putBillableServices')
    .mockImplementation(async (_tenant, _stayId, _version, body) => ({
      stayRowVersion: stay.rowVersion + 1,
      items: body.items.map((item) => ({
        id: api.world.nextId(),
        unitType: service.defaultUnitType,
        basis: choice.basis,
        profileId: choice.profileId,
        profileVersionNo: 1,
        tenantZone: choice.tenantZone,
        billingQuantity: '2',
        entitlementQuantity: '1',
        state: 'PROVISIONAL' as const,
        sourceRevision: 1,
        sourceHash: 'mock-source',
        ...item,
      })),
    }));
  const history = createMemoryHistory({ initialEntries: [`/stays/${stay.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const section = await screen.findByTestId('stay-billable-services');
  await user.click(screen.getByRole('button', { name: 'Hizmet ekle' }));
  await waitFor(() =>
    expect(screen.getByRole('option', { name: new RegExp(service.name) })).toBeInTheDocument(),
  );
  await user.selectOptions(screen.getByRole('combobox', { name: 'Hizmet' }), service.id);
  fireEvent.change(screen.getByLabelText(/Hizmet başlangıç tarihi/), {
    target: { value: '2026-11-10' },
  });
  await waitFor(() =>
    expect(screen.getByRole('option', { name: new RegExp(service.name) })).toBeInTheDocument(),
  );
  await user.selectOptions(screen.getByRole('combobox', { name: 'Hizmet' }), service.id);
  fireEvent.change(screen.getByLabelText(/Hizmet bitiş tarihi/), {
    target: { value: '2026-11-11' },
  });
  expect(section.textContent).toContain('Geçici takvim günü önizlemesi');
  await user.click(screen.getByRole('button', { name: 'Hizmetleri kaydet' }));
  await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
  expect(put.mock.calls[0]![2]).toBe(stay.rowVersion);
  expect(put.mock.calls[0]![3].items).toEqual([
    { serviceDefinitionId: service.id, startDate: '2026-11-10', endDate: '2026-11-11' },
  ]);
});

it('sends an explicit quantity without service dates', async () => {
  const stay = api.world.inpatientStays.find((item) => item.status === 'ADMITTED')!;
  const version = api.world.serviceRequestVersions.find(
    (item) => item.serviceRequestId === stay.serviceRequestId,
  )!;
  const service = api.world.serviceDefinitions.find(
    (item) => item.id === version.items[0]!.serviceDefinitionId,
  )!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.stays, 'quantityProfileChoices').mockResolvedValue({
    items: [
      {
        profileId: api.world.nextId(),
        profileVersionNo: 1,
        serviceDefinitionId: service.id,
        serviceCode: service.code,
        serviceName: service.name,
        unitType: service.defaultUnitType,
        basis: 'EXPLICIT_QUANTITY',
        tenantZone: 'Europe/Istanbul',
        effectiveFrom: '2020-01-01',
      },
    ],
  });
  const put = vi
    .spyOn(services.ops.stays, 'putBillableServices')
    .mockResolvedValue({ items: [], stayRowVersion: stay.rowVersion + 1 });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/stays/${stay.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('stay-billable-services');
  await user.click(screen.getByRole('button', { name: 'Hizmet ekle' }));
  await screen.findByRole('option', { name: new RegExp(service.name) });
  await user.selectOptions(screen.getByRole('combobox', { name: 'Hizmet' }), service.id);
  await user.type(screen.getByLabelText('Açık faturalama miktarı'), '2.5');
  await user.click(screen.getByRole('button', { name: 'Hizmetleri kaydet' }));
  await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
  expect(put.mock.calls[0]![3].items).toEqual([
    { serviceDefinitionId: service.id, explicitQuantity: '2.5' },
  ]);
});

it('forwards the stated purpose to sensitive stay billing reads and profile choices', async () => {
  const stay = api.world.inpatientStays.find((item) => item.status === 'ADMITTED')!;
  const episode = api.world.healthCases.find((item) => item.id === stay.caseId)!;
  episode.sensitivity = 'SENSITIVE';
  api.world.accounts
    .find((item) => item.username === 'provider.a')!
    .memberships[0]!.permissions.push('health.sensitive.read');
  const services = createServices({ baseUrl: 'http://mock.test' });
  const get = vi.spyOn(services.ops.stays, 'getBillableServices');
  const choices = vi
    .spyOn(services.ops.stays, 'quantityProfileChoices')
    .mockResolvedValue({ items: [] });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/stays/${stay.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('purpose-dialog');
  expect(get).not.toHaveBeenCalled();
  await user.click(screen.getByTestId('purpose-confirm'));
  await screen.findByTestId('stay-billable-services');
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      expect.any(String),
      stay.id,
      expect.objectContaining({ purpose: 'TREATMENT' }),
    ),
  );
  await user.click(screen.getByRole('button', { name: 'Hizmet ekle' }));
  await waitFor(() =>
    expect(choices).toHaveBeenCalledWith(
      expect.any(String),
      stay.id,
      undefined,
      expect.objectContaining({ purpose: 'TREATMENT' }),
    ),
  );
});
