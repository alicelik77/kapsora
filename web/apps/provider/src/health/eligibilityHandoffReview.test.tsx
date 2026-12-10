import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices, sessionFingerprint } from '../services';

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

it('requires a new candidate choice after editing and reverting, then creates with the freshly chosen enrollment', async () => {
  const tenant = api.world.tenants.find((entry) => entry.code === 'DEMO_A')!;
  const person = api.world.people.find(
    (entry) => entry.tenantId === tenant.id && entry.status === 'ACTIVE',
  )!;
  const displayName = [person.firstName, person.middleName, person.lastName]
    .filter(Boolean)
    .join(' ');
  const service = api.world.serviceDefinitions.find((entry) => entry.tenantId === tenant.id)!;
  const originalEnrollment = '11111111-1111-4111-8111-111111111111';
  const replacementEnrollment = '22222222-2222-4222-8222-222222222222';
  const choices = [originalEnrollment, replacementEnrollment].map((enrollmentId, index) => ({
    enrollmentId,
    planCode: `P${index + 1}`,
    planName: `Plan ${index + 1}`,
    validFrom: '2026-01-01',
  }));
  const services = createServices({ baseUrl: 'http://mock.test' });
  const originalCheck = services.ops.eligibility.check.bind(services.ops.eligibility);
  vi.spyOn(services.ops.eligibility, 'check').mockImplementation(async (...args) => {
    const result = await originalCheck(...args);
    return args[1].enrollmentId
      ? { ...result, enrollmentId: args[1].enrollmentId, enrollmentCandidates: choices }
      : { ...result, enrollmentId: null, enrollmentCandidates: choices };
  });
  const create = vi.spyOn(services.ops.health, 'createCase').mockResolvedValue({
    data: { id: 'review-case' },
  } as Awaited<ReturnType<typeof services.ops.health.createCase>>);
  const history = createMemoryHistory({ initialEntries: ['/eligibility'] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('eligibility-form');
  const token = services.eligibilityDrafts.issue(
    {
      personId: person.id,
      displayName,
      serviceDefinitionId: service.id,
      serviceDate: '2026-10-13',
      quantity: '2.00',
      enrollmentId: originalEnrollment,
    },
    sessionFingerprint(services.store.getState()),
  );
  expect(token).not.toBeNull();
  await act(async () => {
    await history.push(`/cases/new?eligibilityDraft=${token}`);
  });
  await screen.findByRole('button', { name: 'Vakayı aç' });
  const date = screen.getByLabelText(/^Açılış tarihi/) as HTMLInputElement;
  await user.clear(date);
  await user.type(date, '2026-10-14');
  await user.clear(date);
  await user.type(date, '2026-10-13');
  const enrollment = screen.getByRole('combobox', { name: /^Plan kaydı/ });
  await waitFor(() => expect(enrollment).toHaveValue(''));
  expect(screen.queryByRole('button', { name: 'Vakayı aç' })).toBeNull();
  await user.selectOptions(enrollment, replacementEnrollment);
  await screen.findByRole('button', { name: 'Vakayı aç' });
  await user.click(screen.getByRole('button', { name: 'Vakayı aç' }));
  await waitFor(() => expect(create).toHaveBeenCalledOnce());
  expect(create.mock.calls[0]?.[1]).toMatchObject({
    personId: person.id,
    enrollmentId: replacementEnrollment,
  });
}, 20_000);
