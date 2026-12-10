// @vitest-environment jsdom
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { App } from '../App';
import { createServices } from '../api';
import { visibleNavEntries } from '../nav';
import { homeTasks } from './homeTasks';

const { api, server } = createMockServer();
const BASE = 'http://mock.test';
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  api.reset();
});
afterAll(() => server.close());

async function mount(username: string) {
  const services = createServices({ baseUrl: BASE });
  render(<App services={services} history={createMemoryHistory({ initialEntries: ['/'] })} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  await screen.findByRole('heading', { name: 'Bugün nereden başlamak istersiniz?' });
  return services;
}

function actions() {
  return within(screen.getByRole('heading', { name: 'Başlamak için' }).closest('section')!);
}

describe('Home next steps', () => {
  it('starts a financial reviewer at invoice decisions and keeps the people tour target', async () => {
    await mount('financial.reviewer');
    const links = actions().getAllByRole('link');
    expect(links[0]).toHaveAttribute('href', '/billing/batches');
    expect(links[0]).toHaveTextContent('İcmalleri incele');
    expect(links[0]).toHaveAttribute('data-tour', 'home-billing');
    expect(document.querySelector('[data-tour="home-people"]')).toHaveAttribute('href', '/people');
  });

  it('sends a payer to settlement approval without offering invoice review', async () => {
    await mount('payer.approver');
    const links = actions().getAllByRole('link');
    expect(links[0]).toHaveAttribute('href', '/billing/settlements');
    expect(links[0]).toHaveTextContent('Mutabakatları onayla');
    expect(actions().queryByText('İcmalleri incele')).toBeNull();
  });

  it('offers medical report and claim decisions to a doctor', async () => {
    await mount('doctor.a');
    const links = actions().getAllByRole('link');
    expect(links[0]).toHaveAttribute('href', '/medical-reports');
    expect(links[0]).toHaveTextContent('Tıbbi raporları incele');
    expect(links[1]).toHaveAttribute('href', '/claims?status=PENDING_MEDICAL');
    expect(links[1]).toHaveTextContent('Başvuruları tıbben incele');
  });

  it('offers HR read actions without implying approval rights', async () => {
    await mount('sponsor.hr');
    const links = actions().getAllByRole('link');
    expect(links[0]).toHaveAttribute('href', '/people');
    expect(links[0]).toHaveTextContent('Üye kaydı bul');
    expect(actions().queryByText(/onayla|İcmalleri incele/)).toBeNull();
  });

  it('has no invented work actions for an empty grant set', () => {
    const entries = visibleNavEntries([]).filter(
      (entry) => entry.implemented && entry.key !== 'home',
    );
    expect(homeTasks(entries, [])).toEqual([]);
  });

  it('updates the primary action when the active grants change', async () => {
    const services = await mount('payer.approver');
    expect(actions().getAllByRole('link')[0]).toHaveAttribute('href', '/billing/settlements');
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        permissions: [...state.activeTenant!.permissions, 'invoice.read', 'batch.review'],
      },
    }));
    await waitFor(() => {
      expect(actions().getAllByRole('link')[0]).toHaveAttribute('href', '/billing/batches');
      expect(actions().getAllByRole('link')[0]).toHaveTextContent('İcmalleri incele');
    });
  });
});
