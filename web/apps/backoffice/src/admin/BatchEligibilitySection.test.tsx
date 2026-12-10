import { createMockServer } from '@kapsora/api-client/mocks/node';
import { MONTHLY_ORDINARY_STATUSES } from '@kapsora/api-client';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices, directoryContextKey } from '../api';

const { api, server } = createMockServer();
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function fixture(username: string) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(
    <App
      services={services}
      history={createMemoryHistory({ initialEntries: ['/admin/health-finance-policy'] })}
    />,
  );
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return { user, services, section: await screen.findByTestId('batch-eligibility-section') };
}

it('shows read-only policy state without editor, publish or activation commands', async () => {
  const { section } = await fixture('policy.reader');
  expect(within(section).getByText(/Mevcut dokuz mali ayarın/)).toBeInTheDocument();
  expect(within(section).queryByRole('button', { name: 'Kural ekle' })).not.toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Etkinleştirme hazırlığını denetle' }),
  ).not.toBeInTheDocument();
});

it('sends a complete typed proposal only after exact date and carry validation', async () => {
  const { user, services, section } = await fixture('policy.author');
  const create = vi.spyOn(services.ops.batchEligibility, 'createSchedule');
  await user.click(within(section).getByRole('button', { name: 'Kural ekle' }));
  await user.type(within(section).getByLabelText('Yürürlük başlangıcı'), '2026-01-01');
  await user.type(within(section).getByLabelText(/Yürürlük bitişi/), '2027-01-01');
  await user.selectOptions(within(section).getByLabelText('Gruplama'), 'HEALTH_CASE_TYPE');
  await user.click(within(section).getByRole('button', { name: 'Aktarım ekle' }));
  await user.type(within(section).getByLabelText('Kaynak başlangıcı'), '2025-12-01');
  await user.type(within(section).getByLabelText('Kaynak bitişi'), '2025-12-31');
  await user.type(within(section).getByLabelText('Hedef başlangıcı'), '2026-01-01');
  await user.type(within(section).getByLabelText('Hedef bitişi'), '2026-01-31');
  await user.selectOptions(
    within(section).getByLabelText('Öneri gerekçesi'),
    'OPERATING_REQUIREMENT',
  );
  await user.click(within(section).getByRole('button', { name: 'Tam öneriyi incele' }));
  const review = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(review).getByText(/Kural 1 · Kurum geneli/)).toBeInTheDocument();
  expect(within(review).getByText(/2026-01-01, 2027-01-01/)).toBeInTheDocument();
  expect(within(review).getByText('Sağlık vaka türüne göre gruplama')).toBeInTheDocument();
  expect(
    within(review).getByText(/kaynak 2025-12-01–2025-12-31 → hedef 2026-01-01–2026-01-31/),
  ).toBeInTheDocument();
  fireEvent.change(within(section).getByLabelText('Yürürlük başlangıcı'), {
    target: { value: '2026-02-01' },
  });
  expect(within(review).getByText(/2026-01-01, 2027-01-01/)).toBeInTheDocument();
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  const password = await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await user.type(within(password).getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(within(password).getByRole('button', { name: 'Doğrula' }));
  await waitFor(() => expect(create).toHaveBeenCalledTimes(2));
  expect(create.mock.calls[0]?.[1]).toEqual(create.mock.calls[1]?.[1]);
  expect(create.mock.calls[0]?.[3]).toBe(create.mock.calls[1]?.[3]);
  expect(create.mock.calls[0]?.[1]).toMatchObject({
    expectedHeadId: null,
    supportedSchemaVersion: 2,
    supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1',
    reasonCode: 'OPERATING_REQUIREMENT',
    rules: [
      {
        payerId: null,
        effectiveFrom: '2026-01-01',
        grouping: 'HEALTH_CASE_TYPE',
        carryOvers: [
          {
            sourceFrom: '2025-12-01',
            sourceTo: '2025-12-31',
            targetFrom: '2026-01-01',
            targetTo: '2026-01-31',
          },
        ],
      },
    ],
  });
  expect(create.mock.calls[0]?.[2]).toBe('"none"');
});

it('binds source evidence to a frozen provisional rule ID and shows unverified coverage', async () => {
  const { user, services, section } = await fixture('policy.author');
  const create = vi.spyOn(services.ops.batchEligibility, 'createSchedule');
  await user.click(within(section).getByRole('button', { name: 'Kural ekle' }));
  await user.type(within(section).getByLabelText('Yürürlük başlangıcı'), '2026-01-01');
  await user.selectOptions(
    within(section).getByLabelText('Öneri gerekçesi'),
    'OPERATING_REQUIREMENT',
  );
  await user.click(within(section).getByRole('button', { name: 'Kaynak atfı ekle' }));
  const editor = within(section).getByTestId('source-evidence-editor');
  await user.type(within(editor).getByLabelText('Kaynak kimliği'), 'LOCAL-PDF-1');
  await user.type(within(editor).getByLabelText('Belge başlığı'), 'Pilot document');
  await user.type(within(editor).getByLabelText('Kaynak sürümü'), '1.9');
  await user.type(
    within(editor).getByLabelText('Kaynak baytlarının SHA-256 özeti'),
    'a'.repeat(64),
  );
  await user.type(within(editor).getByLabelText('Sayfa veya bölüm'), 'p. 19');
  await user.type(within(editor).getByLabelText('Kaynak kural kimliği'), 'MED-BATCH-001');
  await user.selectOptions(
    within(editor).getByLabelText('Girilen dayanak türü'),
    'PROJECT_BASELINE',
  );
  await user.click(within(section).getByRole('button', { name: 'Tam öneriyi incele' }));
  const review = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(review).getByText(/Pilot document/)).toBeInTheDocument();
  expect(within(review).getAllByText(/Atıflı/).length).toBeGreaterThan(0);
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  const password = await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await user.type(within(password).getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(within(password).getByRole('button', { name: 'Doğrula' }));
  await waitFor(() => expect(create).toHaveBeenCalled());
  const body = create.mock.calls.at(-1)![1];
  expect(body.supportedSourceEvidenceVersion).toBe(1);
  expect(body.rules[0]?.ruleId).toBe(body.sourceEvidence?.[0]?.ruleId);
  expect(body.sourceEvidence?.[0]).toMatchObject({ sourceId: 'LOCAL-PDF-1', locator: 'p. 19' });
}, 20_000);

it('preserves cloned source references and makes deliberate removal visible in review', async () => {
  const { user, services, section } = await fixture('policy.author');
  const context = directoryContextKey(services.store.getState());
  const publicationId = crypto.randomUUID();
  const scheduleId = crypto.randomUUID();
  const storedRuleId = crypto.randomUUID();
  vi.spyOn(services.ops.batchEligibility, 'schedule').mockResolvedValue({
    id: scheduleId,
    schemaVersion: 1,
    basePublicationId: null,
    authorId: crypto.randomUUID(),
    reasonCode: 'OPERATING_REQUIREMENT',
    createdAt: new Date().toISOString(),
    published: true,
    sourceCoverage: 'REFERENCED',
    sourceEvidence: [
      {
        ruleId: storedRuleId,
        sourceId: 'LOCAL-PDF-1',
        title: 'Pilot document',
        revision: '1.9',
        sha256: 'a'.repeat(64),
        locator: 'p. 19',
        sourceRuleId: 'MED-BATCH-001',
        basis: 'PROJECT_BASELINE',
      },
    ],
    rules: [
      {
        ruleId: storedRuleId,
        payerId: null,
        effectiveFrom: '2026-01-01',
        effectiveTo: null,
        grouping: 'NONE',
        carryOvers: [],
      },
    ],
  });
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'batch-eligibility', 'head'],
      { data: { publicationId, scheduleId, active: false }, etag: `"${publicationId}"` },
    ),
  );
  const copy = within(section).getByRole('button', { name: 'Yayını taslağa kopyala' });
  await waitFor(() => expect(copy).toBeEnabled());
  await user.click(copy);
  const editor = within(section).getByTestId('source-evidence-editor');
  expect(within(editor).getByLabelText('Belge başlığı')).toHaveValue('Pilot document');
  await user.click(within(editor).getByRole('button', { name: 'Kaynak atfını kaldır' }));
  expect(within(editor).getByText(/atıfsız kayıt/)).toBeInTheDocument();
  await user.selectOptions(
    within(section).getByLabelText('Öneri gerekçesi'),
    'CORRECT_CONFIGURATION',
  );
  await user.click(within(section).getByRole('button', { name: 'Tam öneriyi incele' }));
  const review = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(review).getAllByText(/Atıfsız/).length).toBeGreaterThan(0);
  expect(within(review).queryByText('Pilot document')).not.toBeInTheDocument();
}, 15_000);

it('requires explicit monthly choices and freezes their full effect in proposal review', async () => {
  const { user, section } = await fixture('policy.author');
  await user.click(within(section).getByRole('button', { name: 'Kural ekle' }));
  await user.type(within(section).getByLabelText('Yürürlük başlangıcı'), '2026-01-01');
  await user.click(within(section).getByRole('button', { name: 'Aylık sayım istisnası ekle' }));
  expect(
    within(section).getByText(
      'Aylık fatura sayımının koşulunu ve istisnanın etkisini seçin. Tüm tesisler seçeneği bu kuruma kayıtlı tesisleri kapsar.',
    ),
  ).toBeInTheDocument();
  expect(
    within(section).getByText(
      'Zorunlu: Gönderilmiş, İcmalde, İade, Onaylı, Kısmi onay, Ret, Ödenmiş',
    ),
  ).toBeInTheDocument();
  expect(within(section).getByLabelText('Taslak')).toBeInTheDocument();
  expect(within(section).getByLabelText('İptal')).toBeInTheDocument();
  await user.selectOptions(
    within(section).getByLabelText('Öneri gerekçesi'),
    'OPERATING_REQUIREMENT',
  );
  await user.click(within(section).getByRole('button', { name: 'Tam öneriyi incele' }));
  expect(
    screen.queryByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' }),
  ).not.toBeInTheDocument();
  expect(
    within(section)
      .getAllByRole('alert')
      .some((item) => item.textContent?.includes('Desteklenmeyen aylık')),
  ).toBe(true);
  await user.selectOptions(within(section).getByLabelText('Sayım tarihi'), 'INVOICE_DATE');
  await user.selectOptions(
    within(section).getByLabelText('Sayım havuzu'),
    'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS',
  );
  await user.selectOptions(within(section).getByLabelText('Sayım gruplaması'), 'NONE');
  await user.type(within(section).getByLabelText('Hariç eşik (sayı bundan küçük olmalı)'), '50');
  await user.selectOptions(within(section).getByLabelText('Kaldırılacak sınır'), 'MINIMUM');
  await user.click(within(section).getByRole('button', { name: 'Tam öneriyi incele' }));
  const dialog = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(dialog).getByText(/kurum içindeki tüm tesisler/)).toBeInTheDocument();
  expect(
    within(dialog).getByText(/Önceki takvim ayındaki fatura satırı sayısı < 50/),
  ).toBeInTheDocument();
  expect(
    within(dialog).getByText(
      /Gruplama: yok · Durumlar: Gönderilmiş, İcmalde, İade, Onaylı, Kısmi onay, Ret, Ödenmiş\./,
    ),
  ).toBeInTheDocument();
});

it('drops a readiness response and acknowledgement when the published head changes', async () => {
  const { user, services, section } = await fixture('policy.publisher');
  const context = directoryContextKey(services.store.getState());
  const first = crypto.randomUUID();
  const second = crypto.randomUUID();
  const scheduleId = crypto.randomUUID();
  vi.spyOn(services.ops.batchEligibility, 'schedule').mockResolvedValue({
    id: scheduleId,
    schemaVersion: 1,
    basePublicationId: null,
    authorId: crypto.randomUUID(),
    reasonCode: 'OPERATING_REQUIREMENT',
    createdAt: new Date().toISOString(),
    published: true,
    sourceEvidence: [],
    sourceCoverage: 'UNREFERENCED',
    rules: [
      {
        ruleId: crypto.randomUUID(),
        payerId: null,
        effectiveFrom: '2026-01-01',
        effectiveTo: null,
        grouping: 'HEALTH_CASE_TYPE',
        carryOvers: [],
      },
    ],
  });
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'batch-eligibility', 'head'],
      {
        data: { active: false, publicationId: first, scheduleId },
        etag: `"${first}"`,
      },
    ),
  );
  vi.spyOn(services.ops.batchEligibility, 'previewActivation').mockResolvedValue({
    ready: true,
    active: false,
    blockers: [],
    checkedPublicationId: first,
    reviewFingerprint: 'review',
    validatorVersion: 'batch-eligibility-v1',
    ruleCount: 1,
    groupingEnabledCount: 1,
    newGateAcknowledgementCode: 'enforce_batch_period_and_configured_grouping_v1',
  });
  await user.click(
    within(section).getByRole('button', { name: 'Etkinleştirme hazırlığını denetle' }),
  );
  expect(await within(section).findByText(/1 gruplama kuralı/)).toBeInTheDocument();
  await user.click(within(section).getByRole('checkbox'));
  await user.selectOptions(
    within(section).getByLabelText('Etkinleştirme gerekçesi'),
    'OPERATING_REQUIREMENT',
  );
  const activationReviewButton = within(section).getByRole('button', {
    name: 'Etkinleştirmeyi incele',
  });
  await waitFor(() => expect(activationReviewButton).toBeEnabled());
  await user.click(activationReviewButton);
  const activationReview = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(activationReview).getByText(first)).toBeInTheDocument();
  expect(
    within(activationReview).getByText(/1 kural · 1 sağlık gruplaması kuralı/),
  ).toBeInTheDocument();
  expect(
    within(activationReview).getByText(/Onaylanan koşul: İcmal dönem sınırı/),
  ).toBeInTheDocument();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'batch-eligibility', 'head'],
      {
        data: { active: false, publicationId: second, scheduleId: crypto.randomUUID() },
        etag: `"${second}"`,
      },
    ),
  );
  await waitFor(() =>
    expect(within(section).queryByText(/1 gruplama kuralı/)).not.toBeInTheDocument(),
  );
  expect(within(section).queryByRole('checkbox')).not.toBeInTheDocument();
  expect(
    screen.queryByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' }),
  ).not.toBeInTheDocument();
});

it('reviews the selected saved schedule before a separate publisher acts', async () => {
  const { user, services, section } = await fixture('policy.publisher');
  const context = directoryContextKey(services.store.getState());
  const scheduleId = crypto.randomUUID();
  const authorId = crypto.randomUUID();
  const publish = vi.spyOn(services.ops.batchEligibility, 'publishSchedule').mockResolvedValue({
    scheduleId,
    publicationId: crypto.randomUUID(),
  });
  vi.spyOn(services.ops.batchEligibility, 'schedule').mockResolvedValue({
    id: scheduleId,
    schemaVersion: 2,
    basePublicationId: null,
    authorId,
    reasonCode: 'OPERATING_REQUIREMENT',
    createdAt: new Date().toISOString(),
    published: false,
    sourceEvidence: [],
    sourceCoverage: 'UNREFERENCED',
    rules: [
      {
        ruleId: crypto.randomUUID(),
        payerId: null,
        effectiveFrom: '2026-04-01',
        effectiveTo: '2026-05-01',
        grouping: 'NONE',
        monthlyCountException: {
          definitionVersion: 'monthly-invoice-count-v1',
          dateBasis: 'INVOICE_DATE',
          cohort: 'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS',
          populationGrouping: 'NONE',
          statuses: [...MONTHLY_ORDINARY_STATUSES],
          countMode: 'INVOICE_ROWS',
          populationTiming: 'COMMAND_SNAPSHOT',
          sourceRelation: 'PREVIOUS_CALENDAR_MONTH',
          memberMode: 'ALL_MEMBERS_SOURCE_MONTH',
          thresholdExclusive: 50,
          waive: 'BOTH',
        },
        carryOvers: [
          {
            exceptionId: crypto.randomUUID(),
            sourceFrom: '2026-03-01',
            sourceTo: '2026-03-31',
            targetFrom: '2026-04-01',
            targetTo: '2026-04-30',
          },
        ],
      },
    ],
  });
  vi.spyOn(services.ops.batchEligibility, 'schedules').mockResolvedValue({
    items: [
      {
        id: scheduleId,
        basePublicationId: null,
        authorId,
        ruleCount: 1,
        createdAt: new Date().toISOString(),
        published: false,
      },
    ],
    nextCursor: null,
  });
  await services.queryClient.invalidateQueries({
    queryKey: ['admin-health-finance-policy', context, 'batch-eligibility', 'schedules'],
  });
  await user.click(await within(section).findByRole('button', { name: new RegExp(scheduleId) }));
  await within(section).findByText(new RegExp(authorId));
  await user.selectOptions(
    within(section).getByLabelText('Yayın gerekçesi'),
    'CORRECT_CONFIGURATION',
  );
  await user.click(within(section).getByRole('button', { name: 'Yayını incele' }));
  const review = screen.getByRole('dialog', { name: 'İcmal uygunluğu işlemini incele' });
  expect(within(review).getByText(scheduleId)).toBeInTheDocument();
  expect(within(review).getByText(authorId)).toBeInTheDocument();
  expect(within(review).getByText(/2026-04-01, 2026-05-01/)).toBeInTheDocument();
  expect(
    within(review).getByText(/kaynak 2026-03-01–2026-03-31 → hedef 2026-04-01–2026-04-30/),
  ).toBeInTheDocument();
  expect(
    within(review).getByText(/Önceki takvim ayındaki fatura satırı sayısı < 50/),
  ).toBeInTheDocument();
  expect(within(review).getByText(/kurum içindeki tüm tesisler/)).toBeInTheDocument();
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  await waitFor(() => expect(publish).toHaveBeenCalledTimes(1));
  expect(publish.mock.calls[0]?.[2]).toMatchObject({
    supportedSchemaVersion: 2,
    supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1',
    expectedHeadId: null,
    reasonCode: 'CORRECT_CONFIGURATION',
  });
});
