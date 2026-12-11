import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, request as apiRequest, test, type Page } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { syntheticPDF } from './synthetic-pdf';
import {
  HostedActor,
  origin,
  readCohort,
  recordEvidence,
  signIn,
} from './hosted-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const amount = '400';
function micros(value: string) {
  const [whole, fraction = ''] = value.split('.');
  return BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
}
async function stepUpIfAsked(page: Page) {
  const dialog = page.getByRole('dialog', { name: 'Parolanızı doğrulayın' });
  if (await dialog.isVisible()) {
    await dialog.getByLabel(/^Parola/).fill(process.env['KAPSORA_CHECK_DEMO_PASSWORD']!);
    await dialog.getByRole('button', { name: 'Doğrula', exact: true }).click();
    await expect(dialog).toBeHidden();
  }
}

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'] ||
    !process.env['KAPSORA_HOSTED_COHORT'],
  'requires explicit hosted synthetic-write opt-in and new cohort',
);

test('hosted approved health claim reaches paid internal settlement', async ({ browser }) => {
  test.setTimeout(300_000);
  const cohort = readCohort();
  const payerOrganizationId = cohort['payerOrganizationId'] as string;
  expect(payerOrganizationId).toMatch(/^[0-9a-f-]{36}$/);
  const healthReceiptPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-health-acceptance.json',
  );
  expect(existsSync(healthReceiptPath), 'health chain must complete first').toBe(true);
  const healthReceipt = JSON.parse(readFileSync(healthReceiptPath, 'utf8')) as {
    ids: Record<string, string>;
    states: Record<string, string>;
  };
  expect(healthReceipt.ids['runId']).toBe(cohort.runId);
  expect(healthReceipt.states['claim']).toBe('APPROVED');
  const claimId = healthReceipt.ids['claimId']!;
  const priorPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-health-billing-acceptance.json',
  );
  const prior = existsSync(priorPath)
    ? (JSON.parse(readFileSync(priorPath, 'utf8')) as { ids: Record<string, string> })
    : undefined;
  const ids: Record<string, string> = { runId: cohort.runId, claimId };
  if (prior?.ids['runId'] === cohort.runId && prior.ids['claimId'] === claimId)
    Object.assign(ids, prior.ids);
  let stage = 'claim source';
  const receipt = () => recordEvidence('hosted-health-billing-acceptance', { ids, stage });
  const billingPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const reviewerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const approverPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  for (const page of [billingPage, reviewerPage, approverPage]) page.setDefaultTimeout(15_000);
  const billing = new HostedActor(await apiRequest.newContext(), 'provider');
  const reviewer = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const approver = new HostedActor(await apiRequest.newContext(), 'backoffice');
  try {
    await billing.login('billing.a');
    await reviewer.login('financial.reviewer');
    await approver.login('payer.approver');
    await signIn(billingPage, 'billing.a', 'provider');
    await signIn(reviewerPage, 'financial.reviewer', 'backoffice');
    await signIn(approverPage, 'payer.approver', 'backoffice');
    const claimPath = `/api/v1/claims/${claimId}`;
    const claim = (await billing.call<S<'Claim'>>('GET', claimPath)).data;
    expect(claim).toMatchObject({
      personId: cohort.health.personId,
      providerOrganizationId: cohort.health.providerOrganizationId,
      domainCode: 'HEALTH',
    });
    if (!ids['invoiceId']) {
      expect(claim.status).toBe('APPROVED');
      const ready = (
        await billing.call<S<'ClaimInvoiceReadiness'>>('GET', claimPath + '/invoice-readiness')
      ).data;
      expect(ready.ready).toBe(true);
      expect(micros(ready.payerTotal)).toBe(micros(amount));
    }
    stage = 'invoice';
    await receipt();

    const invoiceNumber = `ACCEPT-HEALTH-${claimId}`;
    let invoiceId = ids['invoiceId'];
    if (!invoiceId) {
      const existing = (
        await billing.call<S<'InvoicePage'>>(
          'GET',
          `/api/v1/invoices?providerOrganizationId=${claim.providerOrganizationId}&limit=100`,
        )
      ).data;
      expect(existing.items.some((row) => row.invoiceNumber === invoiceNumber)).toBe(false);
      await billingPage.goto(
        `${origin}/portal/billing/invoices/new?claims=${claimId}&currency=TRY`,
      );
      const form = billingPage.getByTestId('invoice-header');
      await form.locator('[name="domainCode"]').selectOption('HEALTH');
      const payerSelect = form.locator('[name="payerChoice"]');
      await expect(payerSelect.locator(`option[value="${payerOrganizationId}"]`)).toBeAttached();
      ids['payerChoice'] = payerOrganizationId;
      await payerSelect.selectOption(ids['payerChoice']);
      await form.locator('[name="invoiceNumber"]').fill(invoiceNumber);
      await form.locator('[name="lineExtensionAmount"]').fill('333.33');
      await form.locator('[name="taxAmount"]').fill('66.67');
      await form.locator('[name="payableAmount"]').fill(amount);
      await form.locator('[name="vatRate"]').fill('20');
      const invalidFields = await form
        .locator(':invalid')
        .evaluateAll((nodes) => nodes.map((node) => (node as HTMLInputElement).name));
      expect(invalidFields, 'invoice form invalid fields before save').toEqual([]);
      let response;
      try {
        [response] = await Promise.all([
          billingPage.waitForResponse(
            (r) =>
              new URL(r.url()).pathname === '/api/v1/invoices' && r.request().method() === 'POST',
            { timeout: 10_000 },
          ),
          billingPage.getByRole('button', { name: 'Kaydet', exact: true }).click(),
        ]);
      } catch (error) {
        recordEvidence('hosted-health-billing-diagnostic', {
          stage: 'invoice create did not emit POST',
          pagePath: new URL(billingPage.url()).pathname,
          alerts: await billingPage.getByRole('alert').allTextContents(),
          statuses: await billingPage.getByRole('status').allTextContents(),
        });
        throw error;
      }
      expect(response.status()).toBe(201);
      invoiceId = ((await response.json()) as S<'Invoice'>).id;
      ids['invoiceId'] = invoiceId;
      await receipt();
    }
    const invoicePath = `/api/v1/invoices/${invoiceId}`;
    let invoice = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
    ids['payerChoice'] = invoice.payerOrganizationId ?? '__tenant__';
    expect(invoice.providerOrganizationId).toBe(claim.providerOrganizationId);
    expect(invoice.domainCode).toBe('HEALTH');
    expect(micros(invoice.payableAmount)).toBe(micros(amount));
    if (invoice.status === 'DRAFT') {
      await billingPage.goto(`${origin}/portal/billing/invoices/${invoiceId}?claims=${claimId}`);
      if (!invoice.allocations.length) {
        const allocation = billingPage
          .getByTestId('allocation-row')
          .filter({ hasText: claim.reference });
        await allocation.getByRole('textbox').fill(amount);
        const saved = billingPage.waitForResponse(
          (r) => new URL(r.url()).pathname === invoicePath + '/allocations',
        );
        await billingPage.getByRole('button', { name: 'Dağıtımı kaydet', exact: true }).click();
        expect((await saved).status()).toBe(200);
      }
      invoice = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
      expect(invoice.allocations.map((row) => row.claimId)).toEqual([claimId]);
      if (!invoice.documentId) {
        if (!ids['invoiceDocumentId']) {
          const upload = billingPage.getByTestId('document-upload-form');
          await upload.getByLabel(/Dosya seç/).setInputFiles({
            name: `accept-invoice-${invoiceId.slice(0, 8)}.pdf`,
            mimeType: 'application/pdf',
            buffer: syntheticPDF(),
          });
          await upload.getByLabel(/Belge türü/).selectOption('INVOICE');
          const reserved = billingPage.waitForResponse(
            (r) =>
              new URL(r.url()).pathname === '/api/v1/documents' && r.request().method() === 'POST',
          );
          await upload.getByRole('button', { name: 'Belge yükle', exact: true }).click();
          const response = await reserved;
          expect(response.status()).toBe(201);
          ids['invoiceDocumentId'] = (
            (await response.json()) as { document: S<'Document'> }
          ).document.id;
          await receipt();
        }
        await expect
          .poll(
            async () =>
              (
                await billing.call<S<'Document'>>(
                  'GET',
                  `/api/v1/documents/${ids['invoiceDocumentId']}`,
                )
              ).data.scanStatus,
            { timeout: 60_000 },
          )
          .toBe('CLEAN');
        await billingPage.reload();
        const attached = billingPage.waitForResponse(
          (r) => new URL(r.url()).pathname === invoicePath && r.request().method() === 'PATCH',
        );
        await billingPage.getByRole('button', { name: 'Kaydet', exact: true }).click();
        expect((await attached).status()).toBe(200);
      }
      invoice = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
      expect(invoice.documentId).toBe(ids['invoiceDocumentId']);
      await billingPage.reload();
      const submitted = billingPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === invoicePath + '/submit' && r.request().method() === 'POST',
      );
      await billingPage.getByTestId('invoice-submit').click();
      expect((await submitted).status()).toBe(200);
    }
    invoice = (await billing.call<S<'Invoice'>>('GET', invoicePath)).data;
    expect(['SUBMITTED', 'IN_BATCH', 'APPROVED', 'SETTLED']).toContain(invoice.status);
    stage = 'batch';
    await receipt();

    let batchId = ids['batchId'] || invoice.batchId || '';
    if (!batchId) {
      await billingPage.goto(`${origin}/portal/billing/batches/new`);
      const form = billingPage.getByTestId('batch-form');
      await form.locator('[name="domainCode"]').selectOption('HEALTH');
      await form.locator('[name="currencyCode"]').fill('TRY');
      await form.locator('[name="payerChoice"]').selectOption(ids['payerChoice']);
      await form.locator('[name="periodFrom"]').fill(invoice.invoiceDate);
      await form.locator('[name="periodTo"]').fill(invoice.invoiceDate);
      const created = billingPage.waitForResponse(
        (r) => new URL(r.url()).pathname === '/api/v1/batches' && r.request().method() === 'POST',
      );
      await form.getByRole('button', { name: 'Kaydet', exact: true }).click();
      const response = await created;
      expect(response.status()).toBe(201);
      batchId = ((await response.json()) as S<'Batch'>).id;
      ids['batchId'] = batchId;
      await receipt();
    }
    const batchPath = `/api/v1/batches/${batchId}`;
    let batch = (await billing.call<S<'Batch'>>('GET', batchPath)).data;
    expect(batch.providerOrganizationId).toBe(claim.providerOrganizationId);
    expect(batch.domainCode).toBe('HEALTH');
    if (batch.status === 'DRAFT') {
      await billingPage.goto(`${origin}/portal/billing/batches/${batchId}`);
      if (!batch.invoices.length) {
        await billingPage.locator(`#inv-${invoiceId}`).check();
        const saved = billingPage.waitForResponse(
          (r) =>
            new URL(r.url()).pathname === batchPath + '/invoices' && r.request().method() === 'PUT',
        );
        await billingPage.getByRole('button', { name: 'Faturaları kaydet', exact: true }).click();
        expect((await saved).status()).toBe(200);
      }
      const submitted = billingPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === batchPath + '/submit' && r.request().method() === 'POST',
      );
      await billingPage.getByTestId('batch-submit').click();
      await stepUpIfAsked(billingPage);
      expect((await submitted).status()).toBe(200);
    }
    batch = (await reviewer.call<S<'Batch'>>('GET', batchPath)).data;
    expect(batch.invoices.map((row) => row.invoiceId)).toEqual([invoiceId]);
    expect(micros(batch.submittedTotal)).toBe(micros(amount));
    stage = 'review';
    await receipt();

    if (['SUBMITTED', 'UNDER_REVIEW'].includes(batch.status)) {
      await reviewerPage.goto(`${origin}/billing/batches/${batchId}`);
      if (!batch.invoices[0]!.decision) {
        await reviewerPage
          .getByTestId('review-row')
          .filter({ hasText: invoiceNumber })
          .getByRole('button', { name: 'Fatura kararı', exact: true })
          .click();
        const decision = reviewerPage.getByTestId('decision-form');
        await decision.locator('[name="decision"]').selectOption('APPROVE');
        const saved = reviewerPage.waitForResponse(
          (r) => new URL(r.url()).pathname.endsWith('/review') && r.request().method() === 'POST',
        );
        await decision.getByTestId('save-decision').click();
        expect((await saved).status()).toBe(200);
      }
      const decided = reviewerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === batchPath + '/decide' && r.request().method() === 'POST',
      );
      await reviewerPage.getByTestId('decide-batch').click();
      expect((await decided).status()).toBe(200);
    }
    batch = (await reviewer.call<S<'Batch'>>('GET', batchPath)).data;
    expect(['DECIDED', 'SETTLING', 'CLOSED']).toContain(batch.status);
    expect(batch.invoices[0]!.decision).toBe('APPROVE');
    expect(micros(batch.approvedTotal)).toBe(micros(amount));
    stage = 'settlement';
    await receipt();

    let settlementId = ids['settlementId'] || '';
    await expect
      .poll(
        async () => {
          const rows = (
            await approver.call<S<'SettlementPage'>>(
              'GET',
              `/api/v1/settlements?batchId=${batchId}`,
            )
          ).data.items;
          expect(rows.length).toBeLessThanOrEqual(1);
          settlementId = rows[0]?.id || settlementId;
          return rows.length;
        },
        { timeout: 60_000 },
      )
      .toBe(1);
    ids['settlementId'] = settlementId;
    await receipt();
    const settlementPath = `/api/v1/settlements/${settlementId}`;
    let settlement = (await approver.call<S<'Settlement'>>('GET', settlementPath)).data;
    expect(settlement.batchId).toBe(batchId);
    expect(micros(settlement.payableAmount)).toBe(micros(amount));
    if (settlement.status === 'PENDING_APPROVAL') {
      await approverPage.goto(`${origin}/billing/settlements/${settlementId}`);
      const approved = approverPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === settlementPath + '/approve' &&
          r.request().method() === 'POST',
      );
      await approverPage.getByTestId('approve-settlement').click();
      await stepUpIfAsked(approverPage);
      expect((await approved).status()).toBe(200);
    }
    settlement = (await approver.call<S<'Settlement'>>('GET', settlementPath)).data;
    expect(['APPROVED', 'PARTIALLY_PAID', 'PAID']).toContain(settlement.status);
    expect(settlement.approvedBy).toBeTruthy();
    expect(settlement.approvedBy).not.toBe(batch.submittedBy);
    expect(settlement.approvedBy).not.toBe(batch.invoices[0]!.decidedBy);
    stage = 'internal synthetic payment records';
    await receipt();

    await approverPage.goto(`${origin}/billing/settlements/${settlementId}`);
    const paymentPath = settlementPath + '/payment-records';
    if (settlement.status === 'APPROVED') {
      const form = approverPage.getByTestId('payment-form');
      await form.locator('[name="externalReference"]').fill(`ACCEPT-HEALTH-PART-${invoiceId}`);
      await form.locator('[name="amount"]').fill('150');
      await form.locator('[name="paidAt"]').fill(cohort.today);
      const recorded = approverPage.waitForResponse(
        (r) => new URL(r.url()).pathname === paymentPath && r.request().method() === 'POST',
      );
      await form.getByTestId('record-payment').click();
      expect((await recorded).status()).toBe(201);
      settlement = (await approver.call<S<'Settlement'>>('GET', settlementPath)).data;
      expect(settlement.status).toBe('PARTIALLY_PAID');
      await receipt();
    }
    if (settlement.status === 'PARTIALLY_PAID') {
      const over = await approver.call<{ code: string }>(
        'POST',
        paymentPath,
        {
          externalReference: `ACCEPT-HEALTH-OVER-${invoiceId}`,
          amount: '251',
          paidAt: new Date().toISOString(),
        },
        { expected: 409 },
      );
      expect(over.data.code).toBe('PAYMENT_EXCEEDS_SETTLEMENT');
      const form = approverPage.getByTestId('payment-form');
      await form.locator('[name="externalReference"]').fill(`ACCEPT-HEALTH-FINAL-${invoiceId}`);
      await form.locator('[name="amount"]').fill('250');
      await form.locator('[name="paidAt"]').fill(cohort.today);
      const recorded = approverPage.waitForResponse(
        (r) => new URL(r.url()).pathname === paymentPath && r.request().method() === 'POST',
      );
      await form.getByTestId('record-payment').click();
      expect((await recorded).status()).toBe(201);
    }
    settlement = (await approver.call<S<'Settlement'>>('GET', settlementPath)).data;
    expect(settlement.status).toBe('PAID');
    expect(micros(settlement.paidAmount)).toBe(micros(amount));
    expect(settlement.payments).toHaveLength(2);
    expect(settlement.payments.map((row) => micros(row.amount)).sort()).toEqual([
      micros('150'),
      micros('250'),
    ]);
    const payments = (await approver.call<S<'PaymentRecordList'>>('GET', paymentPath)).data.items;
    expect(payments).toHaveLength(2);
    stage = 'paid internal settlement verified';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([
      billing.close(),
      reviewer.close(),
      approver.close(),
      billingPage.close(),
      reviewerPage.close(),
      approverPage.close(),
    ]);
  }
});
