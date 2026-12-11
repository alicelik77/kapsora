import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
test.skip(
  process.env['E2E_HOSTED_OWNED_INPATIENT'] !== '1' ||
    origin !== 'https://bioindex.net' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
const day = (offset: number) => {
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
    new Date(),
  );
  return new Date(Date.parse(`${today}T12:00:00Z`) + offset * 86_400_000)
    .toISOString()
    .slice(0, 10);
};
const save = (receipt: Record<string, unknown>) => {
  mkdirSync('tmp/hosted-owned-inpatient', { recursive: true });
  writeFileSync('tmp/hosted-owned-inpatient/receipt.json', JSON.stringify(receipt, null, 2));
};

test('owned exact-service tariff and program selector admit an inpatient', async ({ browser }) => {
  test.setTimeout(300_000);
  const manifest = JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as {
    runId: string;
    providerOrganizationId: string;
    actors: { roleCode: string; username: string; actorId: string }[];
  };
  const plan = JSON.parse(
    readFileSync('tmp/hosted-clinical-plan-supplement/plan-maker-checker-receipt.json', 'utf8'),
  ) as { programId: string; phase: string };
  const readiness = JSON.parse(
    readFileSync('tmp/hosted-inpatient-tariff-readiness/receipt.json', 'utf8'),
  ) as { providerProfileId: string };
  expect(plan.phase).toBe('ENROLLED');
  const role = (code: string) => manifest.actors.find((a) => a.roleCode === code)!.username;
  const maker = new Actor(await request.newContext(), 'backoffice', true);
  const publisher = new Actor(await request.newContext(), 'backoffice', true);
  const manager = new Actor(await request.newContext(), 'backoffice', true);
  const planPublisher = new Actor(await request.newContext(), 'backoffice', true);
  const adminPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  adminPage.setDefaultTimeout(30_000);
  const admin = new Actor(adminPage.request, 'backoffice', true);
  const provider = new Actor(await request.newContext(), 'provider', true);
  const reviewer = new Actor(await request.newContext(), 'backoffice', true);
  const billing = new Actor(await request.newContext(), 'provider', true);
  const resume =
    process.env['E2E_HOSTED_OWNED_INPATIENT_RESUME'] === '1'
      ? (JSON.parse(readFileSync('tmp/hosted-owned-inpatient/receipt.json', 'utf8')) as Record<
          string,
          string
        >)
      : null;
  const suffix = resume
    ? resume.serviceCode!.replace('ACCEPT_INPATIENT_', '')
    : randomUUID().replaceAll('-', '').slice(0, 12).toUpperCase();
  const serviceCode = `ACCEPT_INPATIENT_${suffix}`;
  const entitlementCode = `ACCEPT_NIGHT_${suffix}`;
  const start = day(-10),
    end = day(30),
    today = day(0);
  const receipt: Record<string, unknown> = resume
    ? { ...resume, phase: 'RESUMING', priorFailure: resume.failure }
    : {
        runId: manifest.runId,
        phase: 'START',
        serviceCode,
        entitlementCode,
        sourceProgramId: plan.programId,
      };
  try {
    await Promise.all([
      maker.login(role('CONTRACT_MANAGER')),
      publisher.login(role('CONTRACT_PUBLISHER')),
      manager.login(role('PROGRAM_MANAGER')),
      planPublisher.login(role('PLAN_PUBLISHER')),
      admin.login('admin.a'),
      provider.login(role('PROVIDER_STAFF')),
      reviewer.login(role('MEDICAL_REVIEWER')),
      billing.login(role('PROVIDER_BILLING')),
    ]);
    let program: S<'Program'>;
    let service: S<'ServiceDefinition'>;
    let createdPlan: S<'Plan'>;
    let contractVersion: S<'ContractVersion'>;
    if (resume) {
      program = (await manager.call<S<'Program'>>('GET', `/api/v1/programs/${resume.programId}`))
        .data;
      service = (
        await admin.call<S<'ServiceDefinition'>>(
          'GET',
          `/api/v1/service-definitions/${resume.serviceDefinitionId}`,
        )
      ).data;
      createdPlan = (await manager.call<S<'Plan'>>('GET', `/api/v1/plans/${resume.planId}`)).data;
      contractVersion = (
        await maker.call<S<'ContractVersion'>>(
          'GET',
          `/api/v1/contract-versions/${resume.contractVersionId}`,
        )
      ).data;
      expect(['UNDER_REVIEW', 'PUBLISHED']).toContain(contractVersion.status);
    } else {
      const baseline = (
        await manager.call<S<'Program'>>('GET', `/api/v1/programs/${plan.programId}`)
      ).data;
      program = (
        await manager.call<S<'Program'>>(
          'POST',
          '/api/v1/programs',
          {
            code: `ACCEPT_INPATIENT_PROGRAM_${suffix}`,
            name: `Acceptance inpatient program ${suffix}`,
            programType: baseline.programType,
            sponsorOrganizationId: baseline.sponsorOrganizationId,
            payerOrganizationId: baseline.payerOrganizationId,
            validFrom: start,
            validTo: end,
          } satisfies S<'CreateProgramRequest'>,
          { expected: 201 },
        )
      ).data;
      receipt.programId = program.id;
      receipt.phase = 'PROGRAM_CREATED';
      save(receipt);
      await manager.call(
        'PATCH',
        `/api/v1/programs/${program.id}`,
        { status: 'ACTIVE' },
        { etag: (await manager.call('GET', `/api/v1/programs/${program.id}`)).etag },
      );
      const categories = (
        await admin.call<S<'ServiceCategoryPage'>>(
          'GET',
          '/api/v1/service-categories?domain=HEALTH&limit=200',
        )
      ).data.items;
      const category = categories.find((c) => c.active && c.domain === 'HEALTH');
      expect(category).toBeTruthy();
      service = (
        await admin.call<S<'ServiceDefinition'>>(
          'POST',
          '/api/v1/service-definitions',
          {
            categoryId: category!.id,
            code: serviceCode,
            name: `Acceptance inpatient night ${suffix}`,
            fulfillmentMode: 'DIRECT',
            defaultUnitType: 'NIGHT',
            requiresProvider: true,
          } satisfies S<'CreateServiceDefinitionRequest'>,
          { expected: 201 },
        )
      ).data;
      receipt.serviceDefinitionId = service.id;
      receipt.phase = 'SERVICE_CREATED';
      save(receipt);
      createdPlan = (
        await manager.call<S<'Plan'>>(
          'POST',
          `/api/v1/programs/${program.id}/plans`,
          {
            code: `ACCEPT_PLAN_${suffix}`,
            name: `Acceptance inpatient benefit ${suffix}`,
          } satisfies S<'CreatePlanRequest'>,
          { expected: 201 },
        )
      ).data;
      receipt.planId = createdPlan.id;
      await manager.call(
        'PATCH',
        `/api/v1/plans/${createdPlan.id}`,
        { status: 'ACTIVE' },
        { etag: (await manager.call('GET', `/api/v1/plans/${createdPlan.id}`)).etag },
      );
      const version = (
        await manager.call<S<'PlanVersion'>>(
          'POST',
          `/api/v1/plans/${createdPlan.id}/versions`,
          { validFrom: start, validTo: end },
          { expected: 201 },
        )
      ).data;
      receipt.planVersionId = version.id;
      let versionETag = (await manager.call('GET', `/api/v1/plan-versions/${version.id}`)).etag;
      await manager.call(
        'PUT',
        `/api/v1/plan-versions/${version.id}/entitlement-definitions`,
        {
          items: [
            {
              code: entitlementCode,
              name: `Acceptance inpatient nights ${suffix}`,
              unitType: 'NIGHT',
              periodType: 'CALENDAR_YEAR',
              initialQuantity: 20,
            } satisfies S<'EntitlementDefinitionInput'>,
          ],
        },
        { etag: versionETag },
      );
      versionETag = (await manager.call('GET', `/api/v1/plan-versions/${version.id}`)).etag;
      await manager.call(
        'PUT',
        `/api/v1/plan-versions/${version.id}/entitlement-mappings`,
        {
          items: [{ serviceDefinitionId: service.id, entitlementCode, unitFactor: '1' }],
        },
        { etag: versionETag },
      );
      versionETag = (await manager.call('GET', `/api/v1/plan-versions/${version.id}`)).etag;
      await manager.call(
        'POST',
        `/api/v1/plan-versions/${version.id}/submit`,
        {},
        { etag: versionETag },
      );
      await planPublisher.call('POST', '/api/v1/session/step-up', {
        password: process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
      });
      versionETag = (await planPublisher.call('GET', `/api/v1/plan-versions/${version.id}`)).etag;
      const published = (
        await planPublisher.call<S<'PlanVersion'>>(
          'POST',
          `/api/v1/plan-versions/${version.id}/publish`,
          {},
          { etag: versionETag },
        )
      ).data;
      expect(published.status).toBe('PUBLISHED');
      receipt.phase = 'PLAN_PUBLISHED';
      save(receipt);
      const contract = (
        await maker.call<S<'Contract'>>(
          'POST',
          '/api/v1/contracts',
          {
            code: `ACCEPT_INPATIENT_CONTRACT_${suffix}`,
            name: `Acceptance inpatient exact service ${suffix}`,
            domainCode: 'HEALTH',
            payerOrganizationId: program.payerOrganizationId,
            sponsorOrganizationId: program.sponsorOrganizationId,
            providerProfileId: readiness.providerProfileId,
          } satisfies S<'CreateContractRequest'>,
          { expected: 201 },
        )
      ).data;
      receipt.contractId = contract.id;
      await maker.call(
        'PATCH',
        `/api/v1/contracts/${contract.id}`,
        { status: 'ACTIVE' },
        { etag: (await maker.call('GET', `/api/v1/contracts/${contract.id}`)).etag },
      );
      contractVersion = (
        await maker.call<S<'ContractVersion'>>(
          'POST',
          `/api/v1/contracts/${contract.id}/versions`,
          {
            currencyCode: 'TRY',
            validFrom: start,
            validTo: end,
          } satisfies S<'CreateContractVersionRequest'>,
          { expected: 201 },
        )
      ).data;
      receipt.contractVersionId = contractVersion.id;
      let contractETag = (
        await maker.call('GET', `/api/v1/contract-versions/${contractVersion.id}`)
      ).etag;
      const lists = (
        await maker.call<S<'PriceListList'>>(
          'PUT',
          `/api/v1/contract-versions/${contractVersion.id}/price-lists`,
          {
            items: [
              { code: `ACCEPT_LIST_${suffix}`, name: `Exact inpatient ${suffix}`, priority: 100 },
            ],
          } satisfies S<'ReplacePriceListsRequest'>,
          { etag: contractETag },
        )
      ).data;
      expect(lists.items).toHaveLength(1);
      const list = lists.items[0]!;
      receipt.priceListId = list.id;
      const listETag = (await maker.call('GET', `/api/v1/price-lists/${list.id}/items`)).etag;
      const items = (
        await maker.call<S<'PriceItemPage'>>(
          'PUT',
          `/api/v1/price-lists/${list.id}/items`,
          {
            items: [
              {
                serviceDefinitionId: service.id,
                unitType: 'NIGHT',
                pricingMethod: 'UNIT',
                amount: '750',
                memberShareMethod: 'NONE',
                validFrom: start,
                validTo: end,
                priority: 100,
              },
            ],
          } satisfies S<'ReplacePriceItemsRequest'>,
          { etag: listETag },
        )
      ).data;
      expect(items.items).toHaveLength(1);
      expect(items.items[0]!.serviceDefinitionId).toBe(service.id);
      receipt.priceItemId = items.items[0]!.id;
      contractETag = (await maker.call('GET', `/api/v1/contract-versions/${contractVersion.id}`))
        .etag;
      await maker.call(
        'POST',
        `/api/v1/contract-versions/${contractVersion.id}/submit`,
        {},
        { etag: contractETag },
      );
    }
    await publisher.call('POST', '/api/v1/session/step-up', {
      password: process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
    });
    const review = await publisher.call<S<'ContractVersion'>>(
      'GET',
      `/api/v1/contract-versions/${contractVersion.id}`,
    );
    expect(['UNDER_REVIEW', 'PUBLISHED']).toContain(review.data.status);
    expect(review.data.priceLists).toHaveLength(1);
    const reviewedItems = (
      await publisher.call<S<'PriceItemPage'>>(
        'GET',
        `/api/v1/price-lists/${review.data.priceLists[0]!.id}/items`,
      )
    ).data.items;
    expect(reviewedItems).toHaveLength(1);
    expect(reviewedItems[0]!.serviceDefinitionId).toBe(service.id);
    expect(reviewedItems[0]!.amount).toBe('750');
    receipt.publisherPriceReview = {
      versionStatus: review.data.status,
      priceItemId: reviewedItems[0]!.id,
      amount: reviewedItems[0]!.amount,
      serviceDefinitionId: reviewedItems[0]!.serviceDefinitionId,
    };
    if (review.data.status === 'UNDER_REVIEW') {
      const tariff = (
        await publisher.call<S<'ContractVersion'>>(
          'POST',
          `/api/v1/contract-versions/${contractVersion.id}/publish`,
          {},
          { etag: review.etag },
        )
      ).data;
      expect(tariff.status).toBe('PUBLISHED');
    }
    receipt.phase = 'TARIFF_PUBLISHED';
    save(receipt);
    await admin.call('POST', '/api/v1/session/step-up', {
      password: process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
    });
    const selectorPath = `/api/v1/admin/programs/${program.id}/admission-service`;
    const prior = await admin.call<S<'ProgramAdmissionService'>>('GET', selectorPath);
    expect(prior.etag).toBeTruthy();
    await adminPage.goto(`${origin}/programs/${program.id}`);
    const selector = adminPage.getByTestId('program-admission-service');
    const serviceChoice = selector.locator('select[name="admissionServiceCode"]');
    await expect(serviceChoice).toBeVisible();
    await expect(serviceChoice.locator(`option[value="${serviceCode}"]`)).toHaveCount(1);
    await serviceChoice.selectOption(serviceCode);
    let injected = false;
    await adminPage.route(`**${selectorPath}`, async (route) => {
      if (route.request().method() !== 'PUT' || injected) return route.continue();
      injected = true;
      await route.fulfill({
        status: 412,
        contentType: 'application/problem+json',
        body: JSON.stringify({ type: 'about:blank', title: 'Version conflict', status: 412 }),
      });
    });
    await selector.getByRole('button', { name: 'Kaydet' }).click();
    await expect(selector.getByRole('button', { name: 'Güncel ayarı yükle' })).toBeVisible();
    expect(injected).toBe(true);
    receipt.selectorControlledUiResponseInjection = {
      status: 412,
      serverConflictProof: false,
      serverMutation: false,
    };
    await selector.getByRole('button', { name: 'Güncel ayarı yükle' }).click();
    await expect(selector.getByRole('button', { name: 'Güncel ayarı yükle' })).toHaveCount(0);
    await serviceChoice.selectOption(serviceCode);
    const selectorResponse = adminPage.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === selectorPath && response.request().method() === 'PUT',
    );
    await selector.getByRole('button', { name: 'Kaydet' }).click();
    expect((await selectorResponse).status()).toBe(200);
    const selected = await admin.call<S<'ProgramAdmissionService'>>('GET', selectorPath);
    expect(selected.data.serviceCode).toBe(serviceCode);
    await adminPage.reload();
    await expect(selector).toContainText(serviceCode);
    await adminPage.setViewportSize({ width: 390, height: 844 });
    await adminPage.reload();
    await expect(selector).toBeVisible();
    await expect(serviceChoice).toHaveValue(serviceCode);
    receipt.selectorBrowser = { desktop: true, phone: true, reload: true };
    receipt.phase = 'SELECTOR_CONFIGURED';
    save(receipt);
    const person = (
      await manager.call<S<'Person'>>(
        'POST',
        '/api/v1/people',
        { firstName: 'Sentetik', lastName: `Yatis${suffix}` },
        { expected: 201 },
      )
    ).data;
    receipt.personId = person.id;
    const membership = (
      await manager.call<S<'SponsorMembership'>>(
        'POST',
        `/api/v1/people/${person.id}/memberships`,
        {
          sponsorOrganizationId: program.sponsorOrganizationId,
          membershipType: 'EMPLOYEE',
          validFrom: start,
        },
        { expected: 201 },
      )
    ).data;
    const enrollment = (
      await manager.call<S<'Enrollment'>>(
        'POST',
        `/api/v1/people/${person.id}/enrollments`,
        {
          sponsorMembershipId: membership.id,
          planId: createdPlan.id,
          validFrom: start,
          enrollmentReason: 'ACCEPT_HOSTED_INPATIENT',
        },
        { expected: 201 },
      )
    ).data;
    receipt.enrollmentId = enrollment.id;
    receipt.phase = 'ENROLLED';
    save(receipt);
    const accounts = async () =>
      (
        await manager.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${person.id}/entitlements?asOf=${today}`,
        )
      ).data.items;
    await expect
      .poll(
        async () => (await accounts()).find((a) => a.enrollmentId === enrollment.id)?.available,
        { timeout: 30000 },
      )
      .toBe(20);
    const quote = (
      await admin.call<S<'PriceQuote'>>('POST', '/api/v1/pricing/quotes', {
        personId: person.id,
        programId: program.id,
        providerProfileId: readiness.providerProfileId,
        serviceDate: today,
        items: [{ serviceDefinitionId: service.id, quantity: '1' }],
        context: { domain: 'HEALTH' },
      } satisfies S<'CreatePriceQuoteRequest'>)
    ).data;
    expect(quote.outcome).toBe('QUOTED');
    expect(quote.contractAmount).toBe('750');
    expect(quote.contractVersionId).toBe(contractVersion.id);
    receipt.priceQuoteId = quote.id;
    receipt.contractAmount = quote.contractAmount;
    receipt.phase = 'PRICE_ASSERTED';
    save(receipt);
    const admissionAt = new Date(Date.now() - 25 * 3600000);
    admissionAt.setSeconds(0, 0);
    const healthCase = (
      await provider.call<S<'HealthCase'>>(
        'POST',
        '/api/v1/health-cases',
        {
          personId: person.id,
          enrollmentId: enrollment.id,
          caseType: 'INPATIENT',
          providerOrganizationId: manifest.providerOrganizationId,
          openedAt: admissionAt.toISOString(),
        } satisfies S<'CreateHealthCase'>,
        { expected: 201 },
      )
    ).data;
    receipt.caseId = healthCase.id;
    const encounter = (
      await provider.call<S<'Encounter'>>(
        'POST',
        `/api/v1/health-cases/${healthCase.id}/encounters`,
        {
          encounterType: 'INPATIENT',
          startedAt: admissionAt.toISOString(),
          endedAt: admissionAt.toISOString(),
          notesClinical: `Synthetic inpatient ${suffix}`,
        } satisfies S<'CreateEncounter'>,
        { expected: 201 },
      )
    ).data;
    const system = (
      await provider.call<S<'CodeSystemPage'>>('GET', '/api/v1/code-systems?limit=100')
    ).data.items.find((s) => s.code === 'ICD10')!;
    const code = (
      await provider.call<S<'CodeValuePage'>>(
        'GET',
        `/api/v1/code-systems/${system.id}/values?q=J06.9`,
      )
    ).data.items.find((c) => c.code === 'J06.9')!;
    const diagnosis = (
      await provider.call<{ items: S<'Diagnosis'>[] }>(
        'PUT',
        `/api/v1/encounters/${encounter.id}/diagnoses`,
        {
          items: [{ codeValueId: code.id, diagnosisType: 'PRIMARY' }],
        },
      )
    ).data.items[0]!;
    const stay = (
      await provider.call<S<'InpatientStay'>>(
        'POST',
        '/api/v1/inpatient-stays',
        {
          caseId: healthCase.id,
          providerOrganizationId: manifest.providerOrganizationId,
          admissionAt: admissionAt.toISOString(),
          estimatedDays: 5,
          admissionDiagnosisId: diagnosis.id,
        } satisfies S<'CreateInpatientStay'>,
        { expected: 201 },
      )
    ).data;
    receipt.stayId = stay.id;
    receipt.requestId = stay.serviceRequestId;
    receipt.phase = 'ADMISSION_REQUESTED';
    save(receipt);
    const pending = await reviewer.call<S<'ServiceRequest'>>(
      'GET',
      `/api/v1/service-requests/${stay.serviceRequestId}`,
    );
    await reviewer.call(
      'POST',
      `/api/v1/service-requests/${stay.serviceRequestId}/approve`,
      { reasonCode: 'ACCEPT_INPATIENT_APPROVAL' },
      { etag: pending.etag },
    );
    const stayPath = `/api/v1/inpatient-stays/${stay.id}`;
    await expect
      .poll(async () => (await provider.call<S<'InpatientStay'>>('GET', stayPath)).data.status, {
        timeout: 45000,
      })
      .toBe('AUTHORIZED');
    expect((await accounts())[0]!.reserved).toBe(5);
    let current = await provider.call<S<'InpatientStay'>>('GET', stayPath);
    const extension = (
      await provider.call<S<'InpatientStay'>>(
        'POST',
        `${stayPath}/extensions`,
        {
          additionalDays: 3,
          reasonCode: 'ACCEPT_INPATIENT_EXTENSION',
        },
        { etag: current.etag },
      )
    ).data;
    expect(extension.extensions).toHaveLength(1);
    const extensionRequest = await reviewer.call<S<'ServiceRequest'>>(
      'GET',
      `/api/v1/service-requests/${extension.extensions[0]!.serviceRequestId}`,
    );
    await reviewer.call(
      'POST',
      `/api/v1/service-requests/${extensionRequest.data.id}/approve`,
      { reasonCode: 'ACCEPT_INPATIENT_EXTENSION_APPROVAL' },
      { etag: extensionRequest.etag },
    );
    await expect
      .poll(
        async () => (await provider.call<S<'InpatientStay'>>('GET', stayPath)).data.authorizedDays,
        { timeout: 45000 },
      )
      .toBe(8);
    current = await provider.call<S<'InpatientStay'>>('GET', stayPath);
    const dischargeAt = new Date();
    dischargeAt.setSeconds(0, 0);
    const discharged = (
      await provider.call<S<'InpatientStay'>>(
        'POST',
        `${stayPath}/discharge`,
        {
          dischargeAt: dischargeAt.toISOString(),
        },
        { etag: current.etag },
      )
    ).data;
    expect(discharged.status).toBe('DISCHARGED');
    expect(Number(discharged.actualDays)).toBe(2);
    expect([Number(discharged.authorizedDays), Number(discharged.releasedDays)]).toEqual([8, 6]);
    const afterDischarge = (await accounts())[0]!;
    expect([afterDischarge.available, afterDischarge.reserved, afterDischarge.consumed]).toEqual([
      18, 2, 0,
    ]);
    receipt.phase = 'DISCHARGED';
    receipt.ledgerAfterDischarge = [
      afterDischarge.available,
      afterDischarge.reserved,
      afterDischarge.consumed,
    ];
    save(receipt);
    const sourcePath = `/api/v1/claims/case-sources/${healthCase.id}`;
    const source = await billing.call<S<'ClaimCaseSourceDetail'>>('GET', sourcePath);
    expect(source.data.lines).toHaveLength(1);
    expect(source.data.lines[0]!.serviceCode).toBe(serviceCode);
    expect(Number(source.data.lines[0]!.quantity)).toBe(2);
    const claim = await billing.call<S<'Claim'>>(
      'POST',
      sourcePath,
      {
        lines: [{ serviceDefinitionId: service.id, quantity: '2', lineAmount: '1500' }],
      },
      { etag: source.etag, expected: 201 },
    );
    receipt.claimId = claim.data.id;
    const submitted = (
      await billing.call<S<'Claim'>>(
        'POST',
        `/api/v1/claims/${claim.data.id}/submit`,
        {},
        { etag: claim.etag },
      )
    ).data;
    expect(submitted.status).toBe('APPROVED');
    const final = (await accounts())[0]!;
    expect([final.available, final.reserved, final.consumed]).toEqual([18, 0, 2]);
    const ready = (
      await billing.call<S<'ClaimInvoiceReadiness'>>(
        'GET',
        `/api/v1/claims/${claim.data.id}/invoice-readiness`,
      )
    ).data;
    expect(ready.ready).toBe(true);
    receipt.ledgerFinal = [final.available, final.reserved, final.consumed];
    receipt.invoiceReady = ready.ready;
    receipt.phase = 'PASS';
    save(receipt);
  } catch (error) {
    receipt.phase = 'FAILED';
    receipt.failure = error instanceof Error ? error.message : String(error);
    save(receipt);
    throw error;
  } finally {
    await adminPage.unrouteAll().catch(() => {});
    await Promise.allSettled([
      maker.close(),
      publisher.close(),
      manager.close(),
      planPublisher.close(),
      admin.close(),
      provider.close(),
      reviewer.close(),
      billing.close(),
    ]);
  }
});
