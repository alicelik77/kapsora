// @vitest-environment jsdom
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from './App';
import { createServices } from './services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  vi.stubGlobal('scrollTo', () => undefined);
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

it('moves the final spotlight from a required enrollment choice to the returned result', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  const originalCheck = services.ops.eligibility.check.bind(services.ops.eligibility);
  const choices = [
    '11111111-1111-4111-8111-111111111111',
    '22222222-2222-4222-8222-222222222222',
  ].map((enrollmentId, index) => ({
    enrollmentId,
    planCode: `P${index + 1}`,
    planName: `Plan ${index + 1}`,
    validFrom: '2026-01-01',
  }));
  vi.spyOn(services.ops.eligibility, 'check').mockImplementation(async (...args) => {
    const result = await originalCheck(...args);
    return args[1].enrollmentId
      ? { ...result, enrollmentId: args[1].enrollmentId, enrollmentCandidates: choices }
      : { ...result, enrollmentId: null, enrollmentCandidates: choices };
  });
  render(
    <App services={services} history={createMemoryHistory({ initialEntries: ['/eligibility'] })} />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByTestId('eligibility-form');
  await user.type(screen.getByLabelText('Ada göre ara'), 'Sevgi');
  await user.click(
    (await screen.findAllByText(/Sevgi Aydemir/)).find((node) => node.closest('button'))!,
  );
  const service = screen.getByRole('combobox', { name: /^Hizmet/ });
  await user.selectOptions(service, (service as HTMLSelectElement).options[1]!.value);

  const enrollment = await screen.findByRole('combobox', { name: /^Plan kaydı/ });
  expect(enrollment.getAttribute('data-tour')).toBe('eligibility-next');
  expect(document.querySelector('[data-tour="eligibility-result"]')).toBeNull();
  await user.selectOptions(enrollment, choices[1]!.enrollmentId);
  await waitFor(() => {
    expect(enrollment.getAttribute('data-tour')).toBeNull();
    expect(document.querySelector('[data-tour="eligibility-next"]')).not.toBeNull();
    expect(document.querySelector('[data-tour="eligibility-result"]')).toBeTruthy();
  });
}, 20_000);
