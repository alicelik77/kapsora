import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, request as apiRequest, test } from '@playwright/test';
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
type ReimbursementPerson = {
  personId: string;
  enrollmentId: string;
  providerOrganizationId: string;
  memberUsername?: string;
};

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'] ||
    !process.env['KAPSORA_HOSTED_COHORT'],
  'requires explicit hosted synthetic-write opt-in and a new cohort',
);

function micros(value: string | number) {
  const [whole, fraction = ''] = String(value).split('.');
  return BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
}

// The value is synthetic and stays inside the request body. Only its last four digits are asserted.
function syntheticIBAN() {
  const bban = Array.from(randomBytes(22), (byte) => String(byte % 10)).join('');
  let remainder = 0;
  for (const digit of `${bban}292700`) remainder = (remainder * 10 + Number(digit)) % 97;
  return `TR${String(98 - remainder).padStart(2, '0')}${bban}`;
}

test('hosted new member submits scanned receipt and receives reviewed reimbursement', async ({
  browser,
}) => {
  test.setTimeout(240_000);
  const cohort = readCohort();
  const fixture = cohort['reimbursement'] as ReimbursementPerson | undefined;
  test.skip(!fixture?.memberUsername, 'new cohort member principal must be bound to its person');
  const memberPage = await browser.newPage({
    locale: 'tr-TR',
    timezoneId: 'Europe/Istanbul',
    viewport: { width: 390, height: 844 },
  });
  const reviewerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const member = new HostedActor(await apiRequest.newContext(), 'member');
  const reviewer = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const admin = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const ids: Record<string, string> = {
    runId: cohort.runId,
    personId: fixture!.personId,
    enrollmentId: fixture!.enrollmentId,
  };
  const priorPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-reimbursement-acceptance.json',
  );
  if (existsSync(priorPath)) {
    const prior = JSON.parse(readFileSync(priorPath, 'utf8')) as { ids: Record<string, string> };
    if (prior.ids['runId'] === cohort.runId && prior.ids['personId'] === fixture!.personId)
      Object.assign(ids, prior.ids);
  }
  const states: Record<string, string> = {};
  let stage = 'fixture';
  const receipt = () => recordEvidence('hosted-reimbursement-acceptance', { ids, states, stage });
  const amount = '125.50';
  const account = async () => {
    const rows = (
      await admin.call<{ items: S<'EntitlementAccount'>[] }>(
        'GET',
        `/api/v1/people/${fixture!.personId}/entitlements?asOf=${cohort.today}`,
      )
    ).data.items;
    const found = rows.find(
      (row) => row.enrollmentId === fixture!.enrollmentId && row.definition.code === 'HEALTH_MONEY',
    );
    expect(found, 'new reimbursement person has HEALTH_MONEY entitlement').toBeDefined();
    return found!;
  };
  const finish = async (reimbursementId: string, requestId: string) => {
    const reimbursementPath = `/api/v1/reimbursements/${reimbursementId}`;
    let current = (await reviewer.call<S<'Reimbursement'>>('GET', reimbursementPath)).data;
    expect(current.personId).toBe(fixture!.personId);
    expect(current.serviceRequestId).toBe(requestId);
    expect(current.receiptDocumentId).toBe(ids['documentId']);
    if (['SUBMITTED', 'UNDER_REVIEW'].includes(current.status)) {
      stage = 'financial reimbursement review';
      await receipt();
      await reviewerPage.goto(`${origin}/billing/reimbursements/${reimbursementId}`);
      const decision = reviewerPage.getByTestId('reimbursement-decision');
      await decision.locator('[name="choice"]').selectOption('APPROVE');
      const decidedResponse = reviewerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === reimbursementPath + '/decide' &&
          r.request().method() === 'POST',
      );
      await decision.getByTestId('decide-reimbursement').click();
      expect((await decidedResponse).status()).toBe(200);
      current = (await reviewer.call<S<'Reimbursement'>>('GET', reimbursementPath)).data;
    }
    expect(['APPROVED', 'PAYMENT_ORDERED', 'PAID']).toContain(current.status);
    expect(current.claimId).toBeTruthy();
    expect(micros(current.approvedAmount!)).toBe(micros(amount));
    ids['claimId'] = current.claimId!;
    states['reimbursement'] = current.status;
    await receipt();
    if (current.status !== 'PAID') {
      stage = 'internal synthetic reimbursement payment record';
      await receipt();
      await reviewerPage.goto(`${origin}/billing/reimbursements/${reimbursementId}`);
      const paymentReference = `ACCEPT-REIMB-${reimbursementId}`;
      await reviewerPage
        .getByTestId('reimbursement-payment')
        .locator('[name="paymentReference"]')
        .fill(paymentReference);
      const paid = reviewerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === reimbursementPath + '/payment' &&
          r.request().method() === 'POST',
      );
      await reviewerPage.getByTestId('pay-reimbursement').click();
      expect((await paid).status()).toBe(200);
      current = (await member.call<S<'Reimbursement'>>('GET', reimbursementPath)).data;
    }
    expect(current.status).toBe('PAID');
    expect(current.paymentReference).toBe(`ACCEPT-REIMB-${reimbursementId}`);
    expect(current.paidAt).toBeTruthy();
    states['reimbursement'] = current.status;
    const after = await account();
    states['walletAvailable'] = after.available;
    states['walletConsumed'] = after.consumed;
    states['walletReserved'] = after.reserved;
    const ledger = (
      await admin.call<S<'LedgerPage'>>(
        'GET',
        `/api/v1/entitlement-accounts/${after.id}/ledger?limit=100`,
      )
    ).data.items;
    const consumption = ledger.filter(
      (row) => row.referenceId === requestId && row.movementType === 'CONSUME',
    );
    expect(consumption).toHaveLength(1);
    expect(micros(consumption[0]!.deltaConsumed)).toBe(micros(amount));
    await memberPage.goto(`${origin}/uye/reimbursements/${reimbursementId}`);
    await expect(memberPage.getByTestId('reimbursement-status')).toHaveText('Ödendi');
    await expect(memberPage.getByTestId('reimbursement-sequence')).toContainText(
      current.paymentReference!,
    );
    stage = 'paid and wallet verified';
    await receipt();
  };
  try {
    await member.login(fixture!.memberUsername!);
    await reviewer.login('financial.reviewer');
    await admin.login('admin.a');
    await signIn(memberPage, fixture!.memberUsername!, 'member');
    await signIn(reviewerPage, 'financial.reviewer', 'backoffice');
    const me = (await member.call<S<'MyPerson'>>('GET', '/api/v1/me/person')).data;
    expect(me.person.id).toBe(fixture!.personId);
    expect(me.enrollments.some((row) => row.id === fixture!.enrollmentId)).toBe(true);
    const before = await account();
    ids['accountId'] = before.id;
    if (ids['reimbursementId']) {
      await finish(ids['reimbursementId'], ids['requestId']!);
      return;
    }
    expect(micros(before.available)).toBeGreaterThan(micros(amount));
    const definitions = (
      await member.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?active=true&limit=200',
      )
    ).data.items;
    const service = definitions.find((row) => row.code === 'GP_VISIT');
    expect(service).toBeDefined();
    stage = 'member request and receipt';
    await receipt();

    await memberPage.goto(`${origin}/uye/reimbursements/new`);
    const requestForm = memberPage.getByTestId('request-form');
    await requestForm.locator('[name="serviceDefinitionId"]').selectOption(service!.id);
    await requestForm.locator('[name="serviceDate"]').fill(cohort.today);
    await requestForm
      .locator('[name="providerOrganizationId"]')
      .selectOption(fixture!.providerOrganizationId);
    await requestForm.locator('[name="amount"]').fill(amount);
    const createdRequest = memberPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === '/api/v1/service-requests' && r.request().method() === 'POST',
    );
    await memberPage.getByTestId('create-request').click();
    const requestResponse = await createdRequest;
    expect(requestResponse.status()).toBe(201);
    const request = (await requestResponse.json()) as S<'ServiceRequest'>;
    ids['requestId'] = request.id;
    expect(request).toMatchObject({
      personId: fixture!.personId,
      enrollmentId: fixture!.enrollmentId,
      providerOrganizationId: fixture!.providerOrganizationId,
      requestType: 'REIMBURSEMENT',
    });
    const pdf = syntheticPDF();
    const reservedDocument = memberPage.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/documents' && r.request().method() === 'POST',
    );
    await memberPage.getByTestId('receipt-file').setInputFiles({
      name: `hosted-receipt-${cohort.runId}-${randomUUID().slice(0, 8)}.pdf`,
      mimeType: 'application/pdf',
      buffer: pdf,
    });
    const documentResponse = await reservedDocument;
    expect(documentResponse.status()).toBe(201);
    const documentId = ((await documentResponse.json()) as { document: S<'Document'> }).document.id;
    ids['documentId'] = documentId;
    const documentPath = `/api/v1/documents/${documentId}`;
    await expect
      .poll(async () => (await member.call<S<'Document'>>('GET', documentPath)).data.scanStatus, {
        timeout: 60_000,
      })
      .toBe('CLEAN');
    const clean = (await member.call<S<'Document'>>('GET', documentPath)).data;
    expect(clean.sha256).toBe(createHash('sha256').update(pdf).digest('hex'));
    expect(clean.bucket).toBe('secure');
    expect(
      clean.links.some(
        (link) =>
          link.aggregateType === 'SERVICE_REQUEST' &&
          link.aggregateId === request.id &&
          link.documentTypeCode === 'RECEIPT',
      ),
    ).toBe(true);
    const requestPath = `/api/v1/service-requests/${request.id}`;
    const submittedRequest = memberPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === requestPath + '/submit' && r.request().method() === 'POST',
    );
    await memberPage.getByTestId('submit-request').click();
    expect((await submittedRequest).status()).toBe(200);
    const gated = (await member.call<S<'ServiceRequest'>>('GET', requestPath)).data;
    expect(['PENDING_REVIEW', 'APPROVED', 'PARTIALLY_APPROVED']).toContain(gated.status);
    states['request'] = gated.status;
    stage = 'member reimbursement';
    await receipt();

    const iban = syntheticIBAN();
    const createdReimbursement = memberPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === '/api/v1/reimbursements' && r.request().method() === 'POST',
    );
    await memberPage.getByTestId('account-form').locator('[name="bankAccount"]').fill(iban);
    await memberPage.getByTestId('create-reimbursement').click();
    const reimbursementResponse = await createdReimbursement;
    expect(reimbursementResponse.status()).toBe(201);
    const reimbursement = (await reimbursementResponse.json()) as S<'Reimbursement'>;
    ids['reimbursementId'] = reimbursement.id;
    expect(reimbursement).toMatchObject({
      personId: fixture!.personId,
      serviceRequestId: request.id,
      receiptDocumentId: documentId,
      status: 'DRAFT',
    });
    expect(reimbursement.bankAccountMasked).toHaveLength(4);
    expect(micros(reimbursement.requestedAmount)).toBe(micros(amount));
    const reimbursementPath = `/api/v1/reimbursements/${reimbursement.id}`;
    await memberPage.goto(`${origin}/uye/reimbursements/${reimbursement.id}`);
    const submittedReimbursement = memberPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === reimbursementPath + '/submit' &&
        r.request().method() === 'POST',
    );
    await memberPage.getByTestId('submit-reimbursement').click();
    expect((await submittedReimbursement).status()).toBe(200);
    const pending = (await member.call<S<'Reimbursement'>>('GET', reimbursementPath)).data;
    expect(['SUBMITTED', 'UNDER_REVIEW']).toContain(pending.status);
    states['reimbursement'] = pending.status;
    const unchanged = await account();
    expect(micros(unchanged.consumed)).toBe(micros(before.consumed));
    await finish(reimbursement.id, request.id);
    const after = await account();
    expect(micros(after.available)).toBe(micros(before.available) - micros(amount));
    expect(micros(after.consumed)).toBe(micros(before.consumed) + micros(amount));
    expect(micros(after.reserved)).toBe(micros(before.reserved));
  } finally {
    await receipt();
    await Promise.allSettled([
      member.close(),
      reviewer.close(),
      admin.close(),
      memberPage.close(),
      reviewerPage.close(),
    ]);
  }
});
