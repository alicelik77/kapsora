// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import type { Export, ExportDownload, ExportPage } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer();
const ready: Export = {
  id: '00000000-0000-4000-8000-000000000777',
  kind: 'SETTLEMENTS',
  status: 'READY',
  format: 'CSV',
  parameters: {},
  requestedAt: '2026-11-01T12:00:00Z',
  createdAt: '2026-11-01T12:00:00Z',
  expiresAt: '2026-11-30T12:00:00Z',
  requestedBy: '00000000-0000-4000-8000-000000000111',
  rowCount: 1,
  rowVersion: 1,
  downloadCount: 0,
  watermark: 'synthetic watermark',
};
const link = (url: string): ExportDownload => ({
  url,
  method: 'GET',
  expiresAt: '2026-11-10T12:00:00Z',
  downloadCount: 1,
  watermark: 'synthetic watermark',
});
const localURL = `/api/v1/documents/${ready.id}/bytes`;
const list: ExportPage = { items: [ready], nextCursor: null };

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

async function open(configure: (services: ReturnType<typeof createServices>) => void) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.report, 'listExports').mockResolvedValue(list);
  configure(services);
  const view = render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/billing/exports'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  expect(await screen.findByTestId('download-export')).toBeInTheDocument();
  return { services, user, view };
}

async function start(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByTestId('download-export'));
  const dialog = await screen.findByTestId('download-purpose');
  await user.selectOptions(within(dialog).getByRole('combobox'), 'AUDIT');
  await user.click(screen.getByTestId('download-confirm'));
}

it.each(['scope', 'actor'] as const)(
  'ignores a late signed URL after a same-tick %s change',
  async (change) => {
    let resolveLink!: (value: ExportDownload) => void;
    const opened = vi.spyOn(window, 'open').mockImplementation(() => null);
    const { services, user } = await open((client) => {
      vi.spyOn(client.ops.report, 'downloadExport').mockImplementation(
        () =>
          new Promise<ExportDownload>((resolve) => {
            resolveLink = resolve;
          }),
      );
    });
    await start(user);
    await waitFor(() => expect(resolveLink).toBeDefined());
    const state = services.store.getState();
    expect(state.activeTenant!.scopes?.length ?? 0).toBeGreaterThan(0);
    await act(async () => {
      if (change === 'scope')
        services.store.setState({ activeTenant: { ...state.activeTenant!, scopes: [] } });
      else services.store.setState({ session: { ...state.session!, actorId: 'different-actor' } });
      resolveLink(link('https://example.test/signed-file'));
    });
    expect(opened).not.toHaveBeenCalled();
    expect(screen.queryByTestId('export-watermark')).toBeNull();
    expect(screen.queryByTestId('download-purpose')).toBeNull();
  },
);

it('does not turn a late byte response into a download after tenant context changes', async () => {
  let resolveBytes!: (response: Response) => void;
  const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  const createURL = vi.fn(() => 'blob:test');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  const { services, user } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  vi.stubGlobal(
    'fetch',
    vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          resolveBytes = resolve;
        }),
    ),
  );
  await start(user);
  await waitFor(() => expect(resolveBytes).toBeDefined());
  const active = services.store.getState().activeTenant!;
  await act(async () =>
    services.store.setState({
      activeTenant: {
        ...active,
        tenant: { ...active.tenant, id: '00000000-0000-4000-8000-000000000999' },
      },
    }),
  );
  await act(async () => resolveBytes(new Response(new Blob(['private bytes']), { status: 200 })));
  expect(clicked).not.toHaveBeenCalled();
  expect(createURL).not.toHaveBeenCalled();
  expect(screen.queryByTestId('export-watermark')).toBeNull();
});

it('discards bytes that arrive after the page unmounts', async () => {
  let resolveBytes!: (response: Response) => void;
  const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  const createURL = vi.fn(() => 'blob:test');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  const { user, view } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  vi.stubGlobal(
    'fetch',
    vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          resolveBytes = resolve;
        }),
    ),
  );
  await start(user);
  await waitFor(() => expect(resolveBytes).toBeDefined());
  view.unmount();
  await act(async () => resolveBytes(new Response(new Blob(['private bytes']), { status: 200 })));
  expect(clicked).not.toHaveBeenCalled();
  expect(createURL).not.toHaveBeenCalled();
});

it('shows byte failures and retries only after another explicit confirmation', async () => {
  const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  Object.defineProperty(URL, 'createObjectURL', {
    configurable: true,
    value: vi.fn(() => 'blob:test'),
  });
  Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });
  const { user, services } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  const fetchBytes = vi
    .fn()
    .mockResolvedValueOnce(new Response('forbidden', { status: 403 }))
    .mockResolvedValueOnce(new Response('unavailable', { status: 503 }))
    .mockRejectedValueOnce(new Error('network offline'))
    .mockResolvedValueOnce(new Response('csv bytes', { status: 200 }));
  vi.stubGlobal('fetch', fetchBytes);
  await start(user);
  for (const message of [
    'Bu dosyaya erişim reddedildi.',
    'Dosya indirilemedi.',
    'Dosya indirilemedi.',
  ]) {
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent(message));
    expect(screen.queryByTestId('export-watermark')).toBeNull();
    expect(clicked).not.toHaveBeenCalled();
    expect(screen.queryByText('Dosya indirme işlemi başlatıldı.')).toBeNull();
    await user.click(screen.getByTestId('download-retry'));
    const dialog = await screen.findByTestId('download-purpose');
    expect(within(dialog).getByRole('combobox')).toHaveValue('AUDIT');
    await user.click(screen.getByTestId('download-confirm'));
  }
  await waitFor(() => expect(clicked).toHaveBeenCalledTimes(1));
  expect(screen.getByTestId('export-watermark')).toHaveTextContent('synthetic watermark');
  expect(await screen.findByText('Dosya indirme işlemi başlatıldı.')).toBeInTheDocument();
  expect(fetchBytes).toHaveBeenCalledTimes(4);
  expect(fetchBytes.mock.calls[3]?.[1]?.headers).toEqual(
    expect.objectContaining({
      'X-Tenant-ID': services.store.getState().activeTenant?.tenant.id,
      'X-Kapsora-App': 'backoffice',
      'X-Access-Purpose': 'AUDIT',
    }),
  );
  const createURL = URL.createObjectURL as ReturnType<typeof vi.fn>;
  const blob = createURL.mock.calls[0]?.[0] as Blob;
  expect(blob.size).toBe(9);
  const bytes = await new Promise<string>((resolve) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.readAsText(blob);
  });
  expect(bytes).toBe('csv bytes');
});

it('does not issue a second audit request for a repeated confirmation before the first settles', async () => {
  let resolveLink!: (value: ExportDownload) => void;
  vi.spyOn(window, 'open').mockImplementation(() => null);
  const { user, services } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockImplementation(
      () =>
        new Promise<ExportDownload>((resolve) => {
          resolveLink = resolve;
        }),
    );
  });
  await user.click(screen.getByTestId('download-export'));
  const dialog = await screen.findByTestId('download-purpose');
  await user.selectOptions(within(dialog).getByRole('combobox'), 'AUDIT');
  const confirm = screen.getByTestId('download-confirm');
  await act(async () => {
    confirm.click();
    confirm.click();
  });
  expect(services.ops.report.downloadExport).toHaveBeenCalledTimes(1);
  await act(async () => resolveLink(link('https://example.test/signed-file')));
});

it('blocks download until the reader chooses a purpose', async () => {
  const { user, services } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  await user.click(screen.getByTestId('download-export'));
  await user.click(screen.getByTestId('download-confirm'));
  expect(screen.getByTestId('download-purpose')).toHaveTextContent('İndirmenin amacını seçin');
  expect(services.ops.report.downloadExport).not.toHaveBeenCalled();
});

it('does not let an old completion close a newer context dialog', async () => {
  let resolveOld!: (value: ExportDownload) => void;
  const opened = vi.spyOn(window, 'open').mockImplementation(() => null);
  const { user, services } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockImplementation(
      () =>
        new Promise<ExportDownload>((resolve) => {
          resolveOld = resolve;
        }),
    );
  });
  await start(user);
  await waitFor(() => expect(resolveOld).toBeDefined());
  const active = services.store.getState().activeTenant!;
  await act(async () => services.store.setState({ activeTenant: { ...active, scopes: [] } }));
  await user.click(await screen.findByTestId('download-export'));
  expect(screen.getByTestId('download-purpose')).toBeInTheDocument();
  await act(async () => resolveOld(link('https://example.test/old-signed-file')));
  expect(screen.getByTestId('download-purpose')).toBeInTheDocument();
  expect(opened).not.toHaveBeenCalled();
});

it('shows a safe retry when reading a successful response body fails', async () => {
  const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  const createURL = vi.fn(() => 'blob:test');
  Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createURL });
  const { user } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue({
      ok: true,
      blob: () => Promise.reject(new Error('synthetic secret in body error')),
    }),
  );
  await start(user);
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Dosya indirilemedi.'));
  expect(screen.getByRole('alert')).not.toHaveTextContent('synthetic secret');
  expect(screen.getByTestId('download-retry')).toBeInTheDocument();
  expect(createURL).not.toHaveBeenCalled();
  expect(clicked).not.toHaveBeenCalled();
  expect(screen.queryByTestId('export-watermark')).toBeNull();
});

it('shows a safe retry if opening a remote signed link fails', async () => {
  vi.spyOn(window, 'open').mockImplementation(() => {
    throw new Error('synthetic signed URL marker');
  });
  const { user } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(
      link('https://example.test/signed-file'),
    );
  });
  await start(user);
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Dosya indirilemedi.'));
  expect(screen.getByRole('alert')).not.toHaveTextContent('synthetic signed URL marker');
  expect(screen.queryByTestId('export-watermark')).toBeNull();
  expect(screen.getByTestId('download-retry')).toBeInTheDocument();
});

it('revokes a created blob URL if the browser download click fails', async () => {
  const revoke = vi.fn();
  Object.defineProperty(URL, 'createObjectURL', {
    configurable: true,
    value: vi.fn(() => 'blob:test'),
  });
  Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revoke });
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {
    throw new Error('click refused');
  });
  const { user } = await open((client) => {
    vi.spyOn(client.ops.report, 'downloadExport').mockResolvedValue(link(localURL));
  });
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue(new Response(new Blob(['csv bytes']), { status: 200 })),
  );
  await start(user);
  await waitFor(() => expect(revoke).toHaveBeenCalledWith('blob:test'));
  expect(screen.queryByTestId('export-watermark')).toBeNull();
  expect(screen.getByTestId('download-retry')).toBeInTheDocument();
});
