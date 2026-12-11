import { expect, test } from '@playwright/test';
import { signIn } from './onboarding-checks';

test('synthetic mailbox stages a scanned fixture and polls only on explicit actions', async ({
  page,
}, testInfo) => {
  test.skip(process.env['E2E_REAL_API'] === '1', 'Synthetic browser fixture only');
  const providerId = '11111111-1111-4111-8111-111111111111';
  const mailboxId = '33333333-3333-4333-8333-333333333333';
  const documentId = '22222222-2222-4222-8222-222222222222';
  const inboxId = '44444444-4444-4444-8444-444444444444';
  await page.addInitScript(
    ({ providerId, mailboxId, documentId, inboxId }) => {
      const box = {
        id: mailboxId,
        providerOrganizationId: providerId,
        fixtureSet: 'synthetic-v1',
        fixtureVersion: 1,
        enabled: true,
        committedSequence: 0,
        rowVersion: 1,
        createdAt: '2026-11-12T08:00:00Z',
        updatedAt: '2026-11-12T08:00:00Z',
      };
      const fixture = {
        key: 'sample-a',
        sha256: 'a'.repeat(64),
        xmlUuid: '55555555-5555-4555-8555-555555555555',
        syntheticReceivedAt: '2026-11-12T08:00:00Z',
      };
      const state = {
        box,
        entries: [] as Array<Record<string, unknown>>,
        writes: [] as Array<{ kind: string; ifMatch: string | null; key: string | null }>,
      };
      (window as typeof window & { __mockMailbox: typeof state }).__mockMailbox = state;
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
                'fiscal.edocument.import',
                'document.read',
                'document.upload',
                'provider.read',
              ]),
            ];
          return new Response(JSON.stringify(body), {
            status: response.status,
            headers: response.headers,
          });
        }
        const json = (body: unknown, status = 200, etag?: string) =>
          new Response(JSON.stringify(body), {
            status,
            headers: { 'Content-Type': 'application/json', ...(etag ? { ETag: etag } : {}) },
          });
        if (path === '/api/v1/fiscal/mock-capability')
          return json({
            enabled: true,
            fixtureSet: 'synthetic-v1',
            fixtureVersion: 1,
            fixtures: [fixture],
          });
        if (path === `/api/v1/fiscal/mock-fixtures/${fixture.key}`)
          return new Response('<Invoice/>', {
            status: 200,
            headers: {
              'Content-Type': 'application/xml',
              'Content-Disposition': 'attachment; filename="sample-a.xml"',
            },
          });
        if (path === '/api/v1/fiscal/mock-mailboxes')
          return json({ items: [state.box], nextCursor: null });
        if (path === `/api/v1/fiscal/mock-mailboxes/${mailboxId}` && method === 'GET')
          return json(
            { mailbox: state.box, entries: state.entries, activeRun: null },
            200,
            `"${state.box.rowVersion}"`,
          );
        if (path === `/api/v1/fiscal/mock-mailboxes/${mailboxId}/history`)
          return json({ items: [], nextCursor: null });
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
        if (path === '/api/v1/documents')
          return json({
            items: [
              {
                id: documentId,
                originalFilename: 'sample-a.xml',
                contentType: 'application/xml',
                ownerOrganizationId: providerId,
                sha256: fixture.sha256,
                scanStatus: 'CLEAN',
                downloadable: true,
              },
            ],
            nextCursor: null,
          });
        if (path === `/api/v1/fiscal/mock-mailboxes/${mailboxId}/entries` && method === 'POST') {
          state.writes.push({
            kind: 'enroll',
            ifMatch: headers.get('If-Match'),
            key: headers.get('Idempotency-Key'),
          });
          const entry = {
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
          };
          state.entries = [entry];
          state.box = { ...state.box, rowVersion: 2 };
          return json(entry, 201);
        }
        if (path === `/api/v1/fiscal/mock-mailboxes/${mailboxId}/runs` && method === 'POST') {
          state.writes.push({
            kind: 'poll',
            ifMatch: headers.get('If-Match'),
            key: headers.get('Idempotency-Key'),
          });
          state.entries = [{ ...state.entries[0], outcome: 'IMPORTED', inboxId }];
          state.box = { ...state.box, rowVersion: 3, committedSequence: 1 };
          return json({
            id: '88888888-8888-4888-8888-888888888888',
            mailboxId,
            mailboxVersion: 2,
            pageSize: 10,
            startingSequence: 0,
            endingSequence: 1,
            status: 'COMPLETE',
            leaseExpiresAt: '2026-11-12T08:01:00Z',
            createdAt: '2026-11-12T08:00:00Z',
          });
        }
        return original(input, init);
      };
    },
    { providerId, mailboxId, documentId, inboxId },
  );
  await page.goto('/fiscal/mock-mailboxes');
  await signIn(page, 'financial.reviewer');
  await expect(page.getByText('Yalnızca sentetik simülatör.', { exact: false })).toBeVisible();
  await expect(page.getByRole('link', { name: providerId })).toBeVisible();
  expect(
    await page.evaluate(
      () =>
        (window as typeof window & { __mockMailbox: { writes: unknown[] } }).__mockMailbox.writes,
    ),
  ).toEqual([]);
  await page.getByRole('link', { name: providerId }).click();
  await expect(page.getByText('Henüz örnek eklenmedi.')).toBeVisible();
  await page.getByRole('button', { name: 'Yardım', exact: true }).click();
  await expect(page.getByRole('dialog')).toContainText('Sentetik posta kutusu işlemleri');
  await page.keyboard.press('Escape');
  await page.getByRole('combobox', { name: 'Sentetik örnek' }).selectOption('sample-a');
  const download = page.waitForEvent('download', { timeout: 5_000 });
  await page.getByRole('button', { name: "Örnek XML'i indir" }).click();
  expect((await download).suggestedFilename()).toBe('sample-a.xml');
  await page.getByRole('combobox', { name: 'Eşleşen TEMİZ belge' }).selectOption(documentId);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect.poll(async () => (await page.locator('header').first().boundingBox())?.y).toBe(0);
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-top-viewport.png'),
    animations: 'disabled',
  });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect.poll(async () => (await page.locator('header').first().boundingBox())?.y).toBe(0);
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-scrolled-viewport.png'),
    animations: 'disabled',
  });
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-staged-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
  await page.getByRole('button', { name: 'Seçili örneği ekle' }).click();
  await expect(page.getByText('Kayıtlı')).toBeVisible();
  await page.getByRole('button', { name: 'Bir sayfa yokla' }).click();
  await expect(
    page.getByRole('link', { name: 'Doğrulanmamış inceleme kaydını aç' }),
  ).toHaveAttribute('href', `/fiscal/inbox/${inboxId}`);
  const writes = await page.evaluate(
    () =>
      (
        window as typeof window & {
          __mockMailbox: {
            writes: Array<{ kind: string; ifMatch: string | null; key: string | null }>;
          };
        }
      ).__mockMailbox.writes,
  );
  expect(writes.map((write) => [write.kind, write.ifMatch])).toEqual([
    ['enroll', '"1"'],
    ['poll', '"2"'],
  ]);
  expect(writes.every((write) => Boolean(write.key))).toBe(true);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true);
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect.poll(async () => (await page.locator('header').first().boundingBox())?.y).toBe(0);
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-imported-top-viewport.png'),
    animations: 'disabled',
  });
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect.poll(async () => (await page.locator('header').first().boundingBox())?.y).toBe(0);
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-imported-scrolled-viewport.png'),
    animations: 'disabled',
  });
  await page.screenshot({
    path: testInfo.outputPath('mock-mailbox-imported-phone.png'),
    animations: 'disabled',
    fullPage: true,
  });
});
