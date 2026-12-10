import { ApiError } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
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

async function fixture(username: string, path = '/admin/health-finance-policy') {
  const services = createServices({ baseUrl: 'http://mock.test' });
  render(<App services={services} history={createMemoryHistory({ initialEntries: [path] })} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  if (path.endsWith('health-finance-policy'))
    await screen.findByTestId('health-finance-policy-page');
  return { services, user };
}

it('allows a policy reader without directory or lodging grants and hides writes', async () => {
  const { services } = await fixture('policy.reader');
  expect(await screen.findByText(/Henüz kural sürümü yayımlanmadı/)).toBeInTheDocument();
  expect(await screen.findAllByText(/Varsayılan/)).not.toHaveLength(0);
  expect(
    screen.queryByRole('button', { name: /Kural değerini gözden geçir/ }),
  ).not.toBeInTheDocument();
  expect(services.store.getState().activeTenant?.canReadHealthFinancePolicy).toBe(true);
  expect(services.store.getState().activeTenant?.canReadTenantSettings).toBe(false);
});

it('pins the empty-head ETag when starting a complete draft', async () => {
  const { services, user } = await fixture('policy.author');
  const submit = vi.spyOn(services.ops.healthFinancePolicy, 'submitSchedule');
  await user.click(await screen.findByRole('button', { name: 'Boş ilk öneriyi başlat' }));
  const ctx = directoryContextKey(services.store.getState());
  act(() =>
    services.queryClient.setQueryData(['admin-health-finance-policy', ctx, 'head'], {
      data: { headRevisionId: crypto.randomUUID(), schedule: null },
      etag: '"changed"',
    }),
  );
  await user.selectOptions(screen.getAllByLabelText('Gerekçe').at(-1)!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Önerinin tamamını gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(review).toHaveTextContent('0 aralığın tamamını');
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  const password = await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await user.type(within(password).getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(within(password).getByRole('button', { name: 'Doğrula' }));
  await waitFor(() => expect(submit).toHaveBeenCalled());
  expect(submit.mock.calls[0]?.[2]).toBe('"none"');
});

async function confirmStepUp(user: ReturnType<typeof userEvent.setup>) {
  const review = await screen.findByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  const password = await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
  await user.type(within(password).getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(within(password).getByRole('button', { name: 'Doğrula' }));
}

async function prepareBooleanContent(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByText(/Henüz kural sürümü yayımlanmadı/);
  await user.selectOptions(
    screen.getByLabelText('Politika alanı'),
    'billing.invoice_requires_image',
  );
  await user.selectOptions(screen.getByLabelText('Değer'), 'false');
  await user.selectOptions(screen.getAllByLabelText('Gerekçe')[0]!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Kural değerini gözden geçir' }));
}

it('reviews the selected payer identity and keeps it frozen if the form selection changes', async () => {
  const { services, user } = await fixture('policy.author');
  const create = vi.spyOn(services.ops.healthFinancePolicy, 'createContent');
  await screen.findByText(/Henüz kural sürümü yayımlanmadı/);
  await user.selectOptions(
    screen.getByLabelText('Politika alanı'),
    'health.inpatient.backdate_days',
  );
  await user.selectOptions(screen.getByLabelText('Kapsam'), 'payer');
  const payerSelect = screen.getByLabelText('Ödeyen') as HTMLSelectElement;
  await waitFor(() =>
    expect(Array.from(payerSelect.options).filter((option) => option.value).length).toBeGreaterThan(
      1,
    ),
  );
  const [first, second] = Array.from(payerSelect.options).filter((option) => option.value);
  await user.selectOptions(payerSelect, first!.value);
  await user.type(screen.getByLabelText('Değer'), '10');
  await user.selectOptions(screen.getAllByLabelText('Gerekçe')[0]!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Kural değerini gözden geçir' }));

  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(review).toHaveTextContent('Yatış geriye dönük gün sınırı · Ödeyen · 10');
  expect(review).toHaveTextContent(`Ödeyen: ${first!.text} · ${first!.value}`);
  fireEvent.change(payerSelect, { target: { value: second!.value } });
  expect(review).toHaveTextContent(`Ödeyen: ${first!.text} · ${first!.value}`);
  expect(review).not.toHaveTextContent(second!.value);

  await confirmStepUp(user);
  await waitFor(() => expect(create).toHaveBeenCalled());
  for (const call of create.mock.calls) {
    expect(call[1]).toMatchObject({
      key: 'health.inpatient.backdate_days',
      scope: 'payer',
      payerId: first!.value,
    });
  }
});

it('retries an uncertain content command with its exact body and idempotency key', async () => {
  const { services, user } = await fixture('policy.author');
  const original = services.ops.healthFinancePolicy.createContent;
  const create = vi
    .spyOn(services.ops.healthFinancePolicy, 'createContent')
    .mockImplementationOnce(original)
    .mockImplementationOnce(async (...args) => {
      await original(...args);
      throw new Error('lost response');
    })
    .mockImplementation(original);
  await prepareBooleanContent(user);
  await confirmStepUp(user);
  expect(await screen.findByText(/Sonuç belirsiz/)).toBeInTheDocument();
  expect(screen.getByLabelText('Politika alanı')).toBeDisabled();
  await user.click(screen.getByRole('button', { name: 'Aynı isteği yeniden dene' }));
  await waitFor(() => expect(create).toHaveBeenCalledTimes(3));
  expect(create.mock.calls[1]).toEqual(create.mock.calls[2]);
  expect(await screen.findByText(/İçerik oluşturuldu/)).toBeInTheDocument();
});

it('keeps an existing content version visible after a stale complete proposal', async () => {
  const { services, user } = await fixture('policy.author');
  await prepareBooleanContent(user);
  await confirmStepUp(user);
  const created = await screen.findByText(/İçerik oluşturuldu/);
  const contentId = created.textContent!.match(/[0-9a-f-]{36}/)?.[0];
  expect(contentId).toBeTruthy();
  const submit = vi.spyOn(services.ops.healthFinancePolicy, 'submitSchedule').mockRejectedValueOnce(
    new ApiError({
      type: 'about:blank',
      title: 'Stale',
      status: 412,
      code: 'ETAG_MISMATCH',
      traceId: '',
    }),
  );
  await user.click(screen.getByRole('button', { name: 'Boş ilk öneriyi başlat' }));
  await user.click(screen.getByRole('button', { name: 'Aralık ekle' }));
  await user.selectOptions(screen.getByLabelText('İçerik sürümü 1'), contentId!);
  await user.type(screen.getByLabelText('Geçerlilik başlangıcı 1'), '2026-01-01');
  await user.selectOptions(screen.getAllByLabelText('Gerekçe').at(-1)!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Önerinin tamamını gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(review).toHaveTextContent('Fatura görseli zorunluluğu');
  expect(review).toHaveTextContent(contentId!);
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  await waitFor(() => expect(submit).toHaveBeenCalledOnce());
  expect(await screen.findByText(/Yayımlanmış çizelge değişti/)).toBeInTheDocument();
  expect(screen.getByText(new RegExp(contentId!))).toBeInTheDocument();
});

it('freezes an authored source reference in content review and reads its advisory coverage', async () => {
  const { services, user } = await fixture('policy.author');
  const create = vi.spyOn(services.ops.healthFinancePolicy, 'createContent');
  await screen.findByText(/Henüz kural sürümü yayımlanmadı/);
  await user.selectOptions(
    screen.getByLabelText('Politika alanı'),
    'billing.invoice_requires_image',
  );
  await user.selectOptions(screen.getByLabelText('Değer'), 'false');
  await user.selectOptions(screen.getAllByLabelText('Gerekçe')[0]!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Kaynak atfı ekle' }));
  const editor = screen.getByTestId('source-evidence-editor');
  await user.type(within(editor).getByLabelText('Kaynak kimliği'), 'LOCAL-PDF-1');
  await user.type(within(editor).getByLabelText('Belge başlığı'), 'Pilot document');
  await user.type(within(editor).getByLabelText('Kaynak sürümü'), '1.9');
  fireEvent.change(within(editor).getByLabelText('Kaynak baytlarının SHA-256 özeti'), {
    target: { value: 'a'.repeat(64) },
  });
  await user.type(within(editor).getByLabelText('Sayfa veya bölüm'), 'p. 19');
  await user.type(within(editor).getByLabelText('Kaynak kural kimliği'), 'MED-BATCH-001');
  await user.selectOptions(within(editor).getByLabelText('Girilen dayanak türü'), 'INTERPRETATION');
  expect(screen.getByRole('button', { name: 'Kural değerini gözden geçir' })).toBeDisabled();
  await user.type(
    within(editor).getByLabelText('Yorum veya sınır notu'),
    'Local numeric mapping only',
  );
  await user.click(screen.getByRole('button', { name: 'Kural değerini gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(within(review).getByText(/Yorum içeriyor/)).toBeInTheDocument();
  expect(within(review).getByText(/Local numeric mapping only/)).toBeInTheDocument();
  await confirmStepUp(user);
  await waitFor(() => expect(create).toHaveBeenCalled());
  expect(create.mock.calls.at(-1)?.[1]).toMatchObject({
    supportedSourceEvidenceVersion: 1,
    sourceEvidence: [{ sourceId: 'LOCAL-PDF-1', basis: 'INTERPRETATION', locator: 'p. 19' }],
  });
  expect(await screen.findByText(/İçerik oluşturuldu/)).toBeInTheDocument();
  expect(await screen.findByText(/Pilot document/)).toBeInTheDocument();
}, 20_000);

it('keeps the reviewed publication source snapshot when schedule cache changes', async () => {
  const { services, user } = await fixture('policy.publisher');
  const context = directoryContextKey(services.store.getState());
  const scheduleId = crypto.randomUUID();
  const authorId = crypto.randomUUID();
  const interval = {
    contentVersionId: crypto.randomUUID(),
    key: 'billing.invoice_requires_image' as const,
    kind: 'boolean' as const,
    scope: 'tenant' as const,
    payerId: null,
    currency: null,
    value: 'false',
    authorId,
    effectiveFrom: '2026-01-01',
    effectiveTo: null,
    sourceCoverage: 'REFERENCED' as const,
    sourceEvidence: [
      {
        sourceId: 'LOCAL-PDF-1',
        title: 'Original source',
        revision: '1.9',
        sha256: 'a'.repeat(64),
        locator: 'p. 19',
        sourceRuleId: 'MED-BATCH-001',
        basis: 'PROJECT_BASELINE' as const,
      },
    ],
  };
  const schedule = {
    scheduleRevisionId: scheduleId,
    expectedHeadId: null,
    headRevisionId: null,
    authorId,
    published: false,
    entries: [interval],
  };
  vi.spyOn(services.ops.healthFinancePolicy, 'schedule').mockResolvedValue(schedule);
  vi.spyOn(services.ops.healthFinancePolicy, 'schedules').mockResolvedValue({
    items: [
      {
        scheduleRevisionId: scheduleId,
        expectedHeadId: null,
        authorId,
        published: false,
        entryCount: 1,
        createdAt: new Date().toISOString(),
      },
    ],
    nextCursor: null,
  });
  const publish = vi.spyOn(services.ops.healthFinancePolicy, 'publishSchedule').mockResolvedValue({
    contentVersionId: null,
    scheduleRevisionId: scheduleId,
    headRevisionId: scheduleId,
  });
  await services.queryClient.invalidateQueries({
    queryKey: ['admin-health-finance-policy', context, 'schedules'],
  });
  await user.click(await screen.findByRole('button', { name: new RegExp(scheduleId) }));
  await screen.findByText(/Original source/);
  await user.selectOptions(screen.getAllByLabelText('Gerekçe').at(-1)!, 'OPERATING_REQUIREMENT');
  await user.click(screen.getByRole('button', { name: 'Yayımlamayı gözden geçir' }));
  const review = screen.getByRole('dialog', { name: 'Politika işlemini gözden geçir' });
  expect(within(review).getByText(/Original source/)).toBeInTheDocument();
  act(() =>
    services.queryClient.setQueryData(
      ['admin-health-finance-policy', context, 'schedule', scheduleId],
      {
        ...schedule,
        entries: [
          {
            ...interval,
            sourceEvidence: [{ ...interval.sourceEvidence[0]!, title: 'Changed source' }],
          },
        ],
      },
    ),
  );
  expect(within(review).getByText(/Original source/)).toBeInTheDocument();
  expect(within(review).queryByText(/Changed source/)).not.toBeInTheDocument();
  await user.click(within(review).getByRole('button', { name: 'Onayla' }));
  await waitFor(() => expect(publish).toHaveBeenCalledOnce());
  expect(publish.mock.calls[0]?.[1]).toBe(scheduleId);
  expect(publish.mock.calls[0]?.[2]).toMatchObject({ supportedSourceEvidenceVersion: 1 });
}, 20_000);
