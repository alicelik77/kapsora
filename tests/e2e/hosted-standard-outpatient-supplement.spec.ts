import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const base = process.env['E2E_EXISTING_UI_URL'] ?? '';
test.skip(
  process.env['E2E_HOSTED_STANDARD_OUTPATIENT_SUPPLEMENT'] !== '1' ||
    base !== 'https://bioindex.net',
);

test('fresh owned-plan outpatient request reaches report-free claim', async () => {
  test.setTimeout(180_000);
  const manifest = JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as {
    runId: string;
    tenantId: string;
    providerOrganizationId: string;
    actors: { roleCode: string; username: string }[];
  };
  const plan = JSON.parse(
    readFileSync('tmp/hosted-clinical-plan-supplement/plan-maker-checker-receipt.json', 'utf8'),
  ) as {
    phase: string;
    programId: string;
    planId: string;
  };
  expect(plan.phase).toBe('ENROLLED');
  const username = (role: string) => manifest.actors.find((a) => a.roleCode === role)!.username;
  const maker = new Actor(await apiRequest.newContext(), 'backoffice', true);
  const reviewer = new Actor(await apiRequest.newContext(), 'backoffice', true);
  const provider = new Actor(await apiRequest.newContext(), 'provider', true);
  const billing = new Actor(await apiRequest.newContext(), 'provider', true);
  const suffix = randomUUID().slice(0, 8).toUpperCase();
  const receipt: Record<string, unknown> = {
    runId: manifest.runId,
    kind: 'STANDARD_OUTPATIENT',
    phase: 'START',
  };
  const save = () => {
    mkdirSync('tmp/hosted-standard-outpatient-supplement', { recursive: true });
    writeFileSync(
      'tmp/hosted-standard-outpatient-supplement/receipt.json',
      JSON.stringify(receipt, null, 2),
    );
  };
  try {
    await maker.login(username('PROGRAM_MANAGER'));
    await reviewer.login(username('MEDICAL_REVIEWER'));
    await provider.login(username('PROVIDER_STAFF'));
    await billing.login(username('PROVIDER_BILLING'));
    const program = (await maker.call<S<'Program'>>('GET', `/api/v1/programs/${plan.programId}`))
      .data;
    const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
      new Date(),
    );
    expect(program.validFrom! <= today && program.validTo! >= today).toBe(true);
    const person = (
      await maker.call<S<'Person'>>(
        'POST',
        '/api/v1/people',
        { firstName: 'Sentetik', lastName: `Ayaktan${suffix}` },
        { expected: 201 },
      )
    ).data;
    receipt.personId = person.id;
    receipt.phase = 'PERSON_CREATED';
    save();
    const member = (
      await maker.call<S<'SponsorMembership'>>(
        'POST',
        `/api/v1/people/${person.id}/memberships`,
        {
          sponsorOrganizationId: program.sponsorOrganizationId,
          membershipType: 'EMPLOYEE',
          validFrom: today,
        },
        { expected: 201 },
      )
    ).data;
    const enrollment = (
      await maker.call<S<'Enrollment'>>(
        'POST',
        `/api/v1/people/${person.id}/enrollments`,
        {
          sponsorMembershipId: member.id,
          planId: plan.planId,
          validFrom: today,
          enrollmentReason: 'ACCEPT_HOSTED_STANDARD_OUTPATIENT',
        },
        { expected: 201 },
      )
    ).data;
    receipt.enrollmentId = enrollment.id;
    receipt.phase = 'ENROLLED';
    save();
    const balances = async () =>
      (
        await maker.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${person.id}/entitlements?asOf=${today}`,
        )
      ).data.items;
    await expect.poll(async () => (await balances()).length, { timeout: 30000 }).toBe(1);
    const account = (await balances())[0]!;
    expect([account.available, account.reserved, account.consumed]).toEqual([20, 0, 0]);
    receipt.accountId = account.id;
    const service = (
      await provider.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?limit=200',
      )
    ).data.items.find((s) => s.code === 'PHYSIO_SESSION');
    expect(service).toBeTruthy();
    const draft = await provider.call<S<'ServiceRequest'>>(
      'POST',
      '/api/v1/service-requests',
      {
        personId: person.id,
        enrollmentId: enrollment.id,
        providerOrganizationId: manifest.providerOrganizationId,
        requestType: 'PREAUTHORIZATION',
        channel: 'PROVIDER_PORTAL',
        serviceDate: today,
        items: [{ serviceDefinitionId: service!.id, requestedQuantity: '1', unitType: 'SESSION' }],
      } satisfies S<'CreateServiceRequest'>,
      { expected: 201 },
    );
    receipt.requestId = draft.data.id;
    receipt.phase = 'REQUEST_DRAFT';
    save();
    const pending = await provider.call<S<'ServiceRequest'>>(
      'POST',
      `/api/v1/service-requests/${draft.data.id}/submit`,
      {},
      { etag: draft.etag },
    );
    expect(pending.data.status).toBe('PENDING_REVIEW');
    await reviewer.call(
      'POST',
      `/api/v1/service-requests/${draft.data.id}/approve`,
      { reasonCode: 'ACCEPT_STANDARD_APPROVAL' },
      { etag: pending.etag },
    );
    const authorization = await reviewer.call<
      S<'Authorization'> & { code?: string; errors?: { field: string; code: string }[] }
    >(
      'POST',
      '/api/v1/authorizations',
      { requestId: draft.data.id, validTo: new Date(Date.now() + 86400000).toISOString() },
      { expected: [201, 422] },
    );
    if (authorization.status !== 201) {
      receipt.authorizationFailure = {
        status: authorization.status,
        code: authorization.data.code,
        errors: authorization.data.errors?.map((e) => ({ field: e.field, code: e.code })),
      };
      receipt.phase = 'AUTHORIZATION_REFUSED';
      save();
      throw new Error(`authorization refused: ${JSON.stringify(receipt.authorizationFailure)}`);
    }
    receipt.authorizationId = authorization.data.id;
    receipt.phase = 'AUTHORIZED';
    save();
    expect((await balances())[0]!.reserved).toBe(1);
    const healthCase = (
      await provider.call<S<'HealthCase'>>(
        'POST',
        '/api/v1/health-cases',
        {
          personId: person.id,
          enrollmentId: enrollment.id,
          caseType: 'OUTPATIENT',
          providerOrganizationId: manifest.providerOrganizationId,
          serviceRequestId: draft.data.id,
          openedAt: new Date().toISOString(),
        } satisfies S<'CreateHealthCase'>,
        { expected: 201 },
      )
    ).data;
    receipt.caseId = healthCase.id;
    receipt.phase = 'CASE_OPEN';
    save();
    const now = new Date().toISOString();
    const clinicalMarker = `Synthetic outpatient ${randomUUID()}`;
    const encounter = (
      await provider.call<S<'Encounter'>>(
        'POST',
        `/api/v1/health-cases/${healthCase.id}/encounters`,
        {
          encounterType: 'OUTPATIENT',
          startedAt: now,
          endedAt: now,
          notesClinical: clinicalMarker,
        } satisfies S<'CreateEncounter'>,
        { expected: 201 },
      )
    ).data;
    const system = (
      await provider.call<S<'CodeSystemPage'>>('GET', '/api/v1/code-systems?limit=100')
    ).data.items.find((s) => s.code === 'ICD10')!;
    const diagnosisCode = (
      await provider.call<S<'CodeValuePage'>>(
        'GET',
        `/api/v1/code-systems/${system.id}/values?q=J06.9`,
      )
    ).data.items.find((c) => c.code === 'J06.9')!;
    const diagnosis = (
      await provider.call<{ items: S<'Diagnosis'>[] }>(
        'PUT',
        `/api/v1/encounters/${encounter.id}/diagnoses`,
        { items: [{ codeValueId: diagnosisCode.id, diagnosisType: 'PRIMARY' }] },
      )
    ).data.items[0]!;
    const beforeClose = await provider.call<S<'HealthCase'>>(
      'GET',
      `/api/v1/health-cases/${healthCase.id}`,
    );
    const closed = await provider.call<S<'HealthCase'>>(
      'POST',
      `/api/v1/health-cases/${healthCase.id}/close`,
      {},
      { etag: beforeClose.etag },
    );
    expect(closed.data.status).toBe('CLOSED');
    expect(
      (
        await provider.call<S<'MedicalReportPage'>>(
          'GET',
          `/api/v1/medical-reports?caseId=${healthCase.id}`,
        )
      ).data.items,
    ).toHaveLength(0);
    const sourcePath = `/api/v1/claims/case-sources/${healthCase.id}`;
    const source = await billing.call<S<'ClaimCaseSourceDetail'>>('GET', sourcePath);
    expect(source.data.lines).toHaveLength(1);
    expect(JSON.stringify(source.data)).not.toContain(clinicalMarker);
    expect(JSON.stringify(source.data)).not.toContain(diagnosis.id);
    const claim = await billing.call<S<'Claim'>>(
      'POST',
      sourcePath,
      {
        lines: [
          {
            serviceDefinitionId: service!.id,
            quantity: source.data.lines[0]!.quantity,
            lineAmount: '400',
          },
        ],
      },
      { expected: 201, etag: source.etag },
    );
    receipt.claimId = claim.data.id;
    receipt.phase = 'CLAIM_DRAFT';
    save();
    const submitted = await billing.call<S<'Claim'>>(
      'POST',
      `/api/v1/claims/${claim.data.id}/submit`,
      {},
      { etag: claim.etag },
    );
    receipt.claimStatus = submitted.data.status;
    const final = (await balances())[0]!;
    receipt.balance = {
      available: final.available,
      reserved: final.reserved,
      consumed: final.consumed,
    };
    receipt.reportCreated = false;
    receipt.phase = 'CLAIM_SUBMITTED';
    save();
    expect(submitted.data.status).toBe('APPROVED');
    expect([final.available, final.reserved, final.consumed]).toEqual([19, 0, 1]);
    const readiness = (
      await billing.call<S<'ClaimInvoiceReadiness'>>(
        'GET',
        `/api/v1/claims/${claim.data.id}/invoice-readiness`,
      )
    ).data;
    expect(readiness.ready).toBe(true);
    expect(submitted.data.projection).toBe('FINANCIAL');
    expect(JSON.stringify(submitted.data)).not.toContain(clinicalMarker);
    receipt.invoiceReady = readiness.ready;
    receipt.phase = 'PASS';
    save();
  } finally {
    await Promise.allSettled([maker.close(), reviewer.close(), provider.close(), billing.close()]);
  }
});
