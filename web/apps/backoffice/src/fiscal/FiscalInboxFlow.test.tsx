// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import {
  ApiError,
  type Document,
  type FiscalInboxItem,
  type FiscalInvoiceCandidatePage,
  type FiscalXMLEvidence,
  type FiscalXMLValidationView,
  type FiscalSignatureEvidence,
  type FiscalSignatureCapability,
  type FiscalRevocationEvidence,
  type FiscalSignatureVerificationView,
  type FiscalMockResponse,
  type Invoice,
  type Provider,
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
const documentId = '22222222-2222-4222-8222-222222222222';
const inboxId = '33333333-3333-4333-8333-333333333333';
const invoiceId = '44444444-4444-4444-8444-444444444444';
const cleanDocument = {
  id: documentId,
  originalFilename: 'invoice.xml',
  contentType: 'application/xml',
  ownerOrganizationId: providerId,
  scanStatus: 'CLEAN',
  downloadable: true,
} as Document;
const provider = {
  tenantOrganizationId: providerId,
  organizationName: 'Provider One',
  status: 'ACTIVE',
} as Provider;
const invoice = {
  id: invoiceId,
  invoiceNumber: 'A-42',
  invoiceDate: '2026-11-01',
  currencyCode: 'TRY',
  payableAmount: '100.00',
  rowVersion: 3,
  providerOrganizationId: providerId,
  source: 'MANUAL',
  status: 'DRAFT',
} as Invoice;
const candidatePage = (version = 1): FiscalInvoiceCandidatePage => ({
  inboxRowVersion: version,
  multiplicity: 'ONE',
  items: [
    {
      id: invoice.id,
      rowVersion: invoice.rowVersion,
      invoiceNumber: invoice.invoiceNumber,
      invoiceDate: invoice.invoiceDate,
      currencyCode: invoice.currencyCode,
      payableAmount: invoice.payableAmount,
      numberMatches: true,
      dateMatches: true,
      alreadyLinked: false,
      associationEligible: true,
    },
  ],
  nextCursor: null,
});
const xmlEvidence: FiscalXMLEvidence = {
  id: '99999999-9999-4999-8999-999999999999',
  checkedBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
  checkedAt: '2026-11-12T10:00:00Z',
  rawSha256: 'a'.repeat(64),
  xsd: 'PASS',
  rules: 'UNAVAILABLE',
  signature: 'NOT_CHECKED',
  engineVersion: 'local-1',
  policyVersion: 'public-1',
  schemaManifestSha256: 'b'.repeat(64),
  schemaArchiveSha256: 'c'.repeat(64),
};
const signatureEvidence: FiscalSignatureEvidence = {
  id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
  checkedBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
  checkedAt: '2026-11-12T10:00:00Z',
  rawSha256: 'a'.repeat(64),
  integrity: 'PASS',
  signer: 'PASS',
  revocation: 'NOT_CHECKED',
  trustDomain: 'SYNTHETIC_TEST',
  engineVersion: 'test-1',
  policyVersion: 'synthetic-1',
  policySha256: 'b'.repeat(64),
  rootSha256: 'c'.repeat(64),
  allowedSignerSha256: 'd'.repeat(64),
  fixtureKey: 'signed-invoice-v1',
  fixtureSha256: 'e'.repeat(64),
  evaluationAt: '2026-01-01T00:00:00Z',
};
const revocationCapability: FiscalSignatureCapability['revocation'] = {
  enabled: false,
  fixtureKey: 'signed-invoice-v2',
  fixtureSha256: 'f'.repeat(64),
  evaluationTime: '2026-11-12T12:00:00Z',
  maxCrlBytes: 700 << 10,
  signedInvoiceUrl: '/api/v1/fiscal/signature-fixtures/signed-invoice-v2',
  goodCRLUrl: '/api/v1/fiscal/signature-fixtures/good-crl-v2',
  revokedCRLUrl: '/api/v1/fiscal/signature-fixtures/revoked-crl-v2',
  policy: {
    id: 'synthetic-v2',
    version: '2',
    trustDomain: 'SYNTHETIC_TEST',
    rootSha256: 'a'.repeat(64),
    allowedSignerSha256: 'b'.repeat(64),
    evaluationTime: '2026-11-12T12:00:00Z',
    policySha256: 'c'.repeat(64),
  },
};
const signatureV2: FiscalSignatureEvidence = {
  ...signatureEvidence,
  id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee',
  fixtureKey: 'signed-invoice-v2',
  fixtureSha256: revocationCapability.fixtureSha256,
  policySha256: revocationCapability.policy.policySha256,
  evaluationAt: revocationCapability.evaluationTime,
};
const crlEvidence: FiscalRevocationEvidence = {
  id: 'ffffffff-ffff-4fff-8fff-ffffffffffff',
  signatureEvidenceId: signatureV2.id,
  rawSha256: signatureV2.rawSha256,
  policySha256: signatureV2.policySha256,
  issuerSha256: '1'.repeat(64),
  leafSha256: '2'.repeat(64),
  crlSha256: '3'.repeat(64),
  engineVersion: 'crl-test-1',
  policyVersion: '2',
  evaluationAt: signatureV2.evaluationAt,
  thisUpdate: '2026-11-11T12:00:00Z',
  nextUpdate: '2026-11-13T12:00:00Z',
  outcome: 'GOOD',
  checkedBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
  checkedAt: '2026-11-12T12:00:00Z',
};
const mockResponse = (
  actorId: string,
  status: FiscalMockResponse['status'] = 'DRAFT',
): FiscalMockResponse => ({
  id: '99999999-9999-4999-8999-999999999999',
  inboxId,
  mailboxId: '88888888-8888-4888-8888-888888888888',
  entryId: '77777777-7777-4777-8777-777777777777',
  providerOrganizationId: providerId,
  sourceSha256: 'a'.repeat(64),
  fixtureSet: 'synthetic-v1',
  fixtureVersion: 1,
  policyVersion: 1,
  status,
  decision: 'REJECT',
  reasonCode: 'WRONG_AMOUNT',
  reasonText: 'Tutar uyuşmuyor',
  contentRevision: 1,
  submittedRevision: status === 'DRAFT' ? null : 1,
  creatorId: actorId,
  submitterId: status === 'DRAFT' ? null : actorId,
  checkerId: null,
  rowVersion: status === 'DRAFT' ? 1 : 2,
  createdAt: '2026-11-12T10:00:00Z',
  updatedAt: '2026-11-12T10:00:00Z',
  receiptId: null,
  acknowledgedAt: null,
  attemptCount: 0,
  nextEligibleAt: null,
});
const item = (): FiscalInboxItem => ({
  id: inboxId,
  documentId,
  providerOrganizationId: providerId,
  xmlUuid: '55555555-5555-4555-8555-555555555555',
  rawSha256: 'a'.repeat(64),
  invoiceNumber: 'A-42',
  issueDate: '2026-11-01',
  currencyCode: 'TRY',
  payableAmount: '100.0',
  trustStatus: 'PARSED_UNVERIFIED',
  reviewStatus: 'UNMATCHED',
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-01T10:00:00Z',
  rowVersion: 1,
});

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
  permissions: string[],
) {
  api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.memberships[0]!.permissions = permissions;
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [provider] });
  vi.spyOn(services.ops.fiscal, 'getXMLValidation').mockResolvedValue({ reused: false });
  vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({ reused: false });
  vi.spyOn(services.ops.fiscalResponse, 'timeline').mockResolvedValue({
    data: {
      id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
      inboxId,
      mailboxId: '88888888-8888-4888-8888-888888888888',
      entryId: '77777777-7777-4777-8777-777777777777',
      workItemId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd',
      policyVersion: 1,
      receivedAt: '2026-11-12T10:00:00Z',
      reminderAt: '2026-11-19T10:00:00Z',
      dueAt: '2026-11-20T10:00:00Z',
      rowVersion: 1,
    },
    etag: '"1"',
  });
  vi.spyOn(services.ops.fiscalMock, 'clock').mockResolvedValue({
    data: {
      mailboxId: '88888888-8888-4888-8888-888888888888',
      currentUtc: '2026-11-12T10:00:00Z',
      effectiveAt: '2026-11-12T10:00:00Z',
      rowVersion: 1,
    },
    etag: '"1"',
  });
  configure(services);
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'financial.reviewer');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  return { user, history, services };
}
const all = [
  'fiscal.edocument.read',
  'fiscal.edocument.import',
  'fiscal.edocument.match',
  'document.read',
  'provider.read',
  'invoice.read',
  'invoice.manage',
];

it('imports a clean XML, compares exact payable text, links and unlinks a draft manual invoice with refreshed history', async () => {
  let current = item();
  const history: Array<{
    id: string;
    action: 'LINK' | 'UNLINK';
    occurredAt: string;
    invoiceId?: string | null;
  }> = [];
  const imported = vi.fn();
  const linked = vi.fn();
  const unlinked = vi.fn();
  const { user } = await open(
    '/fiscal/inbox',
    (services) => {
      vi.spyOn(services.ops.documents, 'list').mockResolvedValue({ items: [cleanDocument] });
      vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [provider] });
      vi.spyOn(services.ops.fiscal, 'list').mockImplementation(async () => ({ items: [current] }));
      vi.spyOn(services.ops.fiscal, 'importItem').mockImplementation(async (_tenant, body) => {
        imported(body);
        return current;
      });
      vi.spyOn(services.ops.fiscal, 'get').mockImplementation(async () => ({
        data: { item: current, history },
        etag: `"${current.rowVersion}"`,
      }));
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(async () =>
        candidatePage(current.rowVersion),
      );
      vi.spyOn(services.ops.billing, 'getInvoice').mockResolvedValue({
        data: invoice,
        etag: '"3"',
      });
      vi.spyOn(services.ops.fiscal, 'linkInvoice').mockImplementation(
        async (_tenant, _id, etag, body) => {
          linked(etag, body);
          current = {
            ...current,
            invoiceId,
            reviewStatus: 'LINKED_TO_MANUAL_INVOICE',
            rowVersion: 2,
          };
          history.unshift({
            id: '66666666-6666-4666-8666-666666666666',
            action: 'LINK',
            occurredAt: '2026-11-01T10:01:00Z',
            invoiceId,
          });
          return { data: { item: current, history }, etag: '"2"' };
        },
      );
      vi.spyOn(services.ops.fiscal, 'unlinkInvoice').mockImplementation(
        async (_tenant, _id, etag, version) => {
          unlinked(etag, version);
          current = { ...current, invoiceId: null, reviewStatus: 'UNMATCHED', rowVersion: 3 };
          history.unshift({
            id: '77777777-7777-4777-8777-777777777777',
            action: 'UNLINK',
            occurredAt: '2026-11-01T10:02:00Z',
          });
          return { data: { item: current, history }, etag: '"3"' };
        },
      );
    },
    all,
  );
  expect(await screen.findByTestId('fiscal-trust-notice')).toHaveTextContent(
    'XML okundu; mali geçerlilik ve imza doğrulanmadı.',
  );
  await user.click(screen.getByRole('button', { name: 'XML belgesi ekle' }));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Seçilen sağlayıcı' }), providerId);
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Yüklenmiş XML belgesi' }),
    documentId,
  );
  await user.click(screen.getByRole('button', { name: 'XML içe aktar' }));
  expect(imported).toHaveBeenCalledWith({ documentId, providerOrganizationId: providerId });
  await screen.findByText('55555555-5555-4555-8555-555555555555');
  await user.click(await screen.findByRole('radio', { name: /A-42/ }));
  expect(await screen.findAllByText('Eşleşiyor')).toHaveLength(4);
  await user.click(screen.getByRole('button', { name: 'Faturayı ilişkilendir' }));
  await waitFor(() => expect(linked).toHaveBeenCalledWith('"1"', { invoiceId, invoiceVersion: 3 }));
  expect(await screen.findByText('İlişkilendirildi')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'İlişkiyi kaldır' }));
  await waitFor(() => expect(unlinked).toHaveBeenCalledWith('"2"', 3));
  expect(await screen.findByText('İlişki kaldırıldı')).toBeInTheDocument();
});

it('hides import and association when only fiscal read is granted and clears rows on 403', async () => {
  const { services } = await open(
    '/fiscal/inbox',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'list').mockRejectedValue(
        new ApiError({
          type: 'about:blank',
          code: 'PERMISSION_DENIED',
          title: 'Denied',
          status: 403,
          traceId: '',
        }),
      );
    },
    ['fiscal.edocument.read'],
  );
  expect(await screen.findByTestId('fiscal-trust-notice')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'XML içe aktar' })).toBeNull();
  await waitFor(() => expect(screen.queryByTestId('fiscal-inbox-table')).toBeNull());
  expect(services.ops.fiscal.list).toHaveBeenCalled();
});

it('blocks a stale association after 412 until the current version is reloaded', async () => {
  let current = item();
  const { user } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockImplementation(async () => ({
        data: { item: current, history: [] },
        etag: `"${current.rowVersion}"`,
      }));
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(async () =>
        candidatePage(current.rowVersion),
      );
      vi.spyOn(services.ops.billing, 'getInvoice').mockResolvedValue({
        data: invoice,
        etag: '"3"',
      });
      vi.spyOn(services.ops.fiscal, 'linkInvoice').mockRejectedValue(
        new ApiError({
          type: 'about:blank',
          code: 'VERSION_CONFLICT',
          title: 'Changed',
          status: 412,
          traceId: '',
        }),
      );
    },
    all,
  );
  await screen.findByText('55555555-5555-4555-8555-555555555555');
  await user.click(await screen.findByRole('radio', { name: /A-42/ }));
  await user.click(await screen.findByRole('button', { name: 'Faturayı ilişkilendir' }));
  expect(
    await screen.findByText('Kayıt değişti. Devam etmeden önce güncel durumunu yükleyin.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  current = { ...current, rowVersion: 2 };
  await user.click(screen.getByRole('button', { name: 'Güncel durumu yükle' }));
  await user.click(await screen.findByRole('radio', { name: /A-42/ }));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeEnabled(),
  );
});

it('shows a genuine empty candidate result without offering association', async () => {
  const { services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'linkInvoice');
    },
    all,
  );
  expect(await screen.findByText(/Aynı sağlayıcı, para birimi/)).toBeInTheDocument();
  expect(screen.queryByRole('radio')).toBeNull();
  expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  expect(services.ops.fiscal.linkInvoice).not.toHaveBeenCalled();
  expect(
    screen
      .getByRole('heading', { name: 'Taslak manuel faturayla karşılaştır' })
      .closest('section')
      ?.querySelector('.k-spinner'),
  ).toBeNull();
});

it('shows the exact source decimal without display rounding', async () => {
  await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: { ...item(), payableAmount: '100.0000007' }, history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
    },
    all,
  );
  expect(await screen.findByText('100.0000007')).toBeInTheDocument();
  expect(screen.getByText('XML’deki tutar (yuvarlanmamış)')).toBeInTheDocument();
});

it('drops a selected invoice when a same-version candidate refresh removes it', async () => {
  let candidates = candidatePage();
  const { user, services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(async () => candidates);
      vi.spyOn(services.ops.billing, 'getInvoice').mockResolvedValue({
        data: invoice,
        etag: '"3"',
      });
      vi.spyOn(services.ops.fiscal, 'linkInvoice');
    },
    all,
  );
  await user.click(await screen.findByRole('radio', { name: /A-42/ }));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeEnabled(),
  );
  candidates = { inboxRowVersion: 1, multiplicity: 'NONE', items: [], nextCursor: null };
  await services.queryClient.invalidateQueries({ queryKey: ['fiscal-invoice-candidates'] });
  expect(await screen.findByText(/Aynı sağlayıcı, para birimi/)).toBeInTheDocument();
  expect(screen.queryByRole('radio', { name: /A-42/ })).toBeNull();
  expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  expect(services.ops.fiscal.linkInvoice).not.toHaveBeenCalled();
});

it('offers reload after candidate cursor version conflict', async () => {
  let conflict = true;
  const { user } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(async () => {
        if (conflict)
          throw new ApiError({
            type: 'about:blank',
            code: 'VERSION_CONFLICT',
            title: 'Changed',
            status: 412,
            traceId: '',
          });
        return candidatePage();
      });
    },
    all,
  );
  expect(await screen.findByRole('button', { name: 'Güncel durumu yükle' })).toBeInTheDocument();
  conflict = false;
  await user.click(screen.getByRole('button', { name: 'Güncel durumu yükle' }));
  expect(await screen.findByRole('radio', { name: /A-42/ })).toBeEnabled();
});

it('keeps global MANY on an empty last page and disables exact number and date mismatches', async () => {
  const mismatch = {
    ...candidatePage().items[0]!,
    id: '88888888-8888-4888-8888-888888888888',
    invoiceNumber: 'OTHER',
    invoiceDate: '2026-11-02',
    numberMatches: false,
    dateMatches: false,
    associationEligible: false,
  };
  const { user, services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(
        async (_tenant, _id, query) =>
          query?.cursor
            ? { inboxRowVersion: 1, multiplicity: 'MANY', items: [], nextCursor: null }
            : { inboxRowVersion: 1, multiplicity: 'MANY', items: [mismatch], nextCursor: 'last' },
      );
    },
    all,
  );
  expect(
    await screen.findByText('Fatura numarası XML ile farklı · Fatura tarihi XML ile farklı'),
  ).toBeInTheDocument();
  expect(screen.getByRole('radio', { name: /OTHER/ })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Sonraki sayfa' }));
  expect(
    await screen.findByText('Bu sayfada aday yok. Güncel genel sonuçta hâlâ adaylar var.'),
  ).toBeInTheDocument();
  expect(screen.getByText(/Şu anda birden çok tutar eşleşmesi/)).toBeInTheDocument();
  expect(services.ops.fiscal.invoiceCandidates).toHaveBeenCalledWith(expect.any(String), inboxId, {
    limit: 20,
    cursor: 'last',
  });
});

it('hides selected candidate data after candidate authority is revoked', async () => {
  let deny = false;
  const { user, services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockImplementation(async () => {
        if (deny)
          throw new ApiError({
            type: 'about:blank',
            code: 'PERMISSION_DENIED',
            title: 'Denied',
            status: 403,
            traceId: '',
          });
        return candidatePage();
      });
      vi.spyOn(services.ops.billing, 'getInvoice').mockResolvedValue({
        data: { ...invoice, rowVersion: 4 },
        etag: '"4"',
      });
      vi.spyOn(services.ops.fiscal, 'linkInvoice');
    },
    all,
  );
  await user.click(await screen.findByRole('radio', { name: /A-42/ }));
  expect(await screen.findAllByText('Eşleşiyor')).toHaveLength(4);
  deny = true;
  await user.click(screen.getByRole('button', { name: 'Güncel durumu yükle' }));
  await waitFor(() => expect(screen.queryByRole('radio', { name: /A-42/ })).toBeNull());
  expect(screen.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  expect(services.ops.fiscal.linkInvoice).not.toHaveBeenCalled();
});

it('labels an already linked candidate and keeps the current unlink path', async () => {
  const linkedItem = { ...item(), invoiceId, reviewStatus: 'LINKED_TO_MANUAL_INVOICE' as const };
  const { services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: linkedItem, history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        ...candidatePage(),
        items: [{ ...candidatePage().items[0]!, alreadyLinked: true, associationEligible: false }],
      });
      vi.spyOn(services.ops.billing, 'getInvoice').mockResolvedValue({
        data: invoice,
        etag: '"3"',
      });
      vi.spyOn(services.ops.fiscal, 'unlinkInvoice');
    },
    all,
  );
  expect(await screen.findByText('Zaten ilişkili')).toBeInTheDocument();
  expect(screen.getByRole('radio', { name: /A-42/ })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'İlişkiyi kaldır' })).toBeEnabled();
  expect(services.ops.fiscal.unlinkInvoice).not.toHaveBeenCalled();
});

it('shows distinct XML structure, rule and signature states without running a check on load', async () => {
  const { user, services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'getXMLValidation').mockResolvedValue({ reused: false });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation')
        .mockResolvedValueOnce({ reused: false, evidence: xmlEvidence })
        .mockResolvedValueOnce({ reused: false, evidence: { ...xmlEvidence, xsd: 'REJECT' } })
        .mockResolvedValueOnce({ reused: false, evidence: { ...xmlEvidence, xsd: 'UNSUPPORTED' } });
    },
    all,
  );
  expect(await screen.findByText('XML yapısı henüz kontrol edilmedi.')).toBeInTheDocument();
  expect(services.ops.fiscal.checkXMLValidation).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'XML yapısını kontrol et' }));
  expect(await screen.findByText('Şemaya uygun')).toBeInTheDocument();
  expect(screen.getByText('İş kuralları: kullanılamıyor')).toBeInTheDocument();
  expect(screen.getByText('İmza: kontrol edilmedi')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'XML yapısını kontrol et' }));
  expect(await screen.findByText('Yapı reddedildi')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'XML yapısını kontrol et' }));
  expect(await screen.findByText('Desteklenmeyen XML yapısı')).toBeInTheDocument();
  expect(screen.queryByText('VALIDATED')).toBeNull();
});

it('uses one idempotency key when retrying an uncertain XML check', async () => {
  const { user, services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation')
        .mockRejectedValueOnce(new Error('network uncertain'))
        .mockResolvedValueOnce({ reused: true, evidence: xmlEvidence });
    },
    all,
  );
  await user.click(await screen.findByRole('button', { name: 'XML yapısını kontrol et' }));
  await user.click(await screen.findByRole('button', { name: 'XML kontrolünü yinele' }));
  expect(await screen.findByText('Şemaya uygun')).toBeInTheDocument();
  const calls = vi.mocked(services.ops.fiscal.checkXMLValidation).mock.calls;
  expect(calls).toHaveLength(2);
  expect(calls[0]?.[2]).toBe(calls[1]?.[2]);
});

it('hides cached XML evidence after a 403 read refresh and refuses a check', async () => {
  let revoked = false;
  const { services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'getXMLValidation').mockImplementation(async () => {
        if (revoked)
          throw new ApiError({
            type: 'about:blank',
            code: 'PERMISSION_DENIED',
            title: 'Denied',
            status: 403,
            traceId: '',
          });
        return { reused: false, evidence: xmlEvidence };
      });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation');
    },
    all,
  );
  expect(await screen.findByText('Şemaya uygun')).toBeInTheDocument();
  revoked = true;
  await services.queryClient.invalidateQueries({ queryKey: ['fiscal-xml-validation'] });
  await waitFor(() => expect(screen.queryByTestId('fiscal-xml-evidence')).toBeNull());
  expect(screen.getByRole('button', { name: 'XML yapısını kontrol et' })).toBeDisabled();
  expect(services.ops.fiscal.checkXMLValidation).not.toHaveBeenCalled();
});

it('never displays XML evidence for a different source hash', async () => {
  await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'getXMLValidation').mockResolvedValue({
        reused: false,
        evidence: { ...xmlEvidence, rawSha256: 'b'.repeat(64) },
      });
    },
    all,
  );
  expect(await screen.findByText(/farklı XML baytlarına ait/)).toBeInTheDocument();
  expect(screen.queryByTestId('fiscal-xml-evidence')).toBeNull();
});

it('removes XML check action when import permission changes', async () => {
  const { services } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation');
    },
    all,
  );
  expect(await screen.findByRole('button', { name: 'XML yapısını kontrol et' })).toBeEnabled();
  const current = services.store.getState();
  services.store.setState({
    activeTenant: {
      ...current.activeTenant!,
      permissions: current.activeTenant!.permissions.filter(
        (permission) => permission !== 'fiscal.edocument.import',
      ),
    },
  });
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: 'XML yapısını kontrol et' })).toBeNull(),
  );
  expect(services.ops.fiscal.checkXMLValidation).not.toHaveBeenCalled();
});

it('retries an XML evidence read failure without treating it as an unchecked result', async () => {
  const { user } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'getXMLValidation')
        .mockRejectedValueOnce(
          new ApiError({
            type: 'about:blank',
            code: 'UNAVAILABLE',
            title: 'Unavailable',
            status: 503,
            traceId: '',
          }),
        )
        .mockResolvedValueOnce({ reused: false });
    },
    all,
  );
  expect(await screen.findByRole('button', { name: 'Kontrolü yeniden yükle' })).toBeInTheDocument();
  expect(screen.queryByText('XML yapısı henüz kontrol edilmedi.')).toBeNull();
  expect(screen.getByRole('button', { name: 'XML yapısını kontrol et' })).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Kontrolü yeniden yükle' }));
  expect(await screen.findByText('XML yapısı henüz kontrol edilmedi.')).toBeInTheDocument();
});

it('keeps incomplete XML attempts separate from a schema verdict', async () => {
  const outcomes = ['RESOURCE_LIMIT', 'UNAVAILABLE', 'INTERNAL'] as const;
  const { user } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation').mockImplementation(
        async (_tenant, _id, _key) => ({
          reused: false,
          attempt: {
            id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
            checkedAt: '2026-11-12T10:00:00Z',
            outcome:
              outcomes[vi.mocked(services.ops.fiscal.checkXMLValidation).mock.calls.length - 1]!,
          },
        }),
      );
    },
    all,
  );
  await screen.findByText('XML yapısı henüz kontrol edilmedi.');
  for (const phrase of ['kaynak sınırında', 'kullanılamıyor', 'tamamlanamadı']) {
    await user.click(screen.getByRole('button', { name: 'XML yapısını kontrol et' }));
    expect(await screen.findByRole('status')).toHaveTextContent(new RegExp(phrase));
    expect(screen.queryByTestId('fiscal-xml-evidence')).toBeNull();
  }
});

it('does not show a late XML check from inbox A on inbox B', async () => {
  const otherId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  let resolveOld: (view: FiscalXMLValidationView) => void = () => {};
  const oldResult = new Promise<FiscalXMLValidationView>((resolve) => {
    resolveOld = resolve;
  });
  const { user, history } = await open(
    '/fiscal/inbox/33333333-3333-4333-8333-333333333333',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockImplementation(async (_tenant, id) => ({
        data: {
          item: { ...item(), id, invoiceNumber: id === otherId ? 'B-99' : 'A-42' },
          history: [],
        },
        etag: '"1"',
      }));
      vi.spyOn(services.ops.fiscal, 'invoiceCandidates').mockResolvedValue({
        inboxRowVersion: 1,
        multiplicity: 'NONE',
        items: [],
        nextCursor: null,
      });
      vi.spyOn(services.ops.fiscal, 'checkXMLValidation').mockImplementation(async () => oldResult);
    },
    all,
  );
  await user.click(await screen.findByRole('button', { name: 'XML yapısını kontrol et' }));
  history.push(`/fiscal/inbox/${otherId}`);
  expect(await screen.findByRole('heading', { name: 'B-99' })).toBeInTheDocument();
  resolveOld({ reused: false, evidence: xmlEvidence });
  await waitFor(() =>
    expect(screen.getByText('XML yapısı henüz kontrol edilmedi.')).toBeInTheDocument(),
  );
  expect(screen.queryByTestId('fiscal-xml-evidence')).toBeNull();
});

it('shows synthetic signature components to a read-only reviewer without offering a check', async () => {
  await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: signatureEvidence,
      });
    },
    ['fiscal.edocument.read'],
  );
  expect(await screen.findByTestId('fiscal-signature-evidence')).toHaveTextContent(
    'İmza baytları eşleşiyor',
  );
  expect(screen.getByTestId('fiscal-signature-evidence')).toHaveTextContent('Sertifika iptali');
  expect(screen.getByText(/sentetik test güven ilkesi/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'İmzayı kontrol et' })).toBeNull();
});

it('checks signature explicitly with current ETag and hides evidence after permission loss', async () => {
  const checked = vi.fn();
  const { user, services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (ops) => {
      vi.spyOn(ops.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: true,
        revocation: revocationCapability,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: {
          id: 'synthetic-1',
          version: '1',
          trustDomain: 'SYNTHETIC_TEST',
          rootSha256: 'c'.repeat(64),
          allowedSignerSha256: 'd'.repeat(64),
          evaluationTime: '2026-01-01T00:00:00Z',
          policySha256: 'b'.repeat(64),
        },
      });
      vi.spyOn(ops.ops.fiscal, 'checkSignatureVerification').mockImplementation(
        async (_tenant, _inbox, etag, key) => {
          checked(etag, key);
          return { reused: false, evidence: signatureEvidence };
        },
      );
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  expect(
    await screen.findByText('Bu kaynak ve ilke için henüz imza kontrolü kaydedilmedi.'),
  ).toBeInTheDocument();
  expect(checked).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'İmzayı kontrol et' }));
  expect(await screen.findByTestId('fiscal-signature-evidence')).toHaveTextContent(
    'Test imzalayanı kabul edildi',
  );
  expect(checked).toHaveBeenCalledWith('"1"', expect.any(String));
  vi.mocked(services.ops.fiscal.checkSignatureVerification).mockRejectedValueOnce(
    new ApiError({
      status: 403,
      code: 'FORBIDDEN',
      title: 'Forbidden',
      type: 'about:blank',
      traceId: 'test',
    }),
  );
  await user.click(screen.getByRole('button', { name: 'İmzayı kontrol et' }));
  await waitFor(() => expect(screen.queryByTestId('fiscal-signature-evidence')).toBeNull());
});

it('hides mismatched source evidence and does not start a signature check', async () => {
  const { services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (ops) => {
      vi.spyOn(ops.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: { ...signatureEvidence, rawSha256: 'f'.repeat(64) },
      });
      vi.spyOn(ops.ops.fiscal, 'checkSignatureVerification');
      vi.spyOn(ops.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: false,
        revocation: revocationCapability,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: {
          id: 'synthetic-1',
          version: '1',
          trustDomain: 'SYNTHETIC_TEST',
          rootSha256: 'c'.repeat(64),
          allowedSignerSha256: 'd'.repeat(64),
          evaluationTime: '2026-01-01T00:00:00Z',
          policySha256: 'b'.repeat(64),
        },
      });
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  expect(await screen.findByRole('alert')).toHaveTextContent('güncel kaynağı yeniden yükleyin');
  expect(screen.queryByTestId('fiscal-signature-evidence')).toBeNull();
  expect(services.ops.fiscal.checkSignatureVerification).not.toHaveBeenCalled();
});

it('discards a late signature result after switching inboxes', async () => {
  const otherId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  let resolveOld: (view: FiscalSignatureVerificationView) => void = () => {};
  const oldResult = new Promise<FiscalSignatureVerificationView>((resolve) => {
    resolveOld = resolve;
  });
  const { user, history } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockImplementation(async (_tenant, id) => ({
        data: {
          item: { ...item(), id, invoiceNumber: id === otherId ? 'B-99' : 'A-42' },
          history: [],
        },
        etag: '"1"',
      }));
      vi.spyOn(services.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: true,
        revocation: revocationCapability,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: {
          id: 'synthetic-1',
          version: '1',
          trustDomain: 'SYNTHETIC_TEST',
          rootSha256: 'c'.repeat(64),
          allowedSignerSha256: 'd'.repeat(64),
          evaluationTime: '2026-01-01T00:00:00Z',
          policySha256: 'b'.repeat(64),
        },
      });
      vi.spyOn(services.ops.fiscal, 'checkSignatureVerification').mockImplementation(
        async () => oldResult,
      );
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  await user.click(await screen.findByRole('button', { name: 'İmzayı kontrol et' }));
  history.push(`/fiscal/inbox/${otherId}`);
  expect(await screen.findByRole('heading', { name: 'B-99' })).toBeInTheDocument();
  resolveOld({ reused: false, evidence: signatureEvidence });
  await waitFor(() =>
    expect(
      screen.getByText('Bu kaynak ve ilke için henüz imza kontrolü kaydedilmedi.'),
    ).toBeInTheDocument(),
  );
  expect(screen.queryByTestId('fiscal-signature-evidence')).toBeNull();
});

it('shows current v2 CRL history with read permission but no verification action', async () => {
  const { services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: signatureV2,
      });
      vi.spyOn(services.ops.fiscal, 'getRevocationVerification').mockResolvedValue({
        evidence: [crlEvidence],
      });
      vi.spyOn(services.ops.fiscal, 'signatureCapability');
      vi.spyOn(services.ops.fiscal, 'checkRevocationVerification');
    },
    ['fiscal.edocument.read'],
  );
  expect(await screen.findByTestId('fiscal-revocation-history')).toHaveTextContent(
    "Test CRL'sinde iptal kaydı yok",
  );
  expect(screen.getByText("Test CRL'sinde iptal kaydı yok")).toHaveStyle({
    maxWidth: '100%',
    whiteSpace: 'normal',
    overflowWrap: 'anywhere',
  });
  expect(screen.queryByRole('button', { name: "Sağlanan CRL'yi kontrol et" })).toBeNull();
  expect(services.ops.fiscal.signatureCapability).not.toHaveBeenCalled();
  expect(services.ops.fiscal.checkRevocationVerification).not.toHaveBeenCalled();
});

it('shows the provider fallback when an authorized provider lookup has no matching row', async () => {
  const errors = vi.spyOn(console, 'error').mockImplementation(() => {});
  const { services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [] });
    },
    ['fiscal.edocument.read', 'provider.read'],
  );
  expect(await screen.findByText('Sağlayıcı adı kullanılamıyor')).toBeInTheDocument();
  expect(services.ops.providers.list).toHaveBeenCalled();
  expect(errors.mock.calls.flat().join(' ')).not.toContain('Query data cannot be undefined');
});

it('checks only the last explicitly selected CRL and suppresses a double click', async () => {
  let finish: (value: { evidence: FiscalRevocationEvidence; reused: boolean }) => void = () => {};
  const pending = new Promise<{ evidence: FiscalRevocationEvidence; reused: boolean }>(
    (resolve) => {
      finish = resolve;
    },
  );
  const { user, services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: signatureV2,
      });
      vi.spyOn(services.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: true,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: revocationCapability.policy,
        revocation: { ...revocationCapability, enabled: true },
      });
      vi.spyOn(services.ops.fiscal, 'getRevocationVerification').mockResolvedValue({
        evidence: [],
      });
      vi.spyOn(services.ops.fiscal, 'checkRevocationVerification').mockImplementation(
        async () => pending,
      );
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  const input = await screen.findByLabelText('Kontrol edilecek DER CRL dosyasını seçin');
  const first = new File([new Uint8Array([1])], 'first.der');
  const second = new File([new Uint8Array([2])], 'second.der');
  Object.defineProperty(first, 'arrayBuffer', { value: async () => new Uint8Array([1]).buffer });
  Object.defineProperty(second, 'arrayBuffer', { value: async () => new Uint8Array([2]).buffer });
  await user.upload(input, first);
  await user.upload(input, second);
  const button = screen.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" });
  await waitFor(() => expect(button).toBeEnabled());
  await user.dblClick(button);
  expect(services.ops.fiscal.checkRevocationVerification).toHaveBeenCalledTimes(1);
  expect(services.ops.fiscal.checkRevocationVerification).toHaveBeenCalledWith(
    expect.any(String),
    inboxId,
    '"1"',
    expect.any(String),
    signatureV2.id,
    'Ag==',
  );
  finish({ evidence: crlEvidence, reused: false });
  expect(await screen.findByTestId('fiscal-revocation-history')).toHaveTextContent(
    "Test CRL'sinde iptal kaydı yok",
  );
});

it('hides CRL history after access is refused and never displays a favorable result', async () => {
  const { user } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: signatureV2,
      });
      vi.spyOn(services.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: true,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: revocationCapability.policy,
        revocation: { ...revocationCapability, enabled: true },
      });
      vi.spyOn(services.ops.fiscal, 'getRevocationVerification').mockResolvedValue({
        evidence: [crlEvidence],
      });
      vi.spyOn(services.ops.fiscal, 'checkRevocationVerification').mockRejectedValue(
        new ApiError({
          status: 403,
          code: 'PERMISSION_DENIED',
          title: 'Forbidden',
          type: 'about:blank',
          traceId: 'test',
        }),
      );
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  expect(await screen.findByTestId('fiscal-revocation-history')).toBeInTheDocument();
  const file = new File([new Uint8Array([3])], 'test.der');
  Object.defineProperty(file, 'arrayBuffer', { value: async () => new Uint8Array([3]).buffer });
  await user.upload(screen.getByLabelText('Kontrol edilecek DER CRL dosyasını seçin'), file);
  await user.click(screen.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" }));
  await waitFor(() => expect(screen.queryByTestId('fiscal-revocation-history')).toBeNull());
});

it('rejects oversized CRLs locally and stops after a stale inbox response', async () => {
  const { user, services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscal, 'getSignatureVerification').mockResolvedValue({
        reused: false,
        evidence: signatureV2,
      });
      vi.spyOn(services.ops.fiscal, 'signatureCapability').mockResolvedValue({
        enabled: true,
        fixtureKey: 'signed-invoice-v1',
        fixtureSha256: 'e'.repeat(64),
        evaluationTimeIsCurrent: false,
        policy: revocationCapability.policy,
        revocation: { ...revocationCapability, enabled: true },
      });
      vi.spyOn(services.ops.fiscal, 'getRevocationVerification').mockResolvedValue({
        evidence: [],
      });
      vi.spyOn(services.ops.fiscal, 'checkRevocationVerification').mockRejectedValue(
        new ApiError({
          status: 412,
          code: 'ETAG_MISMATCH',
          title: 'Stale',
          type: 'about:blank',
          traceId: 'test',
        }),
      );
    },
    ['fiscal.edocument.read', 'fiscal.signature.verify'],
  );
  const input = await screen.findByLabelText('Kontrol edilecek DER CRL dosyasını seçin');
  await user.upload(input, new File([new Uint8Array((700 << 10) + 1)], 'too-large.der'));
  expect(await screen.findByText(/700 KiB/)).toBeInTheDocument();
  expect(services.ops.fiscal.checkRevocationVerification).not.toHaveBeenCalled();
  const small = new File([new Uint8Array([4])], 'small.der');
  Object.defineProperty(small, 'arrayBuffer', { value: async () => new Uint8Array([4]).buffer });
  await user.upload(input, small);
  await user.click(screen.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" }));
  expect(await screen.findByText(/sürümü değişti/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" })).toBeDisabled();
});

it('creates a reasoned synthetic response draft and submits its saved revision as maker', async () => {
  const actorId = api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.actorId;
  const writes: Array<{ action: string; etag: string; key: string; body?: unknown }> = [];
  const { user } = await open(
    `/fiscal/inbox/${inboxId}`,
    (services) => {
      vi.spyOn(services.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(services.ops.fiscalResponse, 'inspect').mockResolvedValue({
        data: { eligible: true, response: null },
        etag: '',
      });
      vi.spyOn(services.ops.fiscalResponse, 'history').mockResolvedValue({ items: [] });
      vi.spyOn(services.ops.fiscalResponse, 'create').mockImplementation(
        async (_tenant, _inbox, etag, key, body) => {
          writes.push({ action: 'create', etag, key, body });
          return { data: mockResponse(actorId), etag: '"1"' };
        },
      );
      vi.spyOn(services.ops.fiscalResponse, 'act').mockImplementation(
        async (_tenant, _inbox, _response, etag, key, action) => {
          writes.push({ action, etag, key });
          return { data: mockResponse(actorId, 'PENDING_APPROVAL'), etag: '"2"' };
        },
      );
    },
    ['fiscal.edocument.read', 'fiscal.mock.manage', 'fiscal.mock.response.prepare'],
  );
  expect(await screen.findByText('Henüz yanıt taslağı yok.')).toBeInTheDocument();
  expect(writes).toHaveLength(0);
  await user.selectOptions(screen.getByLabelText('Karar'), 'REJECT');
  await user.type(screen.getByLabelText('Gerekçe kodu'), 'WRONG_AMOUNT');
  await user.type(screen.getByLabelText('Gerekçe metni'), 'Tutar uyuşmuyor');
  await user.click(screen.getByRole('button', { name: 'Taslak oluştur' }));
  expect(await screen.findByTestId('fiscal-response-view')).toHaveTextContent('WRONG_AMOUNT');
  expect(writes[0]).toMatchObject({
    action: 'create',
    etag: '"1"',
    body: { decision: 'REJECT', reasonCode: 'WRONG_AMOUNT', reasonText: 'Tutar uyuşmuyor' },
  });
  await user.click(screen.getByRole('button', { name: 'Onaya sun' }));
  expect(await screen.findByTestId('fiscal-response-view')).toHaveTextContent('Ayrı onay bekliyor');
  expect(writes[1]).toMatchObject({ action: 'submit', etag: '"1"' });
  expect(writes[0]!.key).not.toBe(writes[1]!.key);
  expect(screen.queryByRole('button', { name: 'Sentetik yanıtı onayla' })).toBeNull();
});

it('shows pending synthetic response to checker, blocks self approval and hides data after 403', async () => {
  const actorId = api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.actorId;
  const { user, services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (ops) => {
      vi.spyOn(ops.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscalResponse, 'inspect').mockResolvedValue({
        data: { eligible: true, response: mockResponse(actorId, 'PENDING_APPROVAL') },
        etag: '"2"',
      });
      vi.spyOn(ops.ops.fiscalResponse, 'history').mockResolvedValue({ items: [] });
      vi.spyOn(ops.ops.fiscalResponse, 'act').mockRejectedValue(
        new ApiError({
          status: 403,
          code: 'FORBIDDEN',
          title: 'Forbidden',
          type: 'about:blank',
          traceId: 'test',
        }),
      );
    },
    ['fiscal.edocument.read', 'fiscal.mock.manage', 'fiscal.mock.response.approve'],
  );
  expect(await screen.findByTestId('fiscal-response-view')).toHaveTextContent('Tutar uyuşmuyor');
  expect(screen.getByRole('button', { name: 'Sentetik yanıtı onayla' })).toBeDisabled();
  expect(screen.queryByRole('button', { name: 'Taslağı kaydet' })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Düzeltmeye gönder' }));
  await waitFor(() => expect(screen.queryByTestId('fiscal-response-view')).toBeNull());
  expect(services.ops.fiscalResponse.act).toHaveBeenCalledOnce();
});

it('shows the fixed local timeline and disables submission once virtual time reaches the deadline', async () => {
  const actorId = api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.actorId;
  const { services } = await open(
    `/fiscal/inbox/${inboxId}`,
    (ops) => {
      vi.spyOn(ops.ops.fiscal, 'get').mockResolvedValue({
        data: { item: item(), history: [] },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscalResponse, 'inspect').mockResolvedValue({
        data: { eligible: true, response: mockResponse(actorId) },
        etag: '"1"',
      });
      vi.spyOn(ops.ops.fiscalResponse, 'history').mockResolvedValue({ items: [] });
      vi.mocked(ops.ops.fiscalMock.clock).mockResolvedValue({
        data: {
          mailboxId: '88888888-8888-4888-8888-888888888888',
          currentUtc: '2026-11-12T10:00:00Z',
          effectiveAt: '2026-11-20T10:00:00Z',
          advancedTo: '2026-11-20T10:00:00Z',
          rowVersion: 2,
        },
        etag: '"2"',
      });
      vi.spyOn(ops.ops.fiscalResponse, 'act');
    },
    ['fiscal.edocument.read', 'fiscal.mock.manage', 'fiscal.mock.response.prepare'],
  );
  expect(await screen.findByTestId('fiscal-response-timeline')).toHaveTextContent(
    'Sabit 192 saatlik test ilkesi',
  );
  expect(
    await screen.findByText('Yerel test süresi doldu. Sunma, onay ve iletim kapandı.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Onaya sun' })).toBeDisabled();
  expect(services.ops.fiscalResponse.act).not.toHaveBeenCalled();
});

it('never offers pending or infected XML for import', async () => {
  const { user } = await open(
    '/fiscal/inbox',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'list').mockResolvedValue({ items: [] });
      vi.spyOn(services.ops.documents, 'list').mockResolvedValue({
        items: [
          {
            ...cleanDocument,
            id: '66666666-6666-4666-8666-666666666666',
            scanStatus: 'PENDING',
            downloadable: false,
          },
          {
            ...cleanDocument,
            id: '77777777-7777-4777-8777-777777777777',
            scanStatus: 'INFECTED',
            downloadable: false,
          },
        ],
      });
      vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [provider] });
      vi.spyOn(services.ops.fiscal, 'importItem').mockResolvedValue(item());
    },
    all,
  );
  await user.click(screen.getByRole('button', { name: 'XML belgesi ekle' }));
  await user.selectOptions(
    await screen.findByRole('combobox', { name: 'Seçilen sağlayıcı' }),
    providerId,
  );
  const choices = screen.getByRole('combobox', { name: 'Yüklenmiş XML belgesi' });
  expect(choices.querySelectorAll('option')).toHaveLength(1);
  expect(screen.getByRole('button', { name: 'XML içe aktar' })).toBeDisabled();
});

it('uploads through the document pipeline but cannot import while scanning or after an infected result', async () => {
  let reads = 0;
  const { user, services } = await open(
    '/fiscal/inbox',
    (services) => {
      vi.spyOn(services.ops.fiscal, 'list').mockResolvedValue({ items: [] });
      vi.spyOn(services.ops.documents, 'list').mockResolvedValue({ items: [] });
      vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [provider] });
      vi.spyOn(services.ops.documents, 'createUpload').mockResolvedValue({
        document: cleanDocument,
        upload: {
          url: '/api/v1/documents/local-upload',
          method: 'PUT',
          headers: {},
          expiresAt: '2026-11-11T23:59:00Z',
        },
      });
      vi.spyOn(services.ops.documents, 'completeUpload').mockResolvedValue({
        data: { ...cleanDocument, scanStatus: 'PENDING', downloadable: false },
        etag: '"1"',
      });
      vi.spyOn(services.ops.documents, 'get').mockImplementation(async () => {
        reads += 1;
        return {
          data: {
            ...cleanDocument,
            scanStatus: reads === 1 ? 'PENDING' : 'INFECTED',
            downloadable: false,
          },
          etag: '"1"',
        };
      });
      vi.spyOn(services.ops.fiscal, 'importItem').mockResolvedValue(item());
    },
    all.concat('document.upload'),
  );
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(null, { status: 200 }));
  Object.defineProperty(globalThis.crypto, 'subtle', {
    configurable: true,
    value: { digest: async () => new Uint8Array(32).buffer },
  });
  await user.click(screen.getByRole('button', { name: 'XML belgesi ekle' }));
  await user.selectOptions(
    await screen.findByRole('combobox', { name: 'Seçilen sağlayıcı' }),
    providerId,
  );
  await user.upload(
    screen.getByLabelText('XML yükle'),
    new File(['<Invoice/>'], 'invoice.xml', { type: 'application/xml' }),
  );
  await user.click(screen.getByRole('button', { name: 'XML yükle' }));
  expect(
    await screen.findByText('XML taranıyor; temiz sonuçlanınca içe aktarılabilir.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'XML içe aktar' })).toBeDisabled();
  expect(
    await screen.findByText(
      'XML taraması temiz sonuçlanmadı. Farklı bir dosya yükleyin.',
      {},
      { timeout: 5000 },
    ),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'XML içe aktar' })).toBeDisabled();
  expect(services.ops.fiscal.importItem).not.toHaveBeenCalled();
});
