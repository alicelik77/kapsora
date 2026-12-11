import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';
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
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

it('opens repeat without changing the source and cancel leaves no new draft', async () => {
  const source = api.world.claims.find((row) => row.status === 'APPROVED')!;
  const before = JSON.stringify(source);
  const count = api.world.claims.length;
  const services = createServices({ baseUrl: 'http://mock.test' });
  const create = vi.spyOn(services.ops.claims, 'createFromCase');
  const history = createMemoryHistory({ initialEntries: [`/claims/${source.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await user.click(await screen.findByRole('button', { name: 'Yeni taslak olarak tekrarla' }));
  expect(await screen.findByText(new RegExp(source.reference))).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Kaydetmeden ayrıl' }));
  await waitFor(() => expect(history.location.pathname).toBe(`/claims/${source.id}`));
  expect(create).not.toHaveBeenCalled();
  expect(api.world.claims.length).toBe(count);
  expect(JSON.stringify(api.world.claims.find((row) => row.id === source.id))).toBe(before);
});

it('builds a new source-bound draft with a confirmed new date and reset charges', async () => {
  const source = api.world.claims.find((row) => row.status === 'APPROVED')!;
  const version = api.world.claimVersions.find((row) => row.claimId === source.id)!;
  const oldLine = api.world.claimLines.find((row) => row.versionId === version.id)!;
  const service = api.world.serviceDefinitions.find(
    (row) => row.id === oldLine.serviceDefinitionId,
  )!;
  const oldServiceIds = new Set(
    api.world.claimLines
      .filter((row) => row.versionId === version.id)
      .map((row) => row.serviceDefinitionId),
  );
  const other = api.world.serviceDefinitions.find(
    (row) => row.tenantId === source.tenantId && !oldServiceIds.has(row.id),
  )!;
  const targetId = crypto.randomUUID();
  const targetDate = '2026-09-21';
  const services = createServices({ baseUrl: 'http://mock.test' });
  const create = vi.spyOn(services.ops.claims, 'createFromCase').mockResolvedValue({
    data: { id: crypto.randomUUID() } as never,
    etag: '"1"',
  });
  const history = createMemoryHistory({ initialEntries: [`/claims/${source.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByRole('button', { name: 'Yeni taslak olarak tekrarla' });
  await act(async () => {
    services.queryClient.setQueryData(['provider', source.tenantId, 'claim-source', targetId], {
      data: {
        source: {
          caseId: targetId,
          openedAt: '2026-09-20T09:00:00Z',
          serviceDate: targetDate,
          requestReference: 'REQ-NEW',
          personDisplayName: 'Test Member',
          rowVersion: 1,
        },
        lines: [
          {
            serviceDefinitionId: service.id,
            serviceCode: service.code,
            serviceName: service.name,
            unitType: service.defaultUnitType,
            quantity: '2',
          },
          {
            serviceDefinitionId: other.id,
            serviceCode: other.code,
            serviceName: other.name,
            unitType: other.defaultUnitType,
            quantity: '1',
          },
        ],
      },
      etag: '"1"',
    });
    await history.push(`/claims/new?repeatClaimId=${source.id}&caseId=${targetId}`);
  });
  const form = await screen.findByTestId('case-claim-form');
  const inputs = form.querySelectorAll<HTMLInputElement>('[name$=".lineAmount"]');
  expect(inputs[0]).toHaveValue('');
  expect(inputs[1]).toBeDisabled();
  await user.type(inputs[0]!, '125');
  const createButton = screen.getByRole('button', { name: 'Taslağı oluştur' });
  expect(createButton).toBeDisabled();
  await user.click(screen.getByRole('checkbox', { name: new RegExp('21.09.2026') }));
  expect(createButton).toBeEnabled();
  await user.click(createButton);
  await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
  expect(create.mock.calls[0]![1]).toBe(targetId);
  expect(create.mock.calls[0]![2]).toEqual({
    lines: [{ serviceDefinitionId: service.id, quantity: '2', lineAmount: '125' }],
  });
  expect(api.world.claims.find((row) => row.id === source.id)?.status).toBe('APPROVED');
});
