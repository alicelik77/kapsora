// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import type { ExportDownload } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const link = (url: string): ExportDownload => ({
  url,
  method: 'GET',
  expiresAt: '2026-11-10T12:00:00Z',
  downloadCount: 1,
  watermark: 'synthetic statement mark',
});
const localURL = '/api/v1/documents/00000000-0000-4000-8000-000000000777/bytes';

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  delete (URL as { createObjectURL?: typeof URL.createObjectURL }).createObjectURL;
  delete (URL as { revokeObjectURL?: typeof URL.revokeObjectURL }).revokeObjectURL;
  api.reset();
});
afterAll(() => server.close());

async function openStatement() {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/billing/statement'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  await user.click(await screen.findByTestId('statement-export-request'));
  await waitFor(() =>
    expect(screen.getByTestId('statement-export-status')).toHaveTextContent('Hazır'),
  );
  return { services, user };
}

it('shows byte refusal as a retryable error without a watermark', async () => {
  const { services, user } = await openStatement();
  vi.spyOn(services.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('', { status: 403 })));
  const open = vi.spyOn(window, 'open').mockImplementation(() => null);
  await user.click(screen.getByTestId('statement-export-download'));
  expect(await screen.findByRole('alert')).toHaveTextContent('Bu dosyaya erişim reddedildi');
  expect(screen.queryByTestId('statement-export-watermark')).toBeNull();
  expect(screen.getByTestId('statement-export-download')).toBeEnabled();
  expect(open).not.toHaveBeenCalled();
});

it('ignores a late signed URL after the provider scope changes', async () => {
  const { services, user } = await openStatement();
  let resolveLink!: (value: ExportDownload) => void;
  vi.spyOn(services.ops.report, 'downloadExport').mockImplementation(
    () =>
      new Promise((resolve) => {
        resolveLink = resolve;
      }),
  );
  const open = vi.spyOn(window, 'open').mockImplementation(() => null);
  await user.click(screen.getByTestId('statement-export-download'));
  await waitFor(() => expect(resolveLink).toBeDefined());
  const state = services.store.getState();
  await act(async () => {
    services.store.setState({ activeTenant: { ...state.activeTenant!, scopes: [] } });
    resolveLink(link('https://example.test/signed-statement'));
  });
  expect(open).not.toHaveBeenCalled();
  expect(screen.queryByTestId('statement-export-watermark')).toBeNull();
});

it('does not save late bytes after the actor changes', async () => {
  const { services, user } = await openStatement();
  vi.spyOn(services.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  let resolveBytes!: (value: Response) => void;
  vi.stubGlobal(
    'fetch',
    vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          resolveBytes = resolve;
        }),
    ),
  );
  const createURL = vi.fn(() => 'blob:statement');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  await user.click(screen.getByTestId('statement-export-download'));
  await waitFor(() => expect(resolveBytes).toBeDefined());
  expect(screen.getByTestId('statement-export-request')).toBeDisabled();
  const state = services.store.getState();
  await act(async () => {
    services.store.setState({ session: { ...state.session!, actorId: 'different-actor' } });
    resolveBytes(new Response('synthetic,csv\n', { status: 200 }));
  });
  expect(createURL).not.toHaveBeenCalled();
  expect(screen.queryByTestId('statement-export-watermark')).toBeNull();
});

it('saves local CSV bytes, then shows its mark and download toast', async () => {
  const { services, user } = await openStatement();
  vi.spyOn(services.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  const fetchBytes = vi.fn().mockResolvedValue(new Response('synthetic,csv\n', { status: 200 }));
  vi.stubGlobal('fetch', fetchBytes);
  const createURL = vi.fn(() => 'blob:statement');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  await user.click(screen.getByTestId('statement-export-download'));
  expect(await screen.findByTestId('statement-export-watermark')).toHaveTextContent(
    'synthetic statement mark',
  );
  expect(fetchBytes).toHaveBeenCalledWith(
    localURL,
    expect.objectContaining({
      credentials: 'same-origin',
      headers: expect.objectContaining({
        'X-Kapsora-App': 'provider',
        'X-Access-Purpose': 'OWN_STATEMENT',
      }),
    }),
  );
  expect(createURL).toHaveBeenCalledTimes(1);
  expect(click).toHaveBeenCalledTimes(1);
  expect(await screen.findByText('Dosya indirme işlemi başlatıldı.')).toBeInTheDocument();
  await user.click(screen.getByTestId('statement-export-request'));
  expect(screen.queryByTestId('statement-export-watermark')).toBeNull();
});

it('recovers from a failed body read only after a new explicit download click', async () => {
  const { services, user } = await openStatement();
  const minted = vi.spyOn(services.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  const fetchBytes = vi
    .fn()
    .mockResolvedValueOnce({
      ok: true,
      blob: () => Promise.reject(new Error('private body failure')),
    })
    .mockResolvedValueOnce(new Response('synthetic,csv\n', { status: 200 }));
  vi.stubGlobal('fetch', fetchBytes);
  const createURL = vi.fn(() => 'blob:statement');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  await user.click(screen.getByTestId('statement-export-download'));
  expect(await screen.findByRole('alert')).toHaveTextContent('Dosya indirilemedi');
  expect(screen.getByTestId('statement-export-download')).toHaveTextContent(
    'İndirmeyi yeniden dene',
  );
  expect(screen.queryByTestId('statement-export-watermark')).toBeNull();
  expect(createURL).not.toHaveBeenCalled();
  expect(minted).toHaveBeenCalledTimes(1);
  await user.click(screen.getByTestId('statement-export-download'));
  expect(await screen.findByTestId('statement-export-watermark')).toHaveTextContent(
    'synthetic statement mark',
  );
  expect(minted).toHaveBeenCalledTimes(2);
  expect(fetchBytes).toHaveBeenCalledTimes(2);
});
