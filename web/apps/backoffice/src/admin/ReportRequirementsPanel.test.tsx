import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer();
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

it('loads later program and service choices and clears the predecessor when changing scope', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const listPrograms = services.ops.benefit.listPrograms;
  const listDefinitions = services.ops.catalog.listDefinitions;
  const programs = vi
    .spyOn(services.ops.benefit, 'listPrograms')
    .mockImplementation(async (tenantId, query) => {
      const page = await listPrograms(tenantId, { limit: 200 });
      return query?.cursor === 'programs-page-2'
        ? { items: page.items.slice(1), nextCursor: null }
        : { items: page.items.slice(0, 1), nextCursor: 'programs-page-2' };
    });
  const definitions = vi
    .spyOn(services.ops.catalog, 'listDefinitions')
    .mockImplementation(async (tenantId, query) => {
      const page = await listDefinitions(tenantId, { domain: 'HEALTH', active: true, limit: 200 });
      return query?.cursor === 'services-page-2'
        ? { items: page.items.slice(1), nextCursor: null }
        : { items: page.items.slice(0, 1), nextCursor: 'services-page-2' };
    });
  const listRequirements = vi.spyOn(services.ops.reportRequirements, 'list');
  const createRequirement = vi.spyOn(services.ops.reportRequirements, 'create');
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/medical-report-detail-schemas'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'admin.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const panel = await screen.findByTestId('report-requirements-panel');
  await waitFor(() =>
    expect(
      within(panel).getByLabelText('Program').querySelectorAll('option').length,
    ).toBeGreaterThan(1),
  );
  await waitFor(() =>
    expect(
      within(panel).getByLabelText('Hizmet').querySelectorAll('option').length,
    ).toBeGreaterThan(1),
  );
  const program = within(panel).getByLabelText('Program') as HTMLSelectElement;
  const service = within(panel).getByLabelText('Hizmet') as HTMLSelectElement;
  expect(program.options).toHaveLength(2);
  expect(service.options).toHaveLength(2);
  await user.click(within(panel).getByRole('button', { name: 'Daha fazla program yükle' }));
  await user.click(within(panel).getByRole('button', { name: 'Daha fazla hizmet yükle' }));
  await waitFor(() => expect(program.options.length).toBeGreaterThan(2));
  await waitFor(() => expect(service.options.length).toBeGreaterThan(2));
  expect(programs).toHaveBeenLastCalledWith(expect.any(String), {
    limit: 200,
    cursor: 'programs-page-2',
  });
  expect(definitions).toHaveBeenLastCalledWith(expect.any(String), {
    domain: 'HEALTH',
    active: true,
    limit: 200,
    cursor: 'services-page-2',
  });

  api.world.medicalReportRequirements.push({
    id: 'a429594a-3c55-4581-aa5c-a00b5cdf8b9e',
    programId: program.options[1]!.value,
    serviceDefinitionId: service.options[1]!.value,
    schemaVersion: 'V0',
    required: true,
    reportType: 'FIZIK_TEDAVI',
    effectiveFrom: '2025-01-01',
    sourceRef: 'earlier synthetic configuration',
    status: 'ACTIVE',
    createdAt: '2025-01-01T00:00:00Z',
    rowVersion: 1,
  });
  await services.queryClient.invalidateQueries({ queryKey: ['report-requirements'] });
  expect(listRequirements).toHaveBeenCalledTimes(2);
  await user.selectOptions(program, program.options[1]!.value);
  await user.selectOptions(service, service.options[1]!.value);
  const predecessor = within(panel).getByLabelText('Önceki etkin sürüm');
  const predecessorId = api.world.medicalReportRequirements[0]!.id;
  await user.selectOptions(predecessor, predecessorId);
  await user.selectOptions(service, service.options[2]!.value);
  await user.selectOptions(service, service.options[1]!.value);
  expect(predecessor).toHaveValue('');
  await user.selectOptions(predecessor, predecessorId);
  const laterProgramId = program.options[2]!.value;
  const laterServiceId = service.options[2]!.value;
  await user.selectOptions(program, laterProgramId);
  await user.selectOptions(service, laterServiceId);
  await user.type(within(panel).getByLabelText('Sürüm'), 'V1');
  await user.type(within(panel).getByLabelText('Rapor türü'), 'FIZIK_TEDAVI');
  await user.type(within(panel).getByLabelText('Kaynak referansı'), 'synthetic configuration');
  fireEvent.change(within(panel).getByLabelText('Başlangıç'), { target: { value: '2026-01-01' } });
  await user.click(within(panel).getByRole('button', { name: 'Taslak oluştur' }));
  await waitFor(() =>
    expect(createRequirement).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        programId: laterProgramId,
        serviceDefinitionId: laterServiceId,
        supersedesRequirementId: null,
      }),
    ),
  );
  await waitFor(() =>
    expect(api.world.medicalReportRequirements.some((row) => row.schemaVersion === 'V1')).toBe(
      true,
    ),
  );
});
