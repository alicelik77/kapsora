import { readFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { expect, request as apiRequest, test } from '@playwright/test';
import {
  HostedActor,
  origin,
  promoteSyntheticDocument,
  recordEvidence,
  signIn,
} from './composed-medigap-local-support';

const fixtureDir = 'internal/fiscal/signature/testdata/v2/';
const invoiceHash = '87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62';
const goodHash = 'd56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65';
const revokedHash = '86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0';

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['E2E_LOCAL_FISCAL_REVOCATION'] !== '1' ||
    process.env['E2E_REAL_API'] !== '1' ||
    !origin,
  'Opt-in local composed CRL journey requires a real loopback API',
);

test('uploaded v2 invoice has separate GOOD and REVOKED CRL evidence in browser', async ({
  browser,
}, info) => {
  test.setTimeout(240_000);
  const url = new URL(origin);
  if (url.hostname !== '127.0.0.1' && url.hostname !== 'localhost')
    throw new Error('Loopback UI required');
  const page = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const payerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const finance = new HostedActor(await apiRequest.newContext(), 'backoffice', true);
  const payer = new HostedActor(await apiRequest.newContext(), 'backoffice', true);
  const ids: Record<string, string> = { runId: `CRL_LOCAL_${randomUUID()}` };
  if (process.env['E2E_LOCAL_FISCAL_RESUME'] === '1') {
    const saved = JSON.parse(
      readFileSync('tmp/composed-browser-fixture/evidence/local-fiscal-revocation.json', 'utf8'),
    ) as { ids: Record<string, string> };
    Object.assign(ids, saved.ids);
  }
  let stage = 'login';
  const receipt = () =>
    recordEvidence('local-fiscal-revocation', { ids, stage, invoiceHash, goodHash, revokedHash });
  try {
    await signIn(page, 'financial.reviewer', 'backoffice');
    await finance.login('financial.reviewer');
    await payer.login('payer.approver');
    const providers = (
      await finance.call<{ items: Array<{ tenantOrganizationId: string }> }>(
        'GET',
        '/api/v1/providers',
      )
    ).data.items;
    const providerId = providers.find((p) => p.tenantOrganizationId)?.tenantOrganizationId;
    expect(providerId).toMatch(/^[0-9a-f-]{36}$/);
    if (!ids['inboxId']) {
      stage = 'normal XML upload';
      await receipt();
      await page.goto(`${origin}/fiscal/inbox`);
      await page.getByRole('button', { name: 'XML belgesi ekle' }).click();
      const panel = page.locator('#fiscal-import-panel');
      await panel.locator('select').first().selectOption(providerId!);
      await panel.getByLabel('XML yükle').setInputFiles({
        name: 'synthetic-signed-invoice-v2.xml',
        mimeType: 'application/xml',
        buffer: readFileSync(fixtureDir + 'signed_invoice.xml'),
      });
      const reserved = page.waitForResponse(
        (r) => new URL(r.url()).pathname === '/api/v1/documents' && r.request().method() === 'POST',
      );
      const completed = page.waitForResponse(
        (r) =>
          /\/api\/v1\/documents\/[0-9a-f-]+\/complete$/.test(new URL(r.url()).pathname) &&
          r.request().method() === 'POST',
      );
      await panel.locator('button').filter({ hasText: 'XML yükle' }).click();
      const upload = await reserved;
      expect(upload.status()).toBe(201);
      ids['documentId'] = ((await upload.json()) as { document: { id: string } }).document.id;
      expect((await completed).status()).toBe(200);
      try {
        promoteSyntheticDocument(ids['documentId']!);
      } catch {
        throw new Error('Isolated scanner promotion failed');
      }
      stage = 'clean source import';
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
        )
        .toBe('CLEAN');
      await expect(panel.getByRole('button', { name: 'XML içe aktar' })).toBeEnabled({
        timeout: 20_000,
      });
      const imported = page.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === '/api/v1/fiscal/inbox' && r.request().method() === 'POST',
      );
      await panel.getByRole('button', { name: 'XML içe aktar' }).click();
      const importResponse = await imported;
      expect([200, 201]).toContain(importResponse.status());
      const importBody = (await importResponse.json()) as { id?: string; item?: { id: string } };
      ids['inboxId'] = importBody.item?.id ?? importBody.id!;
      expect(ids['inboxId']).toMatch(/^[0-9a-f-]{36}$/);
    }
    stage = 'signature verification';
    await receipt();
    await page.goto(`${origin}/fiscal/inbox/${ids['inboxId']}`);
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
      }>('GET', `/api/v1/fiscal/inbox/${ids['inboxId']}/signature-verification`)
    ).data.evidence;
    expect(signature).toMatchObject({
      integrity: 'PASS',
      signer: 'PASS',
      revocation: 'NOT_CHECKED',
      rawSha256: invoiceHash,
    });
    ids['signatureEvidenceId'] = signature.id;
    stage = 'good and revoked CRL uploads';
    await receipt();
    const crlInput = page.locator('#fiscal-crl-file');
    const history = page.getByTestId('fiscal-revocation-history');
    for (const [name, hash] of [
      ['good.crl.der', goodHash],
      ['revoked.crl.der', revokedHash],
    ] as const) {
      await crlInput.setInputFiles({
        name,
        mimeType: 'application/pkix-crl',
        buffer: readFileSync(fixtureDir + name),
      });
      const checked = page.waitForResponse(
        (r) =>
          new URL(r.url()).pathname ===
            `/api/v1/fiscal/inbox/${ids['inboxId']}/revocation-verification` &&
          r.request().method() === 'POST',
      );
      await page.getByRole('button', { name: "Sağlanan CRL'yi kontrol et" }).click();
      expect((await checked).status()).toBe(200);
      await expect(history).toContainText(hash);
    }
    const evidence = (
      await finance.call<{
        evidence: Array<{
          outcome: string;
          crlSha256: string;
          signatureEvidenceId: string;
          rawSha256: string;
        }>;
      }>('GET', `/api/v1/fiscal/inbox/${ids['inboxId']}/revocation-verification`)
    ).data.evidence;
    expect(evidence.map((e) => [e.crlSha256, e.outcome]).sort()).toEqual(
      [
        [goodHash, 'GOOD'],
        [revokedHash, 'REVOKED'],
      ].sort(),
    );
    for (const row of evidence)
      expect(row).toMatchObject({ signatureEvidenceId: signature.id, rawSha256: invoiceHash });
    stage = 'desktop and mobile reread';
    await receipt();
    await page.reload();
    await expect(page.getByTestId('fiscal-revocation-history')).toContainText(goodHash);
    await expect(page.getByTestId('fiscal-revocation-history')).toContainText(revokedHash);
    await page.screenshot({
      path: info.outputPath('fiscal-revocation-desktop.png'),
      fullPage: true,
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByTestId('fiscal-revocation-history')).toBeVisible();
    await page.screenshot({
      path: info.outputPath('fiscal-revocation-mobile.png'),
      fullPage: true,
    });
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
    ).toBe(true);
    stage = 'payer read only history';
    await receipt();
    await signIn(payerPage, 'payer.approver', 'backoffice');
    await payerPage.goto(`${origin}/fiscal/inbox/${ids['inboxId']}`);
    await expect(payerPage.getByTestId('fiscal-revocation-history')).toContainText(goodHash);
    await expect(payerPage.locator('#fiscal-crl-file')).toHaveCount(0);
    const denied = await payer.call(
      'POST',
      `/api/v1/fiscal/inbox/${ids['inboxId']}/revocation-verification`,
      {
        signatureEvidenceId: signature.id,
        crlDerBase64: readFileSync(fixtureDir + 'good.crl.der').toString('base64'),
      },
      { etag: '"1"', expected: 403 },
    );
    expect(denied.status).toBe(403);
    stage = 'complete';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([finance.close(), payer.close(), page.close(), payerPage.close()]);
  }
});
