import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer();

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

it('forwards the stated report purpose to document metadata and uploads HEALTH evidence', async () => {
  const report = api.world.medicalReports.find((row) => row.status === 'DRAFT')!;
  const healthCase = api.world.healthCases.find((row) => row.tenantId === report.tenantId)!;
  healthCase.sensitivity = 'SENSITIVE';
  report.caseId = healthCase.id;
  const account = api.world.accounts.find((row) => row.username === 'provider.a')!;
  account.memberships.push({
    tenantCode: 'DEMO_A',
    permissions: ['health.sensitive.read'],
    scopes: [{ type: 'ORGANIZATION', id: report.issuingProviderOrganizationId }],
  });

  const services = createServices({ baseUrl: 'http://mock.test' });
  const list = vi.spyOn(services.ops.documents, 'list');
  const create = vi.spyOn(services.ops.documents, 'createUpload');
  const link = vi.spyOn(services.ops.documents, 'link');
  const history = createMemoryHistory({ initialEntries: [`/reports/${report.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('purpose-dialog');
  await user.selectOptions(screen.getByLabelText(/^Amaç/), 'TREATMENT');
  await user.click(screen.getByTestId('purpose-confirm'));

  const form = await screen.findByTestId('document-upload-form');
  await waitFor(() =>
    expect(list).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        aggregateType: 'MEDICAL_REPORT',
        aggregateId: report.id,
        access: { purposeCode: 'TREATMENT' },
      }),
    ),
  );
  expect(within(form).getByLabelText(/Gizlilik/)).toBeDisabled();
  const file = new File(['%PDF-1.4 report'], 'new-report.pdf', { type: 'application/pdf' });
  await user.upload(within(form).getByLabelText(/Dosya seç/), file);
  await user.selectOptions(within(form).getByLabelText(/Belge türü/), 'MEDICAL_REPORT');
  await user.click(within(form).getByRole('button', { name: 'Belge yükle' }));
  await waitFor(() => expect(link).toHaveBeenCalledTimes(1));
  expect(create.mock.calls[0]![1]).toEqual(expect.objectContaining({ classification: 'HEALTH' }));
  expect(link.mock.calls[0]![2]).toEqual(
    expect.objectContaining({
      aggregateType: 'MEDICAL_REPORT',
      aggregateId: report.id,
      requiredPermission: 'health.clinical.read',
    }),
  );
});
