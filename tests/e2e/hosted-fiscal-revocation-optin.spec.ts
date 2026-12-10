import { createHash, randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { expect, request as apiRequest, test } from '@playwright/test';
import { HostedActor, origin, recordEvidence, signIn } from './hosted-acceptance-support';

const v2Hash = '87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62';
const goodHash = 'd56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65';
const revokedHash = '86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0';
const v2XMLUUID = '9ec7c81d-2d3f-4d8a-bc78-3f60e5a2974c';
const priorV1InboxID = '01a1cf25-998f-750d-b18f-a1155f1656c8';
const fixtureDir = 'internal/fiscal/signature/testdata/v2/';
const digest = (bytes: Buffer) => createHash('sha256').update(bytes).digest('hex');

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_CRL_WRITE'] !== '1' ||
    process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'] ||
    !process.env['KAPSORA_ACCEPTANCE_OUTPUT'] ||
    process.env['E2E_EXISTING_UI_URL'] !== origin,
  'Explicit hosted CRL write acceptance and exact https://bioindex.net origin required',
);

test('hosted v2 signed invoice and supplied CRLs remain separate fiscal evidence', async ({
  browser,
}) => {
  test.setTimeout(300_000);
  if (origin !== 'https://bioindex.net' || new URL(origin).protocol !== 'https:')
    throw new Error('Unexpected hosted origin');
  const finance = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const payer = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const page = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const payerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const ids: Record<string, string> = { runId: `HOSTED_CRL_${randomUUID()}` };
  const observedFinancialWrites: string[] = [];
  let stage = 'preflight';
  const receipt = () =>
    recordEvidence('hosted-fiscal-revocation', {
      ids,
      stage,
      v2Hash,
      goodHash,
      revokedHash,
      observedFinancialWrites,
    });
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (
      url.origin === origin &&
      !['GET', 'HEAD', 'OPTIONS'].includes(request.method()) &&
      /\/api\/v1\/(?:invoices|payments|billing)\b/.test(url.pathname)
    )
      observedFinancialWrites.push(`${request.method()} ${url.pathname}`);
  });
  try {
    await finance.login('financial.reviewer');
    await payer.login('payer.approver');
    const known = await finance.call<{ item?: { xmlUuid: string; rawSha256: string } }>(
      'GET',
      `/api/v1/fiscal/inbox/${priorV1InboxID}`,
      undefined,
      { expected: [200, 404] },
    );
    if (
      known.status === 200 &&
      known.data.item?.xmlUuid?.toLowerCase() === v2XMLUUID &&
      known.data.item.rawSha256 !== v2Hash
    )
      throw new Error(
        'Existing v1 inbox owns v2 XML UUID with different bytes; no hosted upload attempted',
      );
    const capability = (
      await finance.call<{
        enabled: boolean;
        revocation?: { enabled: boolean; fixtureSha256: string };
      }>('GET', '/api/v1/fiscal/signature-capability')
    ).data;
    expect(capability.enabled && capability.revocation?.enabled).toBe(true);
    expect(capability.revocation?.fixtureSha256).toBe(v2Hash);
    const tenants = (
      await finance.call<{ items: Array<{ id: string; code: string }> }>('GET', '/api/v1/tenants')
    ).data.items;
    const tenantId = tenants.find((item) => item.code === 'DEMO_A')?.id;
    expect(tenantId).toMatch(/^[0-9a-f-]{36}$/);
    const fixtureResponse = await finance.context.fetch(
      origin + '/api/v1/fiscal/signature-fixtures/signed-invoice-v2',
      {
        headers: {
          Origin: origin,
          Referer: origin + '/',
          'X-Kapsora-App': 'backoffice',
          'X-Tenant-ID': tenantId!,
        },
        maxRedirects: 0,
        timeout: 30_000,
      },
    );
    expect(fixtureResponse.status()).toBe(200);
    const xml = Buffer.from(await fixtureResponse.body());
    expect(digest(xml)).toBe(v2Hash);
    expect(xml.toString('utf8').toLowerCase()).toContain(v2XMLUUID);
    const providers = (
      await finance.call<{ items: Array<{ tenantOrganizationId: string; status: string }> }>(
        'GET',
        '/api/v1/providers',
      )
    ).data.items;
    const providerId = providers.find((item) => item.status === 'ACTIVE')?.tenantOrganizationId;
    expect(providerId).toMatch(/^[0-9a-f-]{36}$/);
    stage = 'normal document upload';
    await receipt();
    await signIn(page, 'financial.reviewer', 'backoffice');
    await page.goto(origin + '/fiscal/inbox');
    await page.getByRole('button', { name: 'XML belgesi ekle' }).click();
    let panel = page.locator('#fiscal-import-panel');
    await panel.locator('select').first().selectOption(providerId!);
    await panel
      .getByLabel('XML yükle')
      .setInputFiles({
        name: 'synthetic-signed-invoice-v2.xml',
        mimeType: 'application/xml',
        buffer: xml,
      });
    const reserved = page.waitForResponse(
      (r) =>
        new URL(r.url()).origin === origin &&
        new URL(r.url()).pathname === '/api/v1/documents' &&
        r.request().method() === 'POST',
    );
    const completed = page.waitForResponse(
      (r) =>
        new URL(r.url()).origin === origin &&
        /\/api\/v1\/documents\/[0-9a-f-]+\/complete$/.test(new URL(r.url()).pathname) &&
        r.request().method() === 'POST',
    );
    await panel.locator('button').filter({ hasText: 'XML yükle' }).click();
    const reservation = await reserved;
    expect(reservation.status()).toBe(201);
    ids['documentId'] = ((await reservation.json()) as { document: { id: string } }).document.id;
    expect((await completed).status()).toBe(200);
    stage = 'actual scanner';
    await receipt();
    await expect
      .poll(
        async () =>
          (
            await finance.call<{ scanStatus: string }>(
              'GET',
              `/api/v1/documents/${ids['documentId']}`,
            )
          ).data.scanStatus,
        { timeout: 180_000, intervals: [2000, 4000, 8000] },
      )
      .toBe('CLEAN');
    await page.reload();
    await page.getByRole('button', { name: 'XML belgesi ekle' }).click();
    panel = page.locator('#fiscal-import-panel');
    await panel.locator('select').first().selectOption(providerId!);
    await panel.locator('form select').first().selectOption(ids['documentId']!);
    stage = 'fiscal import';
    await receipt();
    const imported = page.waitForResponse(
      (r) =>
        new URL(r.url()).origin === origin &&
        new URL(r.url()).pathname === '/api/v1/fiscal/inbox' &&
        r.request().method() === 'POST',
    );
    await panel.getByRole('button', { name: 'XML içe aktar' }).click();
    const importResponse = await imported;
    expect([200, 201]).toContain(importResponse.status());
    const importBody = (await importResponse.json()) as { id?: string; item?: { id: string } };
    ids['inboxId'] = importBody.item?.id ?? importBody.id!;
    const inboxPath = `/api/v1/fiscal/inbox/${ids['inboxId']}`;
    const before = (
      await finance.call<{
        item: { trustStatus: string; invoiceId?: string | null; rowVersion: number };
      }>('GET', inboxPath)
    ).data.item;
    expect(before.trustStatus).toBe('PARSED_UNVERIFIED');
    expect(before.invoiceId ?? null).toBeNull();
    stage = 'signature and CRLs';
    await receipt();
    await page.goto(origin + `/fiscal/inbox/${ids['inboxId']}`);
    await page.getByRole('button', { name: 'İmzayı kontrol et' }).click();
    await expect(page.getByTestId('fiscal-signature-evidence')).toContainText(
      'Test imzalayanı kabul edildi',
    );
    const signature = (
      await finance.call<{
        evidence: {
          id: string;
          integrity: string;
          signer: string;
          revocation: string;
          rawSha256: string;
        };
      }>('GET', inboxPath + '/signature-verification')
    ).data.evidence;
    expect(signature).toMatchObject({
      integrity: 'PASS',
      signer: 'PASS',
      revocation: 'NOT_CHECKED',
      rawSha256: v2Hash,
    });
    ids['signatureEvidenceId'] = signature.id;
    for (const [name, hash] of [
      ['good.crl.der', goodHash],
      ['revoked.crl.der', revokedHash],
    ] as const) {
      const bytes = readFileSync(fixtureDir + name);
      expect(digest(bytes)).toBe(hash);
      await page
        .locator('#fiscal-crl-file')
        .setInputFiles({ name, mimeType: 'application/pkix-crl', buffer: bytes });
      const checked = page.waitForResponse(
        (r) =>
          new URL(r.url()).origin === origin &&
          new URL(r.url()).pathname === inboxPath + '/revocation-verification' &&
          r.request().method() === 'POST',
      );
      await page.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" }).click();
      expect((await checked).status()).toBe(200);
      await expect(page.getByTestId('fiscal-revocation-history')).toContainText(hash);
    }
    const history = (
      await finance.call<{
        evidence: Array<{ outcome: string; crlSha256: string; signatureEvidenceId: string }>;
      }>('GET', inboxPath + '/revocation-verification')
    ).data.evidence;
    expect(history.map((row) => [row.crlSha256, row.outcome]).sort()).toEqual(
      [
        [goodHash, 'GOOD'],
        [revokedHash, 'REVOKED'],
      ].sort(),
    );
    for (const row of history) expect(row.signatureEvidenceId).toBe(signature.id);
    const after = (
      await finance.call<{
        item: { trustStatus: string; invoiceId?: string | null; rowVersion: number };
      }>('GET', inboxPath)
    ).data.item;
    expect(after.trustStatus).toBe('PARSED_UNVERIFIED');
    expect(after.invoiceId ?? null).toBeNull();
    expect(after.rowVersion).toBe(before.rowVersion);
    expect(observedFinancialWrites).toEqual([]);
    stage = 'payer read and denied write';
    await receipt();
    await signIn(payerPage, 'payer.approver', 'backoffice');
    await payerPage.goto(origin + `/fiscal/inbox/${ids['inboxId']}`);
    await expect(payerPage.getByTestId('fiscal-revocation-history')).toContainText(goodHash);
    await expect(payerPage.locator('#fiscal-crl-file')).toHaveCount(0);
    const denied = await payer.call(
      'POST',
      inboxPath + '/revocation-verification',
      {
        signatureEvidenceId: signature.id,
        crlDerBase64: readFileSync(fixtureDir + 'good.crl.der').toString('base64'),
      },
      { etag: `"${before.rowVersion}"`, expected: 403 },
    );
    expect(denied.status).toBe(403);
    stage = 'complete';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([finance.close(), payer.close(), page.close(), payerPage.close()]);
  }
});
