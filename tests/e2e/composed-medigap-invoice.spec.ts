import { existsSync, readFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { join } from 'node:path';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { syntheticPDF } from './synthetic-pdf';
import {
  HostedActor,
  evidenceDirectory,
  origin,
  promoteSyntheticDocument,
  readCohort,
  recordEvidence,
  signIn,
} from './composed-medigap-local-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(process.env['E2E_REAL_API'] !== '1' || !origin, 'isolated local API fixture required');

test('local composed MEDIGAP claim reaches exact invoice', async ({ browser }) => {
  test.setTimeout(300_000);
  const cohort = readCohort();
  const prior = JSON.parse(
    readFileSync(join(evidenceDirectory, 'composed-medigap-browser.json'), 'utf8'),
  ) as { ids: Record<string, string>; states: Record<string, string> };
  expect(prior.states['claim']).toBe('APPROVED');
  const claimId = prior.ids['claimId']!;
  const page = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  page.setDefaultTimeout(15_000);
  const billing = new HostedActor(await apiRequest.newContext(), 'provider', true);
  const ids: Record<string, string> = { claimId, runId: cohort.runId };
  const priorInvoicePath = join(evidenceDirectory, 'composed-medigap-invoice.json');
  if (existsSync(priorInvoicePath)) {
    const saved = JSON.parse(readFileSync(priorInvoicePath, 'utf8')) as {
      ids: Record<string, string>;
    };
    if (saved.ids['claimId'] === claimId) Object.assign(ids, saved.ids);
  }
  let stage = 'claim readiness';
  const receipt = () => recordEvidence('composed-medigap-invoice', { ids, stage });
  try {
    await signIn(page, 'billing.a', 'provider');
    await billing.login('billing.a');
    const claimPath = `/api/v1/claims/${claimId}`;
    const claim = (await billing.call<S<'Claim'>>('GET', claimPath)).data;
    expect(['APPROVED', 'INVOICED']).toContain(claim.status);
    if (claim.status === 'APPROVED') {
      const ready = (
        await billing.call<S<'ClaimInvoiceReadiness'>>('GET', claimPath + '/invoice-readiness')
      ).data;
      expect(ready.ready).toBe(true);
      expect(Number(ready.approvedTotal)).toBe(400);
    }
    let invoice: S<'Invoice'>;
    if (ids['invoiceId']) {
      invoice = (await billing.call<S<'Invoice'>>('GET', `/api/v1/invoices/${ids['invoiceId']}`))
        .data;
    } else {
      await page.goto(`${origin}/portal/billing/invoices/new?claims=${claimId}&currency=TRY`);
      const header = page.getByTestId('invoice-header');
      await header.locator('[name="domainCode"]').selectOption('HEALTH');
      await header.locator('[name="payerChoice"]').selectOption('__tenant__');
      const invoiceNumber = `LOCALJ-${randomUUID().slice(0, 12)}`;
      await header.locator('[name="invoiceNumber"]').fill(invoiceNumber);
      await header.locator('[name="lineExtensionAmount"]').fill('400');
      await header.locator('[name="taxAmount"]').fill('0');
      await header.locator('[name="payableAmount"]').fill('400');
      const created = page.waitForResponse(
        (r) => new URL(r.url()).pathname === '/api/v1/invoices' && r.request().method() === 'POST',
      );
      await page.getByRole('button', { name: 'Kaydet', exact: true }).click();
      const createResponse = await created;
      expect(createResponse.status()).toBe(201);
      invoice = (await createResponse.json()) as S<'Invoice'>;
      ids['invoiceId'] = invoice.id;
    }
    const invoiceNumber = invoice.invoiceNumber;
    stage = 'invoice draft';
    await receipt();
    const invoicePath = `/api/v1/invoices/${invoice.id}`;
    await page.goto(`${origin}/portal/billing/invoices/${invoice.id}?claims=${claimId}`);
    if (!invoice.allocations.length) {
      const allocation = page.getByTestId('allocation-row').filter({ hasText: claim.reference });
      await allocation.getByRole('textbox').fill('400');
      const allocated = page.waitForResponse(
        (r) => new URL(r.url()).pathname === invoicePath + '/allocations',
      );
      await page.getByRole('button', { name: 'Dağıtımı kaydet', exact: true }).click();
      expect((await allocated).status()).toBe(200);
    }
    if (!ids['invoiceDocumentId']) {
      const upload = page.getByTestId('document-upload-form');
      await upload.getByLabel(/Dosya seç/).setInputFiles({
        name: `local-j-invoice-${invoice.id.slice(0, 8)}.pdf`,
        mimeType: 'application/pdf',
        buffer: syntheticPDF(),
      });
      await upload.getByLabel(/Belge türü/).selectOption('INVOICE');
      const reserved = page.waitForResponse(
        (r) => new URL(r.url()).pathname === '/api/v1/documents' && r.request().method() === 'POST',
      );
      // The reservation row has no sha256 until the browser has sent the bytes and
      // completed the upload, so the scan stand-in below must wait for /complete.
      const completed = page.waitForResponse(
        (r) =>
          /^\/api\/v1\/documents\/[0-9a-f-]+\/complete$/.test(new URL(r.url()).pathname) &&
          r.request().method() === 'POST',
      );
      await upload.getByRole('button', { name: 'Belge yükle', exact: true }).click();
      const response = await reserved;
      expect(response.status()).toBe(201);
      ids['invoiceDocumentId'] = (
        (await response.json()) as { document: S<'Document'> }
      ).document.id;
      await receipt();
      const completedResponse = await completed;
      expect(completedResponse.status()).toBe(200);
      expect(new URL(completedResponse.url()).pathname).toBe(
        `/api/v1/documents/${ids['invoiceDocumentId']}/complete`,
      );
    }
    const documentId = ids['invoiceDocumentId']!;
    promoteSyntheticDocument(documentId);
    const toAttach = await billing.call<S<'Invoice'>>('GET', invoicePath);
    if (!toAttach.data.documentId)
      await billing.call<S<'Invoice'>>(
        'PATCH',
        invoicePath,
        { documentId },
        { etag: toAttach.etag },
      );
    const current = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
    expect(current.documentId).toBe(documentId);
    expect(current.allocations.map((row) => row.claimId)).toEqual([claimId]);
    expect(Number(current.allocations[0]!.allocatedAmount)).toBe(400);
    await page.reload();
    if (current.status === 'DRAFT') {
      const submitted = page.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === invoicePath + '/submit' && r.request().method() === 'POST',
      );
      await page.getByTestId('invoice-submit').click();
      expect((await submitted).status()).toBe(200);
    }
    const final = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
    expect(final.status).toBe('SUBMITTED');
    expect(final.invoiceNumber).toBe(invoiceNumber);
    expect(Number(final.payableAmount)).toBe(400);
    expect(final.allocations.map((row) => row.claimId)).toEqual([claimId]);
    await page.screenshot({
      path: join(evidenceDirectory, 'invoice-final.png'),
      fullPage: true,
    });
    stage = 'exact submitted invoice reread';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([billing.close(), page.close()]);
  }
});
