import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';
import type { Page } from '@playwright/test';

const fiscalItem = {
  id: '33333333-3333-4333-8333-333333333333',
  documentId: '22222222-2222-4222-8222-222222222222',
  providerOrganizationId: '11111111-1111-4111-8111-111111111111',
  xmlUuid: '55555555-5555-4555-8555-555555555555',
  rawSha256: 'a'.repeat(64),
  invoiceNumber: 'A-42',
  issueDate: '2026-11-01',
  profileId: 'TEMELFATURA',
  invoiceTypeCode: 'SATIS',
  currencyCode: 'TRY',
  payableAmount: '100.00',
  trustStatus: 'PARSED_UNVERIFIED',
  reviewStatus: 'UNMATCHED',
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-01T10:00:00Z',
  rowVersion: 1,
};

const manualInvoice = {
  id: '44444444-4444-4444-8444-444444444444',
  invoiceNumber: 'A-42',
  invoiceDate: '2026-11-01',
  currencyCode: 'TRY',
  payableAmount: '100.00',
  providerOrganizationId: fiscalItem.providerOrganizationId,
  source: 'MANUAL',
  status: 'DRAFT',
  rowVersion: 3,
};

async function installCandidateFixture(
  page: Page,
  mode: 'none' | 'many' | 'revocation' | 'response',
) {
  await page.addInitScript(
    ({ item, invoice, mode }) => {
      const fixture = {
        item: {
          ...item,
          payableAmount: mode === 'none' ? '100.0000007' : item.payableAmount,
          profileId: mode === 'response' ? 'TICARIFATURA' : item.profileId,
        } as typeof item & { invoiceId?: string },
        deny: false,
        writes: [] as string[],
        response: null as null | Record<string, unknown>,
        responseWrites: [] as string[],
      };
      (window as typeof window & { __fiscalFixture: typeof fixture }).__fiscalFixture = fixture;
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
        if (path === '/api/v1/me') {
          const response = await original(input, init);
          if (!response.ok) return response;
          const body = await response.json();
          for (const tenant of body.tenants ?? []) {
            tenant.permissions = [
              ...new Set([
                ...(tenant.permissions ?? []),
                'fiscal.edocument.read',
                'fiscal.edocument.match',
                'provider.read',
                'invoice.read',
                'invoice.manage',
                ...(mode === 'response'
                  ? ['fiscal.mock.manage', 'fiscal.mock.response.prepare']
                  : []),
              ]),
            ];
          }
          return new Response(JSON.stringify(body), {
            status: response.status,
            headers: response.headers,
          });
        }
        const json = (body: unknown, status = 200, headers?: Record<string, string>) =>
          new Response(JSON.stringify(body), {
            status,
            headers: { 'Content-Type': 'application/json', ...headers },
          });
        if (path === '/api/v1/fiscal/inbox') return json({ items: [fixture.item] });
        if (path === `/api/v1/fiscal/inbox/${item.id}`)
          return json({ item: fixture.item, history: [] }, 200, {
            ETag: `"${fixture.item.rowVersion}"`,
          });
        if (path === `/api/v1/fiscal/inbox/${item.id}/xml-validation` && method === 'GET')
          return json({ reused: false });
        if (path === `/api/v1/fiscal/inbox/${item.id}/signature-verification` && method === 'GET')
          return json({ reused: false });
        if (path === '/api/v1/fiscal/mock-match-catalog') return json({ items: [] });
        if (path === `/api/v1/fiscal/inbox/${item.id}/mock-response`) {
          if (method === 'GET')
            return json(
              { eligible: true, response: fixture.response },
              200,
              fixture.response ? { ETag: `"${fixture.response['rowVersion']}"` } : undefined,
            );
          fixture.responseWrites.push('create');
          const body =
            input instanceof Request
              ? ((await input.clone().json()) as Record<string, unknown>)
              : (JSON.parse(String(init?.body ?? '{}')) as Record<string, unknown>);
          fixture.response = {
            id: '99999999-9999-4999-8999-999999999999',
            inboxId: item.id,
            mailboxId: '88888888-8888-4888-8888-888888888888',
            entryId: '77777777-7777-4777-8777-777777777777',
            providerOrganizationId: item.providerOrganizationId,
            sourceSha256: item.rawSha256,
            fixtureSet: 'synthetic-v1',
            fixtureVersion: 1,
            policyVersion: 1,
            status: 'DRAFT',
            decision: body['decision'],
            reasonCode: body['reasonCode'],
            reasonText: body['reasonText'],
            contentRevision: 1,
            creatorId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
            rowVersion: 1,
            createdAt: '2026-11-12T10:00:00Z',
            updatedAt: '2026-11-12T10:00:00Z',
            attemptCount: 0,
          };
          return json(fixture.response, 201, { ETag: '"1"' });
        }
        if (path === `/api/v1/fiscal/inbox/${item.id}/mock-response-sla`)
          return json(
            {
              id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
              inboxId: item.id,
              mailboxId: '88888888-8888-4888-8888-888888888888',
              entryId: '77777777-7777-4777-8777-777777777777',
              workItemId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd',
              policyVersion: 1,
              receivedAt: '2026-11-12T10:00:00Z',
              reminderAt: '2026-11-19T10:00:00Z',
              dueAt: '2026-11-20T10:00:00Z',
              rowVersion: 1,
            },
            200,
            { ETag: '"1"' },
          );
        if (path === '/api/v1/fiscal/mock-mailboxes/88888888-8888-4888-8888-888888888888/clock')
          return json(
            {
              mailboxId: '88888888-8888-4888-8888-888888888888',
              currentUtc: '2026-11-12T10:00:00Z',
              effectiveAt: '2026-11-12T10:00:00Z',
              rowVersion: 1,
            },
            200,
            { ETag: '"1"' },
          );
        if (
          path ===
          `/api/v1/fiscal/inbox/${item.id}/mock-response/99999999-9999-4999-8999-999999999999/history`
        )
          return json({ items: [] });
        if (
          path ===
          `/api/v1/fiscal/inbox/${item.id}/mock-response/99999999-9999-4999-8999-999999999999/submit`
        ) {
          fixture.responseWrites.push('submit');
          fixture.response = {
            ...fixture.response,
            status: 'PENDING_APPROVAL',
            submittedRevision: 1,
            rowVersion: 2,
          };
          return json(fixture.response, 200, { ETag: '"2"' });
        }
        if (path === `/api/v1/fiscal/inbox/${item.id}/invoice-candidates`) {
          if (fixture.deny)
            return json(
              { type: 'about:blank', code: 'PERMISSION_DENIED', title: 'Denied', status: 403 },
              403,
            );
          const exact = {
            id: invoice.id,
            rowVersion: invoice.rowVersion,
            invoiceNumber: invoice.invoiceNumber,
            invoiceDate: invoice.invoiceDate,
            currencyCode: invoice.currencyCode,
            payableAmount: invoice.payableAmount,
            numberMatches: true,
            dateMatches: true,
            alreadyLinked: Boolean(fixture.item.invoiceId),
            associationEligible: !fixture.item.invoiceId,
          };
          if (mode === 'none')
            return json({
              inboxRowVersion: fixture.item.rowVersion,
              multiplicity: 'NONE',
              items: [],
              nextCursor: null,
            });
          if (fixture.item.invoiceId || mode === 'revocation' || url.searchParams.has('cursor'))
            return json({
              inboxRowVersion: fixture.item.rowVersion,
              multiplicity: mode === 'many' ? 'MANY' : 'ONE',
              items: [exact],
              nextCursor: null,
            });
          return json({
            inboxRowVersion: fixture.item.rowVersion,
            multiplicity: 'MANY',
            items: [
              {
                ...exact,
                id: '88888888-8888-4888-8888-888888888888',
                invoiceNumber: 'OTHER',
                invoiceDate: '2026-11-02',
                numberMatches: false,
                dateMatches: false,
                associationEligible: false,
              },
            ],
            nextCursor: 'second',
          });
        }
        if (path === `/api/v1/invoices/${invoice.id}`) return json(invoice, 200, { ETag: '"3"' });
        if (path === '/api/v1/providers')
          return json({
            items: [
              {
                tenantOrganizationId: item.providerOrganizationId,
                organizationName: 'Provider One',
                status: 'ACTIVE',
              },
            ],
          });
        if (path === '/api/v1/documents' || path === '/api/v1/invoices') return json({ items: [] });
        if (path === `/api/v1/fiscal/inbox/${item.id}/invoice` && method === 'PUT') {
          fixture.writes.push('link');
          if (mode === 'revocation')
            return json(
              { type: 'about:blank', code: 'VERSION_CONFLICT', title: 'Changed', status: 412 },
              412,
            );
          fixture.item = {
            ...fixture.item,
            invoiceId: invoice.id,
            reviewStatus: 'LINKED_TO_MANUAL_INVOICE',
            rowVersion: 2,
          };
          return json({ item: fixture.item, history: [] }, 200, { ETag: '"2"' });
        }
        return original(input, init);
      };
    },
    { item: fiscalItem, invoice: manualInvoice, mode },
  );
}

test('fiscal inbox and help stay usable at desktop and phone widths', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic browser layout proof only');
  await page.addInitScript((item) => {
    (window as typeof window & { __xmlChecks: number }).__xmlChecks = 0;
    (window as typeof window & { __signatureChecks: number }).__signatureChecks = 0;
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
      if (path === '/api/v1/me') {
        const response = await original(input, init);
        if (!response.ok) return response;
        const body = await response.json();
        for (const tenant of body.tenants ?? []) {
          tenant.permissions = [
            ...new Set([
              ...(tenant.permissions ?? []),
              'fiscal.edocument.read',
              'fiscal.edocument.import',
              'fiscal.edocument.match',
              'document.read',
              'document.upload',
              'provider.read',
              'invoice.read',
              'invoice.manage',
              'fiscal.signature.verify',
            ]),
          ];
        }
        return new Response(JSON.stringify(body), {
          status: response.status,
          headers: response.headers,
        });
      }
      const json = (body: unknown, headers?: Record<string, string>) =>
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json', ...headers },
        });
      if (path === '/api/v1/fiscal/inbox') return json({ items: [item] });
      if (path === `/api/v1/fiscal/inbox/${item.id}`)
        return json({ item, history: [] }, { ETag: '"1"' });
      if (path === `/api/v1/fiscal/inbox/${item.id}/xml-validation`) {
        if (method === 'GET') return json({ reused: false });
        (window as typeof window & { __xmlChecks: number }).__xmlChecks += 1;
        return json({
          reused: false,
          evidence: {
            id: '99999999-9999-4999-8999-999999999999',
            checkedBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
            checkedAt: '2026-11-12T10:00:00Z',
            rawSha256: item.rawSha256,
            xsd: 'PASS',
            rules: 'UNAVAILABLE',
            signature: 'NOT_CHECKED',
            engineVersion: 'local-1',
            policyVersion: 'public-1',
            schemaManifestSha256: 'b'.repeat(64),
            schemaArchiveSha256: 'c'.repeat(64),
          },
        });
      }
      if (path === '/api/v1/fiscal/signature-capability')
        return json({
          enabled: true,
          fixtureKey: 'signed-invoice-v1',
          fixtureSha256: 'e'.repeat(64),
          evaluationTimeIsCurrent: false,
          policy: {
            id: 'synthetic-1',
            version: '1',
            trustDomain: 'SYNTHETIC_TEST',
            rootSha256: 'c'.repeat(64),
            allowedSignerSha256: 'd'.repeat(64),
            policySha256: 'b'.repeat(64),
            evaluationTime: '2026-01-01T00:00:00Z',
          },
        });
      if (path === `/api/v1/fiscal/inbox/${item.id}/signature-verification`) {
        if (method === 'GET') return json({ reused: false });
        (window as typeof window & { __signatureChecks: number }).__signatureChecks += 1;
        return json({
          reused: false,
          evidence: {
            id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
            checkedBy: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
            checkedAt: '2026-11-12T10:00:00Z',
            rawSha256: item.rawSha256,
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
          },
        });
      }
      if (path === `/api/v1/fiscal/inbox/${item.id}/invoice-candidates`)
        return json({ inboxRowVersion: 1, multiplicity: 'NONE', items: [], nextCursor: null });
      if (path === '/api/v1/providers')
        return json({
          items: [
            {
              tenantOrganizationId: item.providerOrganizationId,
              organizationName: 'Provider One',
              status: 'ACTIVE',
            },
          ],
        });
      if (path === '/api/v1/documents' || path === '/api/v1/invoices') return json({ items: [] });
      return original(input, init);
    };
  }, fiscalItem);
  await page.goto('/fiscal/inbox');
  await signIn(page, 'financial.reviewer');
  await expect(page.getByTestId('fiscal-trust-notice')).toContainText(
    'XML okundu; mali geçerlilik ve imza doğrulanmadı.',
  );
  await expect(page.getByTestId('fiscal-inbox-table')).toBeVisible();
  await expect(page.getByTestId('page-guide')).toHaveCount(0);
  await page.getByRole('button', { name: 'XML belgesi ekle' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Dosya seç', { exact: true })).toBeVisible();
  await page.keyboard.press('Space');
  await expect(page.getByText('Dosya seç', { exact: true })).toHaveCount(0);
  await page.screenshot({
    path: testInfo.outputPath('fiscal-inbox-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  const help = page.getByRole('dialog');
  await expect(help).toContainText('Mali belge gelen kutusu');
  const box = await help.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.x).toBeGreaterThan(650);
  await page.keyboard.press('Escape');
  await expect(help).toBeHidden();
  await page.getByRole('link', { name: 'Aç', exact: true }).click();
  await expect(page.getByText('55555555-5555-4555-8555-555555555555')).toBeVisible();
  await expect(page.getByText('XML yapısı henüz kontrol edilmedi.')).toBeVisible();
  await expect(
    page.getByText('Bu kaynak ve ilke için henüz imza kontrolü kaydedilmedi.'),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => (window as typeof window & { __signatureChecks: number }).__signatureChecks,
    ),
  ).toBe(0);
  await page.getByRole('button', { name: 'İmzayı kontrol et' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('fiscal-signature-evidence')).toContainText(
    'Test imzalayanı kabul edildi',
  );
  await expect(page.getByTestId('fiscal-signature-evidence')).toContainText('Sertifika iptali');
  expect(
    await page.evaluate(
      () => (window as typeof window & { __signatureChecks: number }).__signatureChecks,
    ),
  ).toBe(1);
  expect(
    await page.evaluate(() => (window as typeof window & { __xmlChecks: number }).__xmlChecks),
  ).toBe(0);
  await page.getByRole('button', { name: 'XML yapısını kontrol et' }).click();
  await expect(page.getByText('Şemaya uygun')).toBeVisible();
  await expect(page.getByText('İş kuralları: kullanılamıyor')).toBeVisible();
  await expect(page.getByText('İmza: kontrol edilmedi')).toBeVisible();
  expect(
    await page.evaluate(() => (window as typeof window & { __xmlChecks: number }).__xmlChecks),
  ).toBe(1);
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  await expect(page.getByRole('dialog')).toContainText(
    'Şemaya uygun olsa bile iş kuralları ve imza kontrol edilmiş sayılmaz',
  );
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByTestId('fiscal-trust-notice')).toBeVisible();
  await page.screenshot({
    path: testInfo.outputPath('fiscal-detail-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.getByRole('link', { name: 'Mali belge gelen kutusu' }).first().click();
  await expect(page.getByTestId('fiscal-inbox-table')).toHaveCount(0);
  await expect(page.getByText('A-42')).toBeVisible();
  await page.screenshot({
    path: testInfo.outputPath('fiscal-inbox-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
});

test('candidate NONE keeps exact source amount and never offers association', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic browser candidate proof only');
  await installCandidateFixture(page, 'none');
  await page.goto('/fiscal/inbox/33333333-3333-4333-8333-333333333333');
  await signIn(page, 'financial.reviewer');
  await expect(page.getByText('100.0000007')).toBeVisible();
  await expect(page.getByText('XML’deki tutar (yuvarlanmamış)')).toBeVisible();
  await expect(page.getByText(/Aynı sağlayıcı, para birimi/)).toBeVisible();
  await expect(page.getByRole('radio')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  await page.screenshot({
    path: testInfo.outputPath('candidate-none-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
});

test('candidate paging, keyboard selection, explicit link and linked state stay usable on phone', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic browser candidate proof only');
  await installCandidateFixture(page, 'many');
  await page.goto('/fiscal/inbox/33333333-3333-4333-8333-333333333333');
  await signIn(page, 'financial.reviewer');
  await expect(page.getByText(/Şu anda birden çok tutar eşleşmesi/)).toBeVisible();
  await expect(
    page.getByText('Fatura numarası XML ile farklı · Fatura tarihi XML ile farklı'),
  ).toBeVisible();
  await expect(page.getByRole('radio', { name: /OTHER/ })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  expect(
    await page.evaluate(
      () =>
        (window as typeof window & { __fiscalFixture: { writes: string[] } }).__fiscalFixture
          .writes,
    ),
  ).toEqual([]);
  await page.screenshot({
    path: testInfo.outputPath('candidate-mismatch-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Sonraki sayfa' }).click();
  const choice = page.getByRole('radio', { name: /A-42/ });
  await expect(choice).toBeEnabled();
  await choice.focus();
  await page.keyboard.press('Space');
  await expect(choice).toBeChecked();
  await expect(page.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeEnabled();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('candidate-selected-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Faturayı ilişkilendir' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText('Zaten ilişkili')).toBeVisible();
  await expect(page.getByRole('radio', { name: /A-42/ })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'İlişkiyi kaldır' })).toBeEnabled();
  expect(
    await page.evaluate(
      () =>
        (window as typeof window & { __fiscalFixture: { writes: string[] } }).__fiscalFixture
          .writes,
    ),
  ).toEqual(['link']);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('candidate-linked-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
});

test('candidate 403 after conflict hides stale rows and selection', async ({ page }, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic browser candidate proof only');
  await installCandidateFixture(page, 'revocation');
  await page.goto('/fiscal/inbox/33333333-3333-4333-8333-333333333333');
  await signIn(page, 'financial.reviewer');
  await page.getByRole('radio', { name: /A-42/ }).click();
  await page.getByRole('button', { name: 'Faturayı ilişkilendir' }).click();
  await expect(page.getByRole('button', { name: 'Güncel durumu yükle' })).toBeVisible();
  await page.evaluate(() => {
    (window as typeof window & { __fiscalFixture: { deny: boolean } }).__fiscalFixture.deny = true;
  });
  await page.getByRole('button', { name: 'Güncel durumu yükle' }).click();
  await expect(page.getByRole('radio', { name: /A-42/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Faturayı ilişkilendir' })).toBeDisabled();
  await page.screenshot({
    path: testInfo.outputPath('candidate-revoked-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
});

test('commercial synthetic response needs a deliberate reasoned draft and submission', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Isolated synthetic response browser proof only');
  await installCandidateFixture(page, 'response');
  await page.goto(`/fiscal/inbox/${fiscalItem.id}`);
  await signIn(page, 'financial.reviewer');
  await expect(page.getByText('Henüz yanıt taslağı yok.')).toBeVisible();
  expect(
    await page.evaluate(
      () =>
        (window as typeof window & { __fiscalFixture: { responseWrites: string[] } })
          .__fiscalFixture.responseWrites,
    ),
  ).toEqual([]);
  await page.getByLabel('Karar').selectOption('REJECT');
  await page.getByLabel('Gerekçe kodu').fill('WRONG_AMOUNT');
  await page.getByLabel('Gerekçe metni').fill('Tutar uyuşmuyor');
  await page.getByRole('button', { name: 'Taslak oluştur' }).click();
  await expect(page.getByTestId('fiscal-response-view')).toContainText('WRONG_AMOUNT');
  await page.getByRole('button', { name: 'Onaya sun' }).click();
  await expect(page.getByTestId('fiscal-response-view')).toContainText('Ayrı onay bekliyor');
  await expect(page.getByText(/yalnızca yerel simülatörü etkiler/)).toBeVisible();
  expect(
    await page.evaluate(
      () =>
        (window as typeof window & { __fiscalFixture: { responseWrites: string[] } })
          .__fiscalFixture.responseWrites,
    ),
  ).toEqual(['create', 'submit']);
  await page.screenshot({
    path: testInfo.outputPath('synthetic-response-pending-desktop.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.screenshot({
    path: testInfo.outputPath('synthetic-response-pending-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
});
