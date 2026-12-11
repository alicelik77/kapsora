import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test('small synthetic matching cohort requires explicit enrollment, seal and run', async ({
  page,
}, testInfo) => {
  test.skip(
    process.env['E2E_REAL_API'] === '1',
    'Isolated browser UI fixture; real API journey runs separately',
  );
  await page.addInitScript(() => {
    const providerId = '11111111-1111-4111-8111-111111111111';
    const cohortId = '22222222-2222-4222-8222-222222222222';
    const runId = '55555555-5555-4555-8555-555555555555';
    const ids = (index: number) => ({
      inboxId: `33333333-3333-4333-8333-${String(index + 1).padStart(12, '0')}`,
      documentId: `44444444-4444-4444-8444-${String(index + 1).padStart(12, '0')}`,
    });
    const scenario = {
      key: 'synthetic-match-small-v1',
      sourceCount: 4,
      targetCount: 4,
      generatorVersion: 'v1',
      policyVersion: 'v1',
      manifestSha256: 'b'.repeat(64),
      targetSetSha256: 'c'.repeat(64),
    };
    const cohort = {
      id: cohortId,
      providerOrganizationId: providerId,
      scenarioKey: scenario.key,
      fixtureSet: 'synthetic-match',
      fixtureVersion: 1,
      generatorVersion: 'v1',
      policyVersion: 'v1',
      manifestSha256: scenario.manifestSha256,
      targetSetSha256: scenario.targetSetSha256,
      sourceCount: 4,
      targetCount: 4,
      enrolledCount: 0,
      latestRunId: null as string | null,
      state: 'OPEN',
      rowVersion: 1,
      createdBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      createdAt: '2026-11-12T10:00:00Z',
      sealedAt: null as string | null,
      completedAt: null as string | null,
    };
    const state = {
      cohort,
      writes: [] as Array<{
        action: string;
        ifMatch: string | null;
        key: string | null;
        body?: unknown;
      }>,
    };
    (window as typeof window & { __matchFixture: typeof state }).__matchFixture = state;
    const original = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const url = new URL(
        typeof input === 'string' ? input : input instanceof Request ? input.url : String(input),
        location.href,
      );
      const path = url.pathname;
      const method = (
        init?.method ?? (input instanceof Request ? input.method : 'GET')
      ).toUpperCase();
      const headers = input instanceof Request ? input.headers : new Headers(init?.headers);
      const json = (body: unknown, status = 200, extra?: Record<string, string>) =>
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': 'application/json', ...extra },
        });
      if (path === '/api/v1/me') {
        const response = await original(input, init);
        if (!response.ok) return response;
        const body = await response.json();
        for (const tenant of body.tenants ?? [])
          tenant.permissions = [
            ...new Set([
              ...(tenant.permissions ?? []),
              'fiscal.mock.manage',
              'fiscal.edocument.read',
              'fiscal.edocument.match',
              'document.read',
              'provider.read',
            ]),
          ];
        return json(body, response.status);
      }
      if (path === '/api/v1/fiscal/mock-match-catalog') return json({ items: [scenario] });
      if (path === '/api/v1/providers')
        return json({
          items: [
            {
              tenantOrganizationId: providerId,
              organizationName: 'Provider One',
              status: 'ACTIVE',
            },
          ],
        });
      if (path === '/api/v1/fiscal/mock-match-cohorts') {
        if (method === 'GET') return json({ items: [state.cohort], nextCursor: null });
        state.writes.push({
          action: 'create',
          ifMatch: headers.get('If-Match'),
          key: headers.get('Idempotency-Key'),
        });
        return json(state.cohort, 201, { ETag: '"1"' });
      }
      if (path === `/api/v1/fiscal/mock-match-cohorts/${cohortId}`)
        return json(state.cohort, 200, { ETag: `"${state.cohort.rowVersion}"` });
      if (path === '/api/v1/fiscal/inbox')
        return json({
          items: Array.from({ length: 4 }, (_, index) => ({
            id: ids(index).inboxId,
            documentId: ids(index).documentId,
            providerOrganizationId: providerId,
            rawSha256: 'a'.repeat(64),
            invoiceNumber: `INVOICE-${index}`,
            issueDate: '2026-11-12',
            currencyCode: 'TRY',
            payableAmount: '100.00',
            trustStatus: 'PARSED_UNVERIFIED',
            reviewStatus: 'UNMATCHED',
            xmlUuid: `66666666-6666-4666-8666-${String(index + 1).padStart(12, '0')}`,
            createdAt: '2026-11-12T10:00:00Z',
            updatedAt: '2026-11-12T10:00:00Z',
            rowVersion: 1,
          })),
        });
      if (path.startsWith('/api/v1/documents/'))
        return json(
          {
            id: path.split('/').pop(),
            ownerOrganizationId: providerId,
            scanStatus: 'CLEAN',
            downloadable: true,
          },
          200,
          { ETag: '"1"' },
        );
      if (path.startsWith('/api/v1/fiscal/mock-match-fixtures/'))
        return new Response('<Invoice/>', {
          status: 200,
          headers: { 'Content-Type': 'application/xml' },
        });
      if (path === `/api/v1/fiscal/mock-match-cohorts/${cohortId}/sources`) {
        const body =
          input instanceof Request
            ? await input.clone().json()
            : JSON.parse(String(init?.body ?? '{}'));
        state.writes.push({
          action: 'enroll',
          ifMatch: headers.get('If-Match'),
          key: headers.get('Idempotency-Key'),
          body,
        });
        state.cohort.enrolledCount += 1;
        state.cohort.rowVersion += 1;
        return json(state.cohort, 200, { ETag: `"${state.cohort.rowVersion}"` });
      }
      if (path === `/api/v1/fiscal/mock-match-cohorts/${cohortId}/seal`) {
        state.writes.push({
          action: 'seal',
          ifMatch: headers.get('If-Match'),
          key: headers.get('Idempotency-Key'),
        });
        state.cohort.state = 'SEALED';
        state.cohort.sealedAt = '2026-11-12T10:01:00Z';
        state.cohort.rowVersion += 1;
        return json(state.cohort, 200, { ETag: `"${state.cohort.rowVersion}"` });
      }
      const result = {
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
      };
      if (path === `/api/v1/fiscal/mock-match-cohorts/${cohortId}/runs`) {
        state.writes.push({
          action: 'run',
          ifMatch: headers.get('If-Match'),
          key: headers.get('Idempotency-Key'),
        });
        state.cohort.state = 'COMPLETE';
        state.cohort.latestRunId = runId;
        state.cohort.completedAt = '2026-11-12T10:02:00Z';
        state.cohort.rowVersion += 1;
        return json(result);
      }
      if (path === `/api/v1/fiscal/mock-match-runs/${runId}`) return json(result);
      if (path === `/api/v1/fiscal/mock-match-runs/${runId}/traces`) {
        const all = ['SYNTHETIC_MATCHED', 'AMBIGUOUS', 'UNKNOWN_PROVIDER', 'UNMATCHED'] as const;
        const items = all
          .map((outcome, index) => ({
            sequence: index,
            inboxId: ids(index).inboxId,
            rawSha256: 'a'.repeat(64),
            outcome,
            reasonCode: [
              'EXACT_UNIQUE',
              'MULTIPLE_EXACT_TARGETS',
              'PROVIDER_MAPPING_UNRESOLVED',
              'NO_EXACT_TARGET',
            ][index],
            ...(index === 0 ? { targetKey: 'TARGET-0000' } : {}),
            observedAt: '2026-11-12T10:02:00Z',
          }))
          .filter(
            (trace) =>
              !url.searchParams.get('outcome') || trace.outcome === url.searchParams.get('outcome'),
          );
        return json({ items, nextCursor: null });
      }
      return original(input, init);
    };
  });
  await page.goto('/fiscal/mock-match-cohorts');
  await signIn(page, 'financial.reviewer');
  await page
    .getByRole('combobox', { name: 'Sağlayıcı' })
    .selectOption('11111111-1111-4111-8111-111111111111');
  await page.getByRole('button', { name: 'Grup oluştur' }).click();
  await expect(page.getByRole('heading', { name: 'Örnek belge grubu' })).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: "Bu örnek XML'i indir" }).click();
  expect((await download).suggestedFilename()).toBe('synthetic-match-0.xml');
  for (let index = 0; index < 4; index += 1) {
    await page
      .getByRole('combobox', { name: 'İçe aktarılmış inceleme kaydı' })
      .selectOption(`33333333-3333-4333-8333-${String(index + 1).padStart(12, '0')}`);
    await page.getByRole('button', { name: 'Seçili kaynağı ekle' }).click();
    await expect(page.getByText(`4 kaynaktan ${index + 1} eklendi`)).toBeVisible();
  }
  await page.getByRole('button', { name: 'Grubu kilitle ve hazırla' }).click();
  await expect(page.getByText('Hazır', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Eşleştiriciyi çalıştır' }).click();
  await expect(page.getByText('TARGET-0000', { exact: false })).toBeVisible();
  await page.getByRole('combobox', { name: 'Sonuç filtresi' }).selectOption('AMBIGUOUS');
  await expect(page.getByText('Birden çok tam hedef')).toBeVisible();
  await expect(page.getByText('Tek tam hedef')).toHaveCount(0);
  const writes = await page.evaluate(
    () =>
      (
        window as typeof window & {
          __matchFixture: {
            writes: Array<{ action: string; ifMatch: string | null; key: string | null }>;
          };
        }
      ).__matchFixture.writes,
  );
  expect(writes.map((write) => [write.action, write.ifMatch])).toEqual([
    ['create', null],
    ['enroll', '"1"'],
    ['enroll', '"2"'],
    ['enroll', '"3"'],
    ['enroll', '"4"'],
    ['seal', '"5"'],
    ['run', '"6"'],
  ]);
  expect(writes.every((write) => Boolean(write.key))).toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('synthetic-match-complete-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(
    true,
  );
  await page.screenshot({
    path: testInfo.outputPath('synthetic-match-complete-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
});
