import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';
import { resetAccessMemory } from './access';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  vi.restoreAllMocks();
  api.reset();
  resetAccessMemory();
});
afterAll(() => server.close());

it('passes the reviewer purpose to the same report document list', async () => {
  const report = api.world.medicalReports.find(
    (row) => row.tenantId === api.world.tenants.find((tenant) => tenant.code === 'DEMO_A')!.id,
  )!;
  const healthCase = api.world.healthCases.find((row) => row.tenantId === report.tenantId)!;
  healthCase.sensitivity = 'SENSITIVE';
  report.caseId = healthCase.id;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const list = vi.spyOn(services.ops.documents, 'list');
  const history = createMemoryHistory({ initialEntries: [`/medical-reports/${report.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'doctor.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('purpose-dialog');
  await user.selectOptions(screen.getByLabelText(/^Amaç/), 'MEDICAL_REVIEW');
  await user.click(screen.getByTestId('purpose-confirm'));
  await waitFor(() =>
    expect(list).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        aggregateType: 'MEDICAL_REPORT',
        aggregateId: report.id,
        access: { purposeCode: 'MEDICAL_REVIEW' },
      }),
    ),
  );
});
