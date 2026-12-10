import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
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
  cleanup();
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function openClaim(
  username: string,
  claimId: string,
  services: ReturnType<typeof createServices>,
) {
  const history = createMemoryHistory({ initialEntries: [`/claims/${claimId}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return user;
}

it('selects a scoped approved report and sends its ID through draft line replacement', async () => {
  const claim = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const clinician = api.world.accounts.find((row) => row.username === 'provider.a')!;
  clinician.memberships[0]!.permissions.push('claim.read', 'claim.create', 'claim.submit');
  const report = api.world.medicalReports.find((row) => row.status === 'APPROVED')!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const candidates = vi.spyOn(services.ops.reports, 'requiredCandidates').mockResolvedValue({
    items: [
      {
        id: report.id,
        reference: report.reference,
        versionNo: report.versionNo,
        validFrom: report.validFrom,
        validTo: report.validTo,
      },
    ],
  });
  const put = vi.spyOn(services.ops.claims, 'putLines');
  const user = await openClaim('provider.a', claim.id, services);
  await screen.findByTestId('claim-lines-editor');
  const picker = await screen.findByTestId('report-candidate-picker');
  await waitFor(() => expect(candidates).toHaveBeenCalled());
  expect(candidates.mock.calls[0]![1]).toMatchObject({
    programId: claim.programId,
    personId: claim.personId,
    caseId: claim.caseId,
    providerOrganizationId: claim.providerOrganizationId,
    serviceDate: claim.serviceDateFrom,
  });
  await user.selectOptions(picker.querySelector('select')!, report.id);
  await user.click(screen.getByRole('button', { name: 'Satırları kaydet' }));
  await waitFor(() => expect(put).toHaveBeenCalledOnce());
  expect(put.mock.calls[0]![3].lines[0]?.medicalReportId).toBe(report.id);
});

it('does not discover clinical candidates or send a report field for a financial actor', async () => {
  const claim = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const candidates = vi.spyOn(services.ops.reports, 'requiredCandidates');
  const put = vi.spyOn(services.ops.claims, 'putLines');
  const user = await openClaim('billing.a', claim.id, services);
  await screen.findByTestId('claim-lines-editor');
  expect(screen.queryByTestId('report-candidate-picker')).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Satırları kaydet' }));
  await waitFor(() => expect(put).toHaveBeenCalledOnce());
  expect(candidates).not.toHaveBeenCalled();
  expect(put.mock.calls[0]![3].lines[0]).not.toHaveProperty('medicalReportId');
});

it('uses the frozen ancillary service date when selecting a report during case handoff', async () => {
  const clinician = api.world.accounts.find((row) => row.username === 'provider.a')!;
  clinician.memberships[0]!.permissions.push('claim.read', 'claim.create', 'claim.submit');
  const episode = api.world.healthCases.find((row) => row.sensitivity === 'STANDARD')!;
  const service = api.world.serviceDefinitions.find((row) => row.tenantId === episode.tenantId)!;
  const report = api.world.medicalReports.find((row) => row.status === 'APPROVED')!;
  const serviceDate = '2026-06-01';
  const ancillaryDate = '2026-06-04';
  const services = createServices({ baseUrl: 'http://mock.test' });
  const sourceResponse = {
    data: {
      source: {
        caseId: episode.id,
        openedAt: '2026-06-01T09:00:00Z',
        serviceDate,
        requestReference: 'REQ-ANCILLARY',
        personDisplayName: 'Test Member',
        rowVersion: 1,
      },
      lines: [
        {
          serviceDefinitionId: service.id,
          serviceCode: service.code,
          serviceName: service.name,
          unitType: service.defaultUnitType,
          quantity: '1',
          stayBillingEvidence: {
            stayBillableServiceId: crypto.randomUUID(),
            profileId: crypto.randomUUID(),
            profileVersionNo: 1,
            basis: 'INCLUSIVE_CIVIL_DAYS',
            tenantZone: 'Europe/Istanbul',
            startDate: ancillaryDate,
            endDate: ancillaryDate,
            billingQuantity: '1',
            entitlementQuantity: '1',
            authorizationId: crypto.randomUUID(),
            sourceRevision: 2,
            sourceHash: 'a'.repeat(64),
          },
        },
      ],
    },
    etag: '"1"',
  };
  const candidates = vi.spyOn(services.ops.reports, 'requiredCandidates').mockResolvedValue({
    items: [
      {
        id: report.id,
        reference: report.reference,
        versionNo: 1,
        validFrom: ancillaryDate,
        validTo: ancillaryDate,
      },
    ],
  });
  const create = vi.spyOn(services.ops.claims, 'createFromCase').mockResolvedValue({
    data: { id: crypto.randomUUID() } as never,
    etag: '"1"',
  });
  const draft = api.world.claims.find((row) => row.status === 'DRAFT')!;
  const history = createMemoryHistory({ initialEntries: [`/claims/${draft.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('claim-lines-editor');
  candidates.mockClear();
  await act(async () => {
    services.queryClient.setQueryData(
      ['provider', episode.tenantId, 'claim-source', episode.id],
      sourceResponse,
    );
    await history.push(`/claims/new?caseId=${episode.id}`);
  });
  const form = await screen.findByTestId('case-claim-form');
  const picker = await screen.findByTestId('report-candidate-picker');
  await waitFor(() => expect(candidates).toHaveBeenCalled());
  expect(candidates.mock.calls[0]![1].serviceDate).toBe(ancillaryDate);
  await user.selectOptions(picker.querySelector('select')!, report.id);
  await user.type(form.querySelector<HTMLInputElement>('[name="lines.0.lineAmount"]')!, '100');
  await user.click(screen.getByRole('button', { name: 'Taslağı oluştur' }));
  await waitFor(() => expect(create).toHaveBeenCalledOnce());
  expect(create.mock.calls[0]![2].lines[0]?.medicalReportId).toBe(report.id);
});
