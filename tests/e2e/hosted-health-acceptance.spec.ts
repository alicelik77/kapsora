import { createHash, randomUUID } from 'node:crypto';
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

test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'] ||
    !process.env['KAPSORA_HOSTED_COHORT'],
  'requires explicit hosted synthetic-write opt-in, runtime demo password and new cohort',
);

const today = () =>
  new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(new Date());

test('hosted synthetic health request, clinical report, scanned evidence and claim', async ({
  browser,
}) => {
  test.setTimeout(300_000);
  const cohort = readCohort();
  const fixture = cohort.health;
  expect(cohort.today).toBe(today());
  const providerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const doctorPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const billingPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const financePage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  for (const page of [providerPage, doctorPage, billingPage, financePage])
    page.setDefaultTimeout(15_000);
  const admin = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const provider = new HostedActor(await apiRequest.newContext(), 'provider');
  const doctor = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const billing = new HostedActor(await apiRequest.newContext(), 'provider');
  const finance = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const ids: Record<string, string> = {
    runId: cohort.runId,
    personId: fixture.personId,
    enrollmentId: fixture.enrollmentId,
  };
  const priorPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-health-acceptance.json',
  );
  if (existsSync(priorPath)) {
    const prior = JSON.parse(readFileSync(priorPath, 'utf8')) as {
      ids?: Record<string, string>;
    };
    if (prior.ids?.['runId'] === cohort.runId) Object.assign(ids, prior.ids);
  }
  const states: Record<string, string> = {};
  let stage = 'fixture';
  const receipt = () => recordEvidence('hosted-health-acceptance', { ids, states, stage });
  const account = async () => {
    const rows = (
      await admin.call<{ items: S<'EntitlementAccount'>[] }>(
        'GET',
        `/api/v1/people/${fixture.personId}/entitlements?asOf=${cohort.today}`,
      )
    ).data.items;
    const found = rows.find(
      (row) =>
        row.enrollmentId === fixture.enrollmentId && row.definition.code === 'PHYSIO_SESSION',
    );
    expect(found, 'new synthetic person has a PHYSIO_SESSION account').toBeDefined();
    return found!;
  };
  try {
    await admin.login('admin.a');
    await provider.login('provider.a');
    await doctor.login('doctor.a');
    await billing.login('billing.a');
    await finance.login('financial.reviewer');
    await signIn(providerPage, 'provider.a', 'provider');
    await signIn(doctorPage, 'doctor.a', 'backoffice');
    await signIn(billingPage, 'billing.a', 'provider');
    await signIn(financePage, 'financial.reviewer', 'backoffice');
    const person = (await admin.call<S<'Person'>>('GET', `/api/v1/people/${fixture.personId}`))
      .data;
    expect(person.displayName).toContain('Deneme');
    const definitions = (
      await provider.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?active=true&limit=200',
      )
    ).data.items;
    const service = definitions.find((row) => row.code === 'PHYSIO_SESSION');
    expect(service).toBeDefined();
    await expect
      .poll(
        async () => {
          const rows = (
            await admin.call<{ items: S<'EntitlementAccount'>[] }>(
              'GET',
              `/api/v1/people/${fixture.personId}/entitlements?asOf=${cohort.today}`,
            )
          ).data.items;
          return rows.some(
            (row) =>
              row.enrollmentId === fixture.enrollmentId && row.definition.code === 'PHYSIO_SESSION',
          );
        },
        { timeout: 30_000 },
      )
      .toBe(true);
    const before = await account();
    ids['accountId'] = before.id;
    const initialAvailable = before.available + before.reserved + before.consumed;
    expect(initialAvailable).toBeGreaterThanOrEqual(1);
    expect(before.reserved).toBe(ids['authorizationId'] ? 1 : 0);
    expect(before.consumed).toBe(0);
    stage = 'provider request';
    await receipt();

    // Preserve the exact browser-created request after an interrupted hosted run.
    let request: S<'ServiceRequest'>;
    if (ids['requestId']) {
      request = (
        await provider.call<S<'ServiceRequest'>>(
          'GET',
          `/api/v1/service-requests/${ids['requestId']}`,
        )
      ).data;
    } else {
      await providerPage.goto(`${origin}/portal/`);
      await providerPage.getByLabel(/Ada göre ara/).fill(person.displayName.split(' ').at(-1)!);
      await providerPage
        .getByTestId('member-candidates')
        .getByRole('button', { name: new RegExp(person.displayName, 'i') })
        .click();
      await providerPage.getByRole('combobox', { name: /^Hizmet/ }).selectOption(service!.id);
      await expect(providerPage.getByTestId('eligibility-pane')).toContainText('Uygun');
      const submittedResponse = providerPage.waitForResponse(
        (r) =>
          /\/api\/v1\/service-requests\/[0-9a-f-]+\/submit$/.test(new URL(r.url()).pathname) &&
          r.request().method() === 'POST',
      );
      await providerPage.getByRole('button', { name: 'Gönder', exact: true }).click();
      const submitted = await submittedResponse;
      expect(submitted.status()).toBe(200);
      request = (await submitted.json()) as S<'ServiceRequest'>;
      ids['requestId'] = request.id;
      await receipt();
    }
    expect(request).toMatchObject({
      personId: fixture.personId,
      enrollmentId: fixture.enrollmentId,
      providerOrganizationId: fixture.providerOrganizationId,
    });
    states['request'] = request.status;
    const requestPath = `/api/v1/service-requests/${request.id}`;
    expect(['PENDING_REVIEW', 'APPROVED']).toContain(request.status);
    stage = 'clinical approval';
    await receipt();

    if (request.status === 'PENDING_REVIEW') {
      await doctorPage.goto(`${origin}/requests/${request.id}`);
      await expect(doctorPage.getByTestId('request-status')).toContainText('İncelemede');
      await doctorPage.getByRole('button', { name: 'Onayla', exact: true }).click();
      const approvedResponse = doctorPage.waitForResponse(
        (r) => new URL(r.url()).pathname === requestPath + '/approve',
      );
      await doctorPage
        .getByRole('dialog', { name: 'Onayla', exact: true })
        .getByRole('button', { name: 'Onayla', exact: true })
        .click();
      expect((await approvedResponse).status()).toBe(200);
    }
    expect((await doctor.call<S<'ServiceRequest'>>('GET', requestPath)).data.status).toBe(
      'APPROVED',
    );
    states['request'] = 'APPROVED';
    const hold = ids['authorizationId']
      ? await doctor.call<S<'Authorization'>>(
          'GET',
          `/api/v1/authorizations/${ids['authorizationId']}`,
        )
      : await doctor.call<S<'Authorization'>>(
          'POST',
          '/api/v1/authorizations',
          { requestId: request.id, validTo: new Date(Date.now() + 86400000).toISOString() },
          { expected: 201 },
        );
    ids['authorizationId'] = hold.data.id;
    await receipt();
    expect(hold.data.status).toBe('ACTIVE');
    const reserved = await account();
    expect([reserved.available, reserved.reserved, reserved.consumed]).toEqual([
      initialAvailable - 1,
      1,
      0,
    ]);
    stage = 'provider case and report';
    await receipt();

    let healthCase: S<'HealthCase'>;
    if (ids['caseId']) {
      healthCase = (
        await provider.call<S<'HealthCase'>>('GET', `/api/v1/health-cases/${ids['caseId']}`)
      ).data;
      await providerPage.goto(`${origin}/portal/cases/${healthCase.id}`);
    } else {
      await providerPage.goto(`${origin}/portal/requests/${request.id}`);
      await providerPage.getByRole('link', { name: /^(Vaka aç|Ayrı vaka aç)$/ }).click();
      const opened = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === '/api/v1/health-cases' && r.request().method() === 'POST',
      );
      await providerPage.getByRole('button', { name: 'Vakayı aç', exact: true }).click();
      const openedResponse = await opened;
      expect(openedResponse.status()).toBe(201);
      healthCase = (await openedResponse.json()) as S<'HealthCase'>;
    }
    ids['caseId'] = healthCase.id;
    await receipt();
    expect(healthCase).toMatchObject({
      personId: fixture.personId,
      enrollmentId: fixture.enrollmentId,
      serviceRequestId: request.id,
      providerOrganizationId: fixture.providerOrganizationId,
    });
    const marker = `Synthetic hosted clinical ${cohort.runId}`;
    let report: S<'MedicalReport'>;
    if (ids['reportId']) {
      report = (
        await provider.call<S<'MedicalReport'>>('GET', `/api/v1/medical-reports/${ids['reportId']}`)
      ).data;
      await providerPage.goto(`${origin}/portal/reports/${report.id}`);
    } else {
      await providerPage.getByRole('button', { name: 'Muayene ekle', exact: true }).click();
      const encounterForm = providerPage.getByTestId('encounter-form');
      await encounterForm
        .locator('[name="endedAt"]')
        .fill(await encounterForm.locator('[name="startedAt"]').inputValue());
      await encounterForm.locator('[name="notesClinical"]').fill(marker);
      const examined = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === `/api/v1/health-cases/${healthCase.id}/encounters` &&
          r.request().method() === 'POST',
      );
      await encounterForm.getByRole('button', { name: 'Muayeneyi kaydet', exact: true }).click();
      expect((await examined).status()).toBe(201);
      await providerPage.getByRole('button', { name: 'Tanıları düzenle', exact: true }).click();
      await providerPage.locator('[name="icd10"]').fill('J06.9');
      await providerPage
        .getByTestId('icd10-matches')
        .getByRole('button')
        .filter({ hasText: 'J06.9' })
        .click();
      const diagnosisSaved = providerPage.waitForResponse((r) =>
        /\/api\/v1\/encounters\/[0-9a-f-]+\/diagnoses$/.test(new URL(r.url()).pathname),
      );
      await providerPage.getByRole('button', { name: 'Tanıları kaydet', exact: true }).click();
      expect((await diagnosisSaved).status()).toBe(200);
      await providerPage.getByRole('button', { name: 'Rapor oluştur', exact: true }).click();
      const reportForm = providerPage.getByTestId('report-create-form');
      await reportForm.locator('[name="reportType"]').fill('FIZIK_TEDAVI');
      await reportForm.locator('[name="validFrom"]').fill(cohort.today);
      await reportForm.locator('[name="validTo"]').fill(cohort.today);
      const createdReport = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === '/api/v1/medical-reports' &&
          r.request().method() === 'POST',
      );
      await reportForm.getByRole('button', { name: 'Rapor taslağını aç', exact: true }).click();
      const createdReportResponse = await createdReport;
      expect(createdReportResponse.status()).toBe(201);
      report = (await createdReportResponse.json()) as S<'MedicalReport'>;
    }
    ids['reportId'] = report.id;
    await receipt();
    expect(report.caseId).toBe(healthCase.id);
    const reportPath = `/api/v1/medical-reports/${report.id}`;
    if (!report.clinicalSummary) {
      const header = providerPage.getByTestId('report-header-form');
      await header.locator('[name="clinicalSummary"]').fill(marker);
      const savedHeader = providerPage.waitForResponse(
        (r) => new URL(r.url()).pathname === reportPath && r.request().method() === 'PATCH',
      );
      await header.getByRole('button', { name: 'Kaydet', exact: true }).click();
      expect((await savedHeader).status()).toBe(200);
    }
    if (!report.services.length) {
      await providerPage.getByRole('button', { name: 'Hizmet ekle', exact: true }).click();
      await providerPage
        .locator('[name="services.0.serviceDefinitionId"]')
        .selectOption(service!.id);
      await providerPage.locator('[name="services.0.coveredQuantity"]').fill('1');
      const savedServices = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === reportPath + '/services' && r.request().method() === 'PUT',
      );
      await providerPage.getByRole('button', { name: 'Hizmetleri kaydet', exact: true }).click();
      expect((await savedServices).status()).toBe(200);
    }
    if (!ids['documentId']) {
      const draftReport = await provider.call<S<'MedicalReport'>>('GET', reportPath);
      const missing = await provider.call<{ code: string }>(
        'POST',
        reportPath + '/submit',
        {},
        { etag: draftReport.etag, expected: 422 },
      );
      expect(missing.data.code).toBe('MEDICAL_REPORT_DOCUMENT_REQUIRED');
    }
    stage = 'scanned report document';
    await receipt();

    let pdf: Buffer | undefined;
    let documentId = ids['documentId'];
    if (!documentId) {
      const filename = `hosted-health-${cohort.runId}-${randomUUID().slice(0, 8)}.pdf`;
      pdf = syntheticPDF();
      const upload = providerPage.getByTestId('document-upload-form');
      await upload.getByLabel(/Dosya seç/).setInputFiles({
        name: filename,
        mimeType: 'application/pdf',
        buffer: pdf,
      });
      await upload.getByLabel(/Belge türü/).selectOption('MEDICAL_REPORT');
      await expect(upload.getByLabel(/Gizlilik/)).toHaveValue('HEALTH');
      const reservedDocument = providerPage.waitForResponse(
        (r) => new URL(r.url()).pathname === '/api/v1/documents' && r.request().method() === 'POST',
      );
      await upload.getByRole('button', { name: 'Belge yükle', exact: true }).click();
      const documentResponse = await reservedDocument;
      expect(documentResponse.status()).toBe(201);
      documentId = ((await documentResponse.json()) as { document: S<'Document'> }).document.id;
    }
    ids['documentId'] = documentId;
    await receipt();
    await expect
      .poll(
        async () =>
          (await provider.call<S<'Document'>>('GET', `/api/v1/documents/${documentId}`)).data
            .scanStatus,
        { timeout: 60_000 },
      )
      .toBe('CLEAN');
    const clean = (await provider.call<S<'Document'>>('GET', `/api/v1/documents/${documentId}`))
      .data;
    expect(clean.bucket).toBe('secure');
    if (pdf) expect(clean.sha256).toBe(createHash('sha256').update(pdf).digest('hex'));
    expect(
      clean.links.some(
        (link) => link.aggregateType === 'MEDICAL_REPORT' && link.aggregateId === report.id,
      ),
    ).toBe(true);
    const download = await provider.call<S<'DocumentDownload'>>(
      'POST',
      `/api/v1/documents/${documentId}/download`,
      {},
    );
    const downloadUrl = new URL(download.data.url, origin);
    expect(downloadUrl.origin).toBe(origin);
    const file = await provider.context.get(downloadUrl.href, {
      maxRedirects: 0,
      headers: { 'X-Tenant-ID': cohort.tenantId, 'X-Kapsora-App': 'provider' },
    });
    expect(file.status()).toBe(200);
    expect(
      createHash('sha256')
        .update(await file.body())
        .digest('hex'),
    ).toBe(clean.sha256);
    const currentReport = (await provider.call<S<'MedicalReport'>>('GET', reportPath)).data;
    if (currentReport.status === 'DRAFT') {
      const sentReport = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === reportPath + '/submit' && r.request().method() === 'POST',
      );
      await providerPage.getByRole('button', { name: 'Gönder', exact: true }).click();
      expect((await sentReport).status()).toBe(200);
    } else expect(['SUBMITTED', 'APPROVED']).toContain(currentReport.status);
    states['report'] = 'SUBMITTED';
    const workItems = (
      await doctor.call<S<'WorkItemPage'>>(
        'GET',
        `/api/v1/work-items?aggregateType=MEDICAL_REPORT&aggregateId=${report.id}`,
      )
    ).data.items;
    expect(workItems).toHaveLength(1);
    const workItem = workItems[0]!;
    ids['reportWorkItemId'] = workItem.id;
    if (workItem.status === 'OPEN')
      await doctor.call(
        'POST',
        `/api/v1/work-items/${workItem.id}/claim`,
        {},
        {
          etag: `"${workItem.rowVersion}"`,
        },
      );
    if (currentReport.status !== 'APPROVED') {
      await doctorPage.goto(`${origin}/medical-reports/${report.id}`);
      await expect(doctorPage.getByTestId('report-summary')).toHaveText(marker);
      await doctorPage
        .getByTestId('report-commands')
        .getByRole('button', { name: 'Onayla', exact: true })
        .click();
      const approvedReport = doctorPage.waitForResponse(
        (r) => new URL(r.url()).pathname === reportPath + '/approve',
      );
      await doctorPage
        .getByRole('dialog')
        .getByRole('button', { name: 'Onayla', exact: true })
        .click();
      expect((await approvedReport).status()).toBe(200);
    }
    expect((await doctor.call<S<'MedicalReport'>>('GET', reportPath)).data.status).toBe('APPROVED');
    states['report'] = 'APPROVED';
    stage = 'case claim';
    await receipt();

    await billingPage.goto(`${origin}/portal/claims/new?caseId=${healthCase.id}`);
    const sourcePath = `/api/v1/claims/case-sources/${healthCase.id}`;
    const source = await billing.call<S<'ClaimCaseSourceDetail'>>('GET', sourcePath);
    expect(source.data.source.caseId).toBe(healthCase.id);
    expect(source.data.lines).toHaveLength(1);
    expect(source.data.lines[0]!.serviceDefinitionId).toBe(service!.id);
    expect(JSON.stringify(source.data)).not.toContain(marker);
    await provider.call('GET', sourcePath, undefined, { expected: 403 });
    const claimForm = billingPage.getByTestId('case-claim-form');
    await claimForm.getByLabel(/Talep edilen tutar/).fill('400');
    const createdClaim = billingPage.waitForResponse(
      (r) => new URL(r.url()).pathname === sourcePath && r.request().method() === 'POST',
    );
    await claimForm.getByRole('button', { name: 'Taslağı oluştur', exact: true }).click();
    const claimResponse = await createdClaim;
    expect(claimResponse.status()).toBe(201);
    const claim = (await claimResponse.json()) as S<'Claim'>;
    ids['claimId'] = claim.id;
    expect(claim.caseId).toBe(healthCase.id);
    const claimPath = `/api/v1/claims/${claim.id}`;
    const submittedClaim = billingPage.waitForResponse(
      (r) => new URL(r.url()).pathname === claimPath + '/submit' && r.request().method() === 'POST',
    );
    await billingPage.getByRole('button', { name: 'Gönder', exact: true }).click();
    const submittedClaimResponse = await submittedClaim;
    expect(submittedClaimResponse.status()).toBe(200);
    let decided = (await billing.call<S<'Claim'>>('GET', claimPath)).data;
    states['claim'] = decided.status;
    if (decided.status === 'PENDING_MEDICAL') {
      await doctorPage.goto(`${origin}/claims/${claim.id}`);
      await expect(doctorPage.getByTestId('claim-lines')).toHaveAttribute(
        'data-projection',
        'CLINICAL',
      );
      await doctorPage.locator('[name="decisions.1.reasonCode"]').fill('CLINICALLY_VALID');
      await doctorPage
        .locator('[name="decisions.1.reasonText"]')
        .fill(`Synthetic medical review ${cohort.runId}`);
      const medical = doctorPage.waitForResponse(
        (r) => new URL(r.url()).pathname === claimPath + '/line-decisions',
      );
      await doctorPage.getByTestId('save-decisions').click();
      expect((await medical).status()).toBe(200);
      decided = (await billing.call<S<'Claim'>>('GET', claimPath)).data;
      states['claim'] = decided.status;
    }
    if (decided.status === 'PENDING_FINANCIAL') {
      await financePage.goto(`${origin}/claims/${claim.id}`);
      await expect(financePage.getByTestId('claim-lines')).toHaveAttribute(
        'data-projection',
        'FINANCIAL',
      );
      for (const [field, value] of Object.entries({
        approvedQuantity: '1',
        approvedAmount: '400',
        payerAmount: '400',
        memberAmount: '0',
        reasonCode: 'WITHIN_TARIFF',
      }))
        await financePage.locator(`[name="decisions.1.${field}"]`).fill(value);
      const financial = financePage.waitForResponse(
        (r) => new URL(r.url()).pathname === claimPath + '/line-decisions',
      );
      await financePage.getByTestId('save-decisions').click();
      expect((await financial).status()).toBe(200);
      await financePage.getByRole('button', { name: 'Onayla', exact: true }).click();
      await financePage.getByRole('dialog').locator('[name="reasonCode"]').fill('WITHIN_TARIFF');
      const approval = financePage.waitForResponse(
        (r) => new URL(r.url()).pathname === claimPath + '/approve',
      );
      await financePage
        .getByRole('dialog')
        .getByRole('button', { name: 'Onayla', exact: true })
        .click();
      expect((await approval).status()).toBe(200);
      decided = (await billing.call<S<'Claim'>>('GET', claimPath)).data;
      states['claim'] = decided.status;
    }
    expect(decided.status).toBe('APPROVED');
    const clinical = (await doctor.call<S<'Claim'>>('GET', claimPath)).data;
    expect(clinical.projection).toBe('CLINICAL');
    expect(clinical.lines[0]!.medicalReportId).toBe(report.id);
    expect(decided.projection).toBe('FINANCIAL');
    expect(JSON.stringify(decided)).not.toContain(marker);
    const after = await account();
    expect([after.available, after.reserved, after.consumed]).toEqual([initialAvailable - 1, 0, 1]);
    const ledger = (
      await admin.call<S<'LedgerPage'>>(
        'GET',
        `/api/v1/entitlement-accounts/${after.id}/ledger?limit=100`,
      )
    ).data.items;
    expect(ledger.filter((row) => row.movementType === 'CONSUME')).toHaveLength(1);
    const readiness = (
      await billing.call<S<'ClaimInvoiceReadiness'>>('GET', claimPath + '/invoice-readiness')
    ).data;
    expect(readiness.ready).toBe(true);
    stage = 'clinical rejection on second synthetic request';
    await receipt();
    const secondDraft = await provider.call<S<'ServiceRequest'>>(
      'POST',
      '/api/v1/service-requests',
      {
        personId: fixture.personId,
        enrollmentId: fixture.enrollmentId,
        providerOrganizationId: fixture.providerOrganizationId,
        requestType: 'PREAUTHORIZATION',
        channel: 'PROVIDER_PORTAL',
        serviceDate: cohort.today,
        items: [{ serviceDefinitionId: service!.id, requestedQuantity: '1', unitType: 'SESSION' }],
      } satisfies S<'CreateServiceRequest'>,
      { expected: 201 },
    );
    ids['rejectedRequestId'] = secondDraft.data.id;
    const secondPath = `/api/v1/service-requests/${secondDraft.data.id}`;
    const secondPending = await provider.call<S<'ServiceRequest'>>(
      'POST',
      secondPath + '/submit',
      {},
      { etag: secondDraft.etag },
    );
    expect(secondPending.data.status).toBe('PENDING_REVIEW');
    await provider.call(
      'POST',
      secondPath + '/reject',
      { reasonCode: 'ACCEPTANCE_DENIED' },
      {
        etag: secondPending.etag,
        expected: 403,
      },
    );
    await doctorPage.goto(`${origin}/requests/${secondDraft.data.id}`);
    await doctorPage.getByRole('button', { name: 'Reddet', exact: true }).click();
    const dialog = doctorPage.getByRole('dialog');
    await dialog.locator('[name="reasonCode"]').fill('ACCEPTANCE_CLINICAL_REJECTION');
    await dialog.locator('[name="reasonText"]').fill('Synthetic hosted clinical rejection.');
    const rejection = doctorPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === secondPath + '/reject' && r.request().method() === 'POST',
    );
    await dialog.getByRole('button', { name: 'Reddet', exact: true }).click();
    expect((await rejection).status()).toBe(200);
    const rejected = (await doctor.call<S<'ServiceRequest'>>('GET', secondPath)).data;
    expect(rejected.status).toBe('REJECTED');
    expect(rejected.rejectReasonCode).toBe('ACCEPTANCE_CLINICAL_REJECTION');
    const afterReject = await account();
    expect([afterReject.available, afterReject.reserved, afterReject.consumed]).toEqual([
      after.available,
      after.reserved,
      after.consumed,
    ]);
    states['rejectedRequest'] = 'REJECTED';
    stage = 'approved claim and rejected request verified';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([
      admin.close(),
      provider.close(),
      doctor.close(),
      billing.close(),
      finance.close(),
      providerPage.close(),
      doctorPage.close(),
      billingPage.close(),
      financePage.close(),
    ]);
  }
});
