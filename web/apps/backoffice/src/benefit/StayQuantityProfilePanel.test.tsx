// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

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

it('creates a dated profile from a named health service with explicit quantity basis', async () => {
  const program = api.world.programs.find((item) => item.status === 'ACTIVE')!;
  const service = api.world.serviceDefinitions.find(
    (item) =>
      item.tenantId === program.tenantId &&
      item.active &&
      api.world.serviceCategories.find((category) => category.id === item.categoryId)?.domain ===
        'HEALTH',
  )!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const create = vi.spyOn(services.ops.stayQuantity, 'create');
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: [`/programs/${program.id}`] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'admin.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const panel = await screen.findByTestId('stay-quantity-profiles');
  await user.type(within(panel).getByLabelText('Hizmet ara'), service.code);
  const select = within(panel).getByRole('combobox', { name: 'Hizmet' });
  await waitFor(() =>
    expect(
      within(select).getByRole('option', { name: new RegExp(service.name) }),
    ).toBeInTheDocument(),
  );
  await user.selectOptions(select, service.id);
  await user.selectOptions(
    within(panel).getByRole('combobox', { name: 'Miktar hesabı' }),
    'EXPLICIT_QUANTITY',
  );
  fireEvent.change(within(panel).getByLabelText('Geçerli başlangıç'), {
    target: { value: '2026-11-01' },
  });
  await user.type(within(panel).getByLabelText('Kaynak belge / karar referansı'), 'Karar 2026/11');
  await user.click(within(panel).getByRole('button', { name: 'Taslak oluştur' }));
  await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
  expect(create.mock.calls[0]![1]).toMatchObject({
    programId: program.id,
    serviceDefinitionId: service.id,
    basis: 'EXPLICIT_QUANTITY',
    tenantZone: 'Europe/Istanbul',
    effectiveFrom: '2026-11-01',
    sourceReference: 'Karar 2026/11',
  });
  expect(await within(panel).findByText('Karar 2026/11')).toBeInTheDocument();
});
