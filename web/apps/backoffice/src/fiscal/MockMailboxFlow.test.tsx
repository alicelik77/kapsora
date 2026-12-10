// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import {
  ApiError,
  type FiscalMockEntry,
  type FiscalMockMailbox,
  type FiscalMockRun,
  type Document,
} from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer();
const providerId = '11111111-1111-4111-8111-111111111111';
const mailboxId = '33333333-3333-4333-8333-333333333333';
const documentId = '22222222-2222-4222-8222-222222222222';
const inboxId = '44444444-4444-4444-8444-444444444444';
const fixture = {
  key: 'sample-a',
  sha256: 'a'.repeat(64),
  xmlUuid: '55555555-5555-4555-8555-555555555555',
  syntheticReceivedAt: '2026-11-12T08:00:00Z',
};
const mailbox = (): FiscalMockMailbox => ({
  id: mailboxId,
  providerOrganizationId: providerId,
  fixtureSet: 'synthetic-v1',
  fixtureVersion: 1,
  enabled: true,
  committedSequence: 0,
  rowVersion: 1,
  createdAt: '2026-11-12T08:00:00Z',
  updatedAt: '2026-11-12T08:00:00Z',
});
const entry = (): FiscalMockEntry => ({
  id: '66666666-6666-4666-8666-666666666666',
  mailboxId,
  envelopeId: '77777777-7777-4777-8777-777777777777',
  documentId,
  xmlUuid: fixture.xmlUuid,
  sequence: 1,
  sha256: fixture.sha256,
  fixtureKey: fixture.key,
  outcome: 'REGISTERED',
  attemptCount: 0,
  syntheticReceivedAt: fixture.syntheticReceivedAt,
});
const cleanDocument = {
  id: documentId,
  originalFilename: 'sample-a.xml',
  contentType: 'application/xml',
  ownerOrganizationId: providerId,
  sha256: fixture.sha256,
  scanStatus: 'CLEAN',
  downloadable: true,
} as Document;

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

async function open(
  path: string,
  configure: (services: ReturnType<typeof createServices>) => void,
  permissions = [
    'fiscal.mock.manage',
    'fiscal.edocument.read',
    'fiscal.edocument.import',
    'document.read',
    'document.upload',
    'provider.read',
  ],
) {
  api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.memberships[0]!.permissions = permissions;
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.fiscalMock, 'capability').mockResolvedValue({
    enabled: true,
    fixtureSet: 'synthetic-v1',
    fixtureVersion: 1,
    fixtures: [fixture],
  });
  vi.spyOn(services.ops.fiscalMock, 'list').mockResolvedValue({
    items: [mailbox()],
    nextCursor: null,
  });
  vi.spyOn(services.ops.fiscalMock, 'history').mockResolvedValue({ items: [], nextCursor: null });
  vi.spyOn(services.ops.providers, 'list').mockResolvedValue({
    items: [
      {
        id: providerId,
        tenantOrganizationId: providerId,
        organizationName: 'Provider One',
        providerType: 'OTHER',
        rowVersion: 1,
        status: 'ACTIVE',
      },
    ],
  });
  vi.spyOn(services.ops.documents, 'list').mockResolvedValue({
    items: [cleanDocument],
    nextCursor: null,
  });
  configure(services);
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  return { user, services, history };
}

it('gates mailbox creation on enabled capability and lets the operator choose a provider', async () => {
  const { user, services } = await open('/fiscal/mock-mailboxes', (services) => {
    vi.spyOn(services.ops.fiscalMock, 'create').mockResolvedValue(mailbox());
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [] },
      etag: '"1"',
    });
  });
  expect(
    await screen.findByText('Yalnızca sentetik simülatör.', { exact: false }),
  ).toBeInTheDocument();
  expect(services.ops.fiscalMock.create).not.toHaveBeenCalled();
  await user.selectOptions(screen.getByRole('combobox', { name: 'Sağlayıcı' }), providerId);
  await user.click(screen.getByRole('button', { name: 'Sentetik posta kutusu oluştur' }));
  await waitFor(() =>
    expect(services.ops.fiscalMock.create).toHaveBeenCalledWith(
      expect.any(String),
      providerId,
      expect.any(String),
    ),
  );
  expect(await screen.findByRole('heading', { name: 'Sentetik posta kutusu' })).toBeInTheDocument();
  expect(services.ops.fiscalMock.get).toHaveBeenCalledWith(expect.any(String), mailboxId);
});

it('keeps disabled runtime and read failure distinct from an empty mailbox list', async () => {
  const { services } = await open('/fiscal/mock-mailboxes', (services) => {
    vi.spyOn(services.ops.fiscalMock, 'capability').mockResolvedValue({
      enabled: false,
      fixtureSet: 'synthetic-v1',
      fixtureVersion: 1,
      fixtures: [],
    });
  });
  expect(
    await screen.findByText('Sentetik posta kutusu bu ortamda kullanılamıyor.'),
  ).toBeInTheDocument();
  expect(screen.queryByText('Erişilebilir sentetik posta kutusu yok.')).toBeNull();
  expect(services.ops.fiscalMock.list).not.toHaveBeenCalled();
});

it('keeps a manage-and-read checker view read-only without fiscal import permission', async () => {
  const { services } = await open(
    `/fiscal/mock-mailboxes/${mailboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
        data: { mailbox: mailbox(), entries: [entry()] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscalMock, 'poll');
      vi.spyOn(services.ops.fiscalMock, 'enroll');
      vi.spyOn(services.ops.fiscalMock, 'setEnabled');
    },
    ['fiscal.mock.manage', 'fiscal.edocument.read', 'document.read', 'provider.read'],
  );
  expect(await screen.findByText('Kayıtlı')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Bir sayfa yokla' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Seçili örneği ekle' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Posta kutusunu devre dışı bırak' })).toBeNull();
  expect(services.ops.fiscalMock.poll).not.toHaveBeenCalled();
  expect(services.ops.fiscalMock.enroll).not.toHaveBeenCalled();
  expect(services.ops.fiscalMock.setEnabled).not.toHaveBeenCalled();
});

it('enrolls only a selected CLEAN matching source, then polls explicitly into the review inbox', async () => {
  let current = mailbox();
  let entries: FiscalMockEntry[] = [];
  const { user, services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockImplementation(async () => ({
      data: { mailbox: current, entries },
      etag: `"${current.rowVersion}"`,
    }));
    vi.spyOn(services.ops.fiscalMock, 'enroll').mockImplementation(async () => {
      entries = [entry()];
      current = { ...current, rowVersion: 2 };
      return entries[0]!;
    });
    vi.spyOn(services.ops.fiscalMock, 'poll').mockImplementation(async () => {
      entries = [{ ...entry(), outcome: 'IMPORTED', inboxId }];
      current = { ...current, rowVersion: 3, committedSequence: 1 };
      return {
        id: '88888888-8888-4888-8888-888888888888',
        mailboxId,
        mailboxVersion: 2,
        pageSize: 10,
        startingSequence: 0,
        endingSequence: 1,
        status: 'COMPLETE',
        leaseExpiresAt: '2026-11-12T08:01:00Z',
        createdAt: '2026-11-12T08:00:00Z',
      } as FiscalMockRun;
    });
  });
  expect(await screen.findByText('Henüz örnek eklenmedi.')).toBeInTheDocument();
  expect(services.ops.fiscalMock.enroll).not.toHaveBeenCalled();
  expect(services.ops.fiscalMock.poll).not.toHaveBeenCalled();
  await user.selectOptions(screen.getByRole('combobox', { name: 'Sentetik örnek' }), fixture.key);
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Eşleşen TEMİZ belge' }),
    documentId,
  );
  await user.click(screen.getByRole('button', { name: 'Seçili örneği ekle' }));
  await waitFor(() =>
    expect(services.ops.fiscalMock.enroll).toHaveBeenCalledWith(
      expect.any(String),
      mailboxId,
      '"1"',
      fixture.key,
      documentId,
      expect.any(String),
    ),
  );
  expect(await screen.findByText('Kayıtlı')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Bir sayfa yokla' }));
  await waitFor(() =>
    expect(services.ops.fiscalMock.poll).toHaveBeenCalledWith(
      expect.any(String),
      mailboxId,
      '"2"',
      10,
      expect.any(String),
    ),
  );
  expect(
    await screen.findByRole('link', { name: 'Doğrulanmamış inceleme kaydını aç' }),
  ).toHaveAttribute('href', `/fiscal/inbox/${inboxId}`);
  expect(screen.getByText('Simülatör alınma zamanı:', { exact: false })).toBeInTheDocument();
});

it('changes enabled state with the current mailbox ETag', async () => {
  let current = mailbox();
  const { user, services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockImplementation(async () => ({
      data: { mailbox: current, entries: [] },
      etag: `"${current.rowVersion}"`,
    }));
    vi.spyOn(services.ops.fiscalMock, 'setEnabled').mockImplementation(
      async (_tenant, _id, _etag, enabled) => {
        current = { ...current, enabled, rowVersion: current.rowVersion + 1 };
        return { data: current, etag: `"${current.rowVersion}"` };
      },
    );
  });
  await user.click(await screen.findByRole('button', { name: 'Posta kutusunu devre dışı bırak' }));
  await waitFor(() =>
    expect(services.ops.fiscalMock.setEnabled).toHaveBeenCalledWith(
      expect.any(String),
      mailboxId,
      '"1"',
      false,
    ),
  );
  await user.click(await screen.findByRole('button', { name: 'Posta kutusunu etkinleştir' }));
  await waitFor(() =>
    expect(services.ops.fiscalMock.setEnabled).toHaveBeenCalledWith(
      expect.any(String),
      mailboxId,
      '"2"',
      true,
    ),
  );
});

it('hides mailbox entries after permission loss and does not replay them as an empty result', async () => {
  const { user, services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [entry()] },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalMock, 'poll').mockRejectedValue(
      new ApiError({
        type: 'about:blank',
        code: 'PERMISSION_DENIED',
        title: 'Denied',
        status: 403,
        traceId: '',
      }),
    );
  });
  expect(await screen.findByText('Kayıtlı')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Bir sayfa yokla' }));
  await waitFor(() => expect(screen.queryByText('Kayıtlı')).toBeNull());
  expect(screen.queryByText('Henüz örnek eklenmedi.')).toBeNull();
  expect(services.ops.fiscalMock.poll).toHaveBeenCalledTimes(1);
});

it('hides cached mailbox entries when a history read loses authority', async () => {
  let revoked = false;
  const { services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [entry()] },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalMock, 'history').mockImplementation(async () => {
      if (revoked)
        throw new ApiError({
          type: 'about:blank',
          code: 'PERMISSION_DENIED',
          title: 'Denied',
          status: 403,
          traceId: '',
        });
      return { items: [], nextCursor: null };
    });
  });
  expect(await screen.findByText('Kayıtlı')).toBeInTheDocument();
  revoked = true;
  await services.queryClient.invalidateQueries({ queryKey: ['fiscal-mock-history'] });
  await waitFor(() => expect(screen.queryByText('Kayıtlı')).toBeNull());
  expect(screen.queryByText('Henüz örnek eklenmedi.')).toBeNull();
});

it('labels duplicate, conflict and retry-pending outcomes as simulator states', async () => {
  const outcomes: FiscalMockEntry[] = [
    { ...entry(), id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', outcome: 'DUPLICATE', inboxId },
    {
      ...entry(),
      id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
      sequence: 2,
      outcome: 'CONFLICT',
      safeErrorCode: 'ETTN_HASH_CONFLICT',
    },
    {
      ...entry(),
      id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
      sequence: 3,
      outcome: 'RETRY_PENDING',
      nextEligibleAt: '2099-01-01T00:00:00Z',
    },
  ];
  await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: outcomes },
      etag: '"1"',
    });
  });
  expect(await screen.findByText('Yinelenen')).toBeInTheDocument();
  expect(screen.getByText('Çakışma')).toBeInTheDocument();
  expect(screen.getByText('Yeniden deneme bekliyor')).toBeInTheDocument();
  expect(screen.getByText('ETTN_HASH_CONFLICT')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Getirmeyi yeniden dene' })).toBeDisabled();
  expect(screen.getByText(/Yeniden deneme .* sonrasında yapılabilir/)).toBeInTheDocument();
});

it('uses a fresh retry key after a failed poll and keeps the recovery action explicit', async () => {
  let failed = false;
  const completed: FiscalMockRun = {
    id: '88888888-8888-4888-8888-888888888888',
    mailboxId,
    mailboxVersion: 1,
    pageSize: 10,
    startingSequence: 0,
    endingSequence: 1,
    status: 'COMPLETE',
    leaseExpiresAt: '2026-11-12T08:01:00Z',
    createdAt: '2026-11-12T08:00:00Z',
  };
  const { user, services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [entry()] },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalMock, 'history').mockImplementation(async () => ({
      items: failed
        ? [
            {
              id: '99999999-9999-4999-8999-999999999999',
              action: 'RUN_FAIL',
              actorId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
              fixtureSet: 'synthetic-v1',
              fixtureVersion: 1,
              observedAt: '2026-11-12T08:00:01Z',
            },
          ]
        : [],
      nextCursor: null,
    }));
    vi.spyOn(services.ops.fiscalMock, 'poll').mockImplementation(async () => {
      failed = true;
      throw new ApiError({
        type: 'about:blank',
        code: 'FISCAL_MOCK_TRANSPORT_UNAVAILABLE',
        title: 'Unavailable',
        status: 503,
        traceId: '',
      });
    });
    vi.spyOn(services.ops.fiscalMock, 'retry').mockResolvedValue(completed);
  });
  await user.click(await screen.findByRole('button', { name: 'Bir sayfa yokla' }));
  expect(await screen.findByRole('button', { name: 'Getirmeyi yeniden dene' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Bir sayfa yokla' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Getirmeyi yeniden dene' }));
  await waitFor(() => expect(services.ops.fiscalMock.retry).toHaveBeenCalledTimes(1));
  const pollKey = vi.mocked(services.ops.fiscalMock.poll).mock.calls[0]?.[4];
  const retryKey = vi.mocked(services.ops.fiscalMock.retry).mock.calls[0]?.[4];
  expect(pollKey).toBeTruthy();
  expect(retryKey).toBeTruthy();
  expect(retryKey).not.toBe(pollKey);
});

it('does not apply a late mailbox A poll to mailbox B on the same route', async () => {
  const otherId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  let resolvePoll: (run: FiscalMockRun) => void = () => {};
  const pending = new Promise<FiscalMockRun>((resolve) => {
    resolvePoll = resolve;
  });
  const { user, history } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockImplementation(async (_tenant, id) => ({
      data: {
        mailbox: {
          ...mailbox(),
          id,
          providerOrganizationId:
            id === otherId ? 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb' : providerId,
        },
        entries: [],
      },
      etag: '"1"',
    }));
    vi.spyOn(services.ops.fiscalMock, 'poll').mockImplementation(async () => pending);
  });
  await user.click(await screen.findByRole('button', { name: 'Bir sayfa yokla' }));
  history.push(`/fiscal/mock-mailboxes/${otherId}`);
  expect(await screen.findByText(/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb/)).toBeInTheDocument();
  resolvePoll({
    id: '88888888-8888-4888-8888-888888888888',
    mailboxId,
    mailboxVersion: 1,
    pageSize: 10,
    startingSequence: 0,
    endingSequence: 1,
    status: 'COMPLETE',
    leaseExpiresAt: '2026-11-12T08:01:00Z',
    createdAt: '2026-11-12T08:00:00Z',
  });
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Bir sayfa yokla' })).toBeEnabled(),
  );
  expect(screen.queryByText(/Çalıştırma tamamlandı/)).toBeNull();
});

it('uploads exact fixture bytes through the scanner before enabling enrollment', async () => {
  const { user, services } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [] },
      etag: '"1"',
    });
    vi.spyOn(services.ops.documents, 'list').mockResolvedValue({ items: [], nextCursor: null });
    vi.spyOn(services.ops.documents, 'createUpload').mockResolvedValue({
      document: cleanDocument,
      upload: {
        url: '/api/v1/documents/local-upload',
        method: 'PUT',
        headers: {},
        expiresAt: '2026-11-12T23:00:00Z',
      },
    });
    vi.spyOn(services.ops.documents, 'completeUpload').mockResolvedValue({
      data: { ...cleanDocument, scanStatus: 'PENDING', downloadable: false },
      etag: '"1"',
    });
    vi.spyOn(services.ops.documents, 'get').mockResolvedValue({ data: cleanDocument, etag: '"2"' });
    vi.spyOn(services.ops.fiscalMock, 'enroll');
  });
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(null, { status: 200 }));
  Object.defineProperty(globalThis.crypto, 'subtle', {
    configurable: true,
    value: { digest: async () => new Uint8Array(32).fill(0xaa).buffer },
  });
  await user.selectOptions(
    await screen.findByRole('combobox', { name: 'Sentetik örnek' }),
    fixture.key,
  );
  expect(screen.getByRole('button', { name: 'Seçili örneği ekle' })).toBeDisabled();
  await user.upload(
    screen.getByLabelText('Aynı örnek XML dosyası'),
    new File(['<Invoice/>'], 'sample-a.xml', { type: 'application/xml' }),
  );
  await user.click(screen.getByRole('button', { name: 'Tarama için yükle' }));
  expect(await screen.findByText('Tarama durumu: CLEAN')).toBeInTheDocument();
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Seçili örneği ekle' })).toBeEnabled(),
  );
  expect(services.ops.documents.createUpload).toHaveBeenCalledWith(
    expect.any(String),
    expect.objectContaining({ ownerOrganizationId: providerId }),
  );
  expect(services.ops.fiscalMock.enroll).not.toHaveBeenCalled();
});

it('keeps wall UTC separate and advances only this mailbox test clock to an explicit reminder', async () => {
  const advanced = vi.fn();
  const { user } = await open(`/fiscal/mock-mailboxes/${mailboxId}`, (services) => {
    vi.spyOn(services.ops.fiscalMock, 'get').mockResolvedValue({
      data: { mailbox: mailbox(), entries: [{ ...entry(), inboxId, outcome: 'IMPORTED' }] },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalMock, 'clock').mockResolvedValue({
      data: {
        mailboxId,
        currentUtc: '2026-11-12T08:00:00Z',
        effectiveAt: '2026-11-12T08:00:00Z',
        advancedTo: '2026-11-12T08:00:00Z',
        rowVersion: 1,
      },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalResponse, 'timeline').mockResolvedValue({
      data: {
        id: '99999999-9999-4999-8999-999999999999',
        inboxId,
        mailboxId,
        entryId: entry().id,
        workItemId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
        policyVersion: 1,
        receivedAt: '2026-11-12T08:00:00Z',
        reminderAt: '2026-11-19T08:00:00Z',
        dueAt: '2026-11-20T08:00:00Z',
        rowVersion: 1,
      },
      etag: '"1"',
    });
    vi.spyOn(services.ops.fiscalMock, 'advanceClock').mockImplementation(
      async (_tenant, _mailbox, etag, key, toUtc) => {
        advanced(etag, key, toUtc);
        return {
          data: {
            mailboxId,
            currentUtc: '2026-11-12T08:00:00Z',
            effectiveAt: toUtc,
            advancedTo: toUtc,
            rowVersion: 2,
          },
          etag: '"2"',
        };
      },
    );
  });
  await user.click(await screen.findByRole('button', { name: 'Test zamanını aç' }));
  expect(await screen.findByText(/Güncel UTC sistem zamanı/)).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Ticari yanıt kaynağı'), inboxId);
  await user.click(await screen.findByRole('button', { name: 'Hatırlatmaya ilerlet' }));
  expect(advanced).toHaveBeenCalledWith('"1"', expect.any(String), '2026-11-19T08:00:00Z');
  expect(await screen.findByText(/Posta kutusu etkin test zamanı/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Hatırlatmaya ilerlet' })).toBeDisabled();
});

it('lets a read-only mailbox checker view the test clock without advancing it', async () => {
  const { user, services } = await open(
    `/fiscal/mock-mailboxes/${mailboxId}`,
    (ops) => {
      vi.spyOn(ops.ops.fiscalMock, 'get').mockResolvedValue({
        data: { mailbox: mailbox(), entries: [{ ...entry(), inboxId, outcome: 'IMPORTED' }] },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscalMock, 'clock').mockResolvedValue({
        data: {
          mailboxId,
          currentUtc: '2026-11-12T08:00:00Z',
          effectiveAt: '2026-11-12T08:00:00Z',
          advancedTo: '2026-11-12T08:00:00Z',
          rowVersion: 1,
        },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscalMock, 'advanceClock');
    },
    ['fiscal.mock.manage', 'fiscal.edocument.read'],
  );
  await user.click(await screen.findByRole('button', { name: 'Test zamanını aç' }));
  expect(await screen.findByText(/Güncel UTC sistem zamanı/)).toBeInTheDocument();
  expect(
    screen.getByText('Zamanı ilerletmek için mali içe aktarma izni gerekir.'),
  ).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Hatırlatmaya ilerlet' })).toBeNull();
  expect(services.ops.fiscalMock.advanceClock).not.toHaveBeenCalled();
});
