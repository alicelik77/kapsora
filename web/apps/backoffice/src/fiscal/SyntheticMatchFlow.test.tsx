// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import {
  ApiError,
  type FiscalSyntheticMatchCohort,
  type FiscalSyntheticMatchRun,
  type FiscalInboxItem,
  type Document,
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
const cohortId = '22222222-2222-4222-8222-222222222222';
const inboxId = '33333333-3333-4333-8333-333333333333';
const documentId = '44444444-4444-4444-8444-444444444444';
const runId = '55555555-5555-4555-8555-555555555555';
const provider = {
  tenantOrganizationId: providerId,
  organizationName: 'Provider One',
  status: 'ACTIVE',
} as Provider;
const item = {
  id: inboxId,
  documentId,
  providerOrganizationId: providerId,
  rawSha256: 'a'.repeat(64),
  invoiceNumber: 'A-42',
  issueDate: '2026-11-12',
  currencyCode: 'TRY',
  payableAmount: '100.00',
  trustStatus: 'PARSED_UNVERIFIED',
  reviewStatus: 'UNMATCHED',
  xmlUuid: '66666666-6666-4666-8666-666666666666',
  createdAt: '2026-11-12T10:00:00Z',
  updatedAt: '2026-11-12T10:00:00Z',
  rowVersion: 1,
} as FiscalInboxItem;
const clean = {
  id: documentId,
  ownerOrganizationId: providerId,
  scanStatus: 'CLEAN',
  downloadable: true,
} as Document;
const scenario = {
  key: 'synthetic-match-small-v1',
  sourceCount: 4,
  targetCount: 4,
  generatorVersion: 'v1',
  policyVersion: 'v1',
  manifestSha256: 'b'.repeat(64),
  targetSetSha256: 'c'.repeat(64),
};
const cohort = (
  state = 'OPEN',
  count = 0,
  version = 1,
  latestRunId: string | null = null,
): FiscalSyntheticMatchCohort => ({
  id: cohortId,
  providerOrganizationId: providerId,
  scenarioKey: scenario.key,
  fixtureSet: 'synthetic-match',
  fixtureVersion: 1,
  generatorVersion: scenario.generatorVersion,
  policyVersion: scenario.policyVersion,
  manifestSha256: scenario.manifestSha256,
  targetSetSha256: scenario.targetSetSha256,
  sourceCount: 4,
  targetCount: 4,
  enrolledCount: count,
  latestRunId,
  state,
  rowVersion: version,
  createdBy: '77777777-7777-4777-8777-777777777777',
  createdAt: '2026-11-12T10:00:00Z',
  sealedAt: state === 'OPEN' ? null : '2026-11-12T10:01:00Z',
  completedAt: state === 'COMPLETE' ? '2026-11-12T10:02:00Z' : null,
});
const run = (): FiscalSyntheticMatchRun => ({
  id: runId,
  cohortId,
  status: 'COMPLETE',
  nextSequence: 4,
  matchedCount: 1,
  ambiguousCount: 1,
  unknownProviderCount: 1,
  unmatchedCount: 1,
  invalidSourceCount: 0,
  manifestSha256: scenario.manifestSha256,
  targetSetSha256: scenario.targetSetSha256,
  policyVersion: 'v1',
  startedAt: '2026-11-12T10:01:00Z',
  completedAt: '2026-11-12T10:02:00Z',
  leaseUntil: null,
});
const permissions = [
  'fiscal.mock.manage',
  'fiscal.edocument.read',
  'fiscal.edocument.match',
  'document.read',
  'provider.read',
];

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
  grants = permissions,
) {
  api.world.accounts.find(
    (account) => account.username === 'financial.reviewer',
  )!.memberships[0]!.permissions = grants;
  const services = createServices({ baseUrl: 'http://mock.test' });
  vi.spyOn(services.ops.fiscalMatching, 'catalog').mockResolvedValue({
    items: [
      scenario,
      { ...scenario, key: 'synthetic-match-1000-v1', sourceCount: 1000, targetCount: 1000 },
    ],
  });
  vi.spyOn(services.ops.providers, 'list').mockResolvedValue({ items: [provider] });
  vi.spyOn(services.ops.fiscalMatching, 'list').mockResolvedValue({
    items: [cohort()],
    nextCursor: null,
  });
  vi.spyOn(services.ops.fiscalMatching, 'get').mockResolvedValue({ data: cohort(), etag: '"1"' });
  vi.spyOn(services.ops.fiscal, 'list').mockResolvedValue({ items: [item] });
  vi.spyOn(services.ops.documents, 'get').mockResolvedValue({ data: clean, etag: '"1"' });
  vi.spyOn(services.ops.fiscalMatching, 'getRun').mockResolvedValue(run());
  vi.spyOn(services.ops.fiscalMatching, 'traces').mockResolvedValue({
    items: [],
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

it('creates a fixed small cohort explicitly and requires current provider and match grants', async () => {
  const create = vi.fn();
  const { user, services } = await open('/fiscal/mock-match-cohorts', (services) => {
    vi.spyOn(services.ops.fiscalMatching, 'run');
    vi.spyOn(services.ops.fiscalMatching, 'create').mockImplementation(
      async (_tenant, body, key) => {
        create(body, key);
        return { data: cohort(), etag: '"1"' };
      },
    );
  });
  expect(
    screen.queryByText(
      '1.000 kaynaklı durum ayrı yerel kabul düzeneğinde değerlendirilir; tarayıcı akışı için küçük örneği kullanın.',
    ),
  ).toBeNull();
  expect(create).not.toHaveBeenCalled();
  await user.selectOptions(screen.getByLabelText('Sağlayıcı'), providerId);
  await user.click(screen.getByRole('button', { name: 'Grup oluştur' }));
  await waitFor(() =>
    expect(create).toHaveBeenCalledWith(
      { providerOrganizationId: providerId, scenarioKey: 'synthetic-match-small-v1' },
      expect.any(String),
    ),
  );
  expect(await screen.findByRole('heading', { name: 'Örnek belge grubu' })).toBeInTheDocument();
  expect(services.ops.fiscalMatching.run).not.toHaveBeenCalled();
});

it('enrolls a selected CLEAN source with ETag and does not seal or run early', async () => {
  const enrolled = vi.fn();
  const ran = vi.fn();
  let current = cohort();
  const { user } = await open(`/fiscal/mock-match-cohorts/${cohortId}`, (services) => {
    vi.spyOn(services.ops.fiscalMatching, 'get').mockImplementation(async () => ({
      data: current,
      etag: `"${current.rowVersion}"`,
    }));
    vi.spyOn(services.ops.fiscalMatching, 'enroll').mockImplementation(
      async (_tenant, _cohort, etag, key, body) => {
        enrolled(etag, key, body);
        current = cohort('OPEN', 1, 2);
        return { data: current, etag: '"2"' };
      },
    );
    vi.spyOn(services.ops.fiscalMatching, 'run').mockImplementation(
      async (_tenant, _cohort, etag, key) => {
        ran(etag, key);
        return run();
      },
    );
  });
  expect(await screen.findByRole('button', { name: 'Seçili kaynağı ekle' })).toBeDisabled();
  expect(ran).not.toHaveBeenCalled();
  await user.selectOptions(screen.getByLabelText('İçe aktarılmış inceleme kaydı'), inboxId);
  await user.click(await screen.findByRole('button', { name: 'Seçili kaynağı ekle' }));
  expect(enrolled).toHaveBeenCalledWith('"1"', expect.any(String), {
    sequence: 0,
    documentId,
    inboxId,
  });
  expect(screen.queryByRole('button', { name: 'Grubu kilitle ve hazırla' })).toBeNull();
  expect(await screen.findByText('4 kaynaktan 1 eklendi')).toBeInTheDocument();
  expect(ran).not.toHaveBeenCalled();
});

it('runs a sealed cohort deliberately and filters current traces without claiming accuracy', async () => {
  let current = cohort('SEALED', 4, 5);
  const ran = vi.fn();
  const traces = vi.fn();
  const { user } = await open(`/fiscal/mock-match-cohorts/${cohortId}`, (services) => {
    vi.spyOn(services.ops.fiscalMatching, 'get').mockImplementation(async () => ({
      data: current,
      etag: `"${current.rowVersion}"`,
    }));
    vi.spyOn(services.ops.fiscalMatching, 'run').mockImplementation(
      async (_tenant, _cohort, etag, key) => {
        ran(etag, key);
        current = cohort('COMPLETE', 4, 6, runId);
        return run();
      },
    );
    vi.spyOn(services.ops.fiscalMatching, 'traces').mockImplementation(
      async (_tenant, _run, query) => {
        traces(query);
        return {
          items: [
            {
              sequence: 0,
              inboxId,
              rawSha256: item.rawSha256,
              outcome: 'SYNTHETIC_MATCHED',
              reasonCode: 'EXACT_UNIQUE',
              targetKey: 'TARGET-0000',
              observedAt: '2026-11-12T10:02:00Z',
            },
          ],
          nextCursor: null,
        };
      },
    );
  });
  expect(await screen.findByRole('button', { name: 'Eşleştiriciyi çalıştır' })).toBeEnabled();
  expect(ran).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Eşleştiriciyi çalıştır' }));
  expect(ran).toHaveBeenCalledWith('"5"', expect.any(String));
  expect(await screen.findByText('TARGET-0000', { exact: false })).toBeInTheDocument();
  expect(screen.getByText(/Sayılar doğruluk iddiası değildir/)).toBeInTheDocument();
  await user.selectOptions(screen.getByLabelText('Sonuç filtresi'), 'SYNTHETIC_MATCHED');
  await waitFor(() =>
    expect(traces).toHaveBeenCalledWith(expect.objectContaining({ outcome: 'SYNTHETIC_MATCHED' })),
  );
});

it('keeps completed trace data hidden when current disclosure is denied', async () => {
  await open(`/fiscal/mock-match-cohorts/${cohortId}`, (services) => {
    vi.spyOn(services.ops.fiscalMatching, 'get').mockResolvedValue({
      data: cohort('COMPLETE', 4, 6, runId),
      etag: '"6"',
    });
    vi.spyOn(services.ops.fiscalMatching, 'traces').mockRejectedValue(
      new ApiError({
        status: 403,
        code: 'FORBIDDEN',
        title: 'Forbidden',
        type: 'about:blank',
        traceId: 'test',
      }),
    );
  });
  await waitFor(() => expect(screen.queryByText('Eşleşti')).toBeNull());
  expect(screen.queryByText('TARGET-0000')).toBeNull();
});
