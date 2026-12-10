import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
const enabled = process.env['E2E_HOSTED_CLINICAL_PLAN_SUPPLEMENT'] === '1';
test.skip(!enabled || origin !== 'https://bioindex.net', 'hosted owned plan cohort only');

interface Manifest {
  runId: string;
  tenantId: string;
  actors: { roleCode: string; username: string; actorId: string }[];
}
function date(days: number) {
  const value = new Date();
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(value);
  const from = new Date(`${today}T12:00:00Z`);
  from.setUTCDate(from.getUTCDate() + days);
  return from.toISOString().slice(0, 10);
}
function evidence(value: unknown) {
  const directory = 'tmp/hosted-clinical-plan-supplement';
  mkdirSync(directory, { recursive: true });
  writeFileSync(`${directory}/plan-maker-checker-receipt.json`, JSON.stringify(value, null, 2));
}

test('fresh program and plan: maker UI submits, separate checker UI publishes, enrollment grants exact balance', async ({
  browser,
}) => {
  test.setTimeout(180_000);
  const manifest = JSON.parse(
    readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8').replace(/^\uFEFF/, ''),
  ) as Manifest;
  expect(manifest.runId).toMatch(/^ACCEPT_.*_ROLES$/);
  const makerAccount = manifest.actors.find((a) => a.roleCode === 'PROGRAM_MANAGER')!;
  const checkerAccount = manifest.actors.find((a) => a.roleCode === 'PLAN_PUBLISHER')!;
  expect(makerAccount.actorId).not.toBe(checkerAccount.actorId);
  const suffix = randomUUID().slice(0, 8).toUpperCase();
  const programCode = `ACCEPT_CLIN_${suffix}`;
  const planCode = `PLAN_${suffix}`;
  const entitlementCode = `SESSION_${suffix}`;
  const start = date(-10);
  const end = date(30);
  const makerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const checkerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  makerPage.setDefaultTimeout(15_000);
  checkerPage.setDefaultTimeout(15_000);
  const maker = new Actor(makerPage.request, 'backoffice');
  const checker = new Actor(checkerPage.request, 'backoffice');
  const receipt: Record<string, unknown> = {
    runId: manifest.runId,
    programCode,
    planCode,
    entitlementCode,
    makerActorId: makerAccount.actorId,
    checkerActorId: checkerAccount.actorId,
    phase: 'START',
  };
  try {
    await maker.login(makerAccount.username);
    await checker.login(checkerAccount.username);

    await makerPage.goto(`${origin}/programs/new`);
    await expect(makerPage.locator('input[name="code"]')).toBeVisible();
    await makerPage.locator('input[name="code"]').fill(programCode);
    await makerPage.locator('input[name="name"]').fill(`Acceptance plan ${suffix}`);
    await makerPage.locator('select[name="programType"]').selectOption('EMPLOYEE_BENEFIT');
    const sponsor = makerPage.locator('select[name="sponsorOrganizationId"]');
    const payer = makerPage.locator('select[name="payerOrganizationId"]');
    await expect.poll(async () => sponsor.locator('option').count()).toBeGreaterThan(1);
    await expect.poll(async () => payer.locator('option').count()).toBeGreaterThan(1);
    const sponsorId = await sponsor.locator('option:not([value=""])').first().getAttribute('value');
    const payerId = await payer.locator('option:not([value=""])').first().getAttribute('value');
    expect(sponsorId).toBeTruthy();
    expect(payerId).toBeTruthy();
    await sponsor.selectOption(sponsorId!);
    await payer.selectOption(payerId!);
    await makerPage.locator('input[name="validFrom"]').fill(start);
    await makerPage.locator('input[name="validTo"]').fill(end);
    const programResponse = makerPage.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/programs' && r.request().method() === 'POST',
    );
    await makerPage.locator('form button[type="submit"]').click();
    const createdProgram = await programResponse;
    expect(createdProgram.status()).toBe(201);
    const program = (await createdProgram.json()) as S<'Program'>;
    expect(program.code).toBe(programCode);
    expect(program.status).toBe('DRAFT');
    receipt.programId = program.id;
    receipt.phase = 'PROGRAM_CREATED';
    evidence(receipt);
    await expect(makerPage).toHaveURL(new RegExp(`/programs/${program.id}$`));
    await makerPage.locator('select[name="status"]').selectOption('ACTIVE');
    await expect
      .poll(
        async () =>
          (await maker.call<S<'Program'>>('GET', `/api/v1/programs/${program.id}`)).data.status,
      )
      .toBe('ACTIVE');

    await makerPage.getByRole('button', { name: /^Yeni plan/ }).click();
    const planDialog = makerPage.getByRole('dialog');
    await planDialog.locator('input[name="code"]').fill(planCode);
    await planDialog.locator('input[name="name"]').fill(`Acceptance benefit ${suffix}`);
    const planResponse = makerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === `/api/v1/programs/${program.id}/plans` &&
        r.request().method() === 'POST',
    );
    await planDialog.locator('button[type="submit"]').click();
    const createdPlan = await planResponse;
    expect(createdPlan.status()).toBe(201);
    const plan = (await createdPlan.json()) as S<'Plan'>;
    expect(plan.code).toBe(planCode);
    receipt.planId = plan.id;
    receipt.phase = 'PLAN_CREATED';
    evidence(receipt);
    await makerPage.getByRole('link', { name: `Acceptance benefit ${suffix}` }).click();
    await expect(makerPage).toHaveURL(new RegExp(`/plans/${plan.id}$`));
    await makerPage.locator('select[name="status"]').selectOption('ACTIVE');
    await expect
      .poll(
        async () => (await maker.call<S<'Plan'>>('GET', `/api/v1/plans/${plan.id}`)).data.status,
      )
      .toBe('ACTIVE');

    await makerPage.getByRole('button', { name: /^Yeni sürüm/ }).click();
    const versionDialog = makerPage.getByRole('dialog');
    await versionDialog.locator('input[name="validFrom"]').fill(start);
    await versionDialog.locator('input[name="validTo"]').fill(end);
    const versionResponse = makerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === `/api/v1/plans/${plan.id}/versions` &&
        r.request().method() === 'POST',
    );
    await versionDialog.locator('button[type="submit"]').click();
    const createdVersion = await versionResponse;
    expect(createdVersion.status()).toBe(201);
    const version = (await createdVersion.json()) as S<'PlanVersion'>;
    receipt.versionId = version.id;
    receipt.phase = 'VERSION_CREATED';
    evidence(receipt);
    await expect(makerPage).toHaveURL(new RegExp(`/plan-versions/${version.id}$`));
    const definitions = makerPage.getByTestId('definitions-form');
    await definitions.locator('input[name="items.0.code"]').fill(entitlementCode);
    await definitions.locator('input[name="items.0.name"]').fill(`Acceptance money ${suffix}`);
    await definitions.locator('input[name="items.0.currencyCode"]').fill('');
    await definitions.locator('select[name="items.0.unitType"]').selectOption('SESSION');
    await definitions.locator('input[name="items.0.initialQuantity"]').fill('20');
    const definitionsResponse = makerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname ===
          `/api/v1/plan-versions/${version.id}/entitlement-definitions` &&
        r.request().method() === 'PUT',
    );
    await definitions.locator('button[type="submit"]').click();
    expect((await definitionsResponse).status()).toBe(200);
    await expect
      .poll(
        async () =>
          (await maker.call<S<'PlanVersion'>>('GET', `/api/v1/plan-versions/${version.id}`)).data
            .definitions.length,
      )
      .toBe(1);
    const service = (
      await maker.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?limit=200',
      )
    ).data.items.find((item) => item.code === 'PHYSIO_SESSION');
    expect(service).toBeTruthy();
    const beforeMapping = await maker.call<S<'PlanVersion'>>(
      'GET',
      `/api/v1/plan-versions/${version.id}`,
    );
    await maker.call(
      'PUT',
      `/api/v1/plan-versions/${version.id}/entitlement-mappings`,
      {
        items: [{ serviceDefinitionId: service!.id, entitlementCode, unitFactor: '1' }],
      },
      { etag: beforeMapping.etag },
    );
    receipt.serviceDefinitionId = service!.id;
    receipt.mappingCount = 1;
    evidence(receipt);
    await makerPage.reload();
    await expect(makerPage.getByRole('button', { name: /^İncelemeye/ }).first()).toBeVisible();
    await makerPage
      .getByRole('button', { name: /^İncelemeye/ })
      .first()
      .click();
    const submitDialog = makerPage.getByRole('dialog');
    const submitResponse = makerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === `/api/v1/plan-versions/${version.id}/submit` &&
        r.request().method() === 'POST',
    );
    await submitDialog.getByRole('button', { name: /^İncelemeye/ }).click();
    expect((await submitResponse).status()).toBe(200);
    const review = (
      await maker.call<S<'PlanVersion'>>('GET', `/api/v1/plan-versions/${version.id}`)
    ).data;
    expect(review.status).toBe('UNDER_REVIEW');
    expect(review.submittedBy).toBe(makerAccount.actorId);
    await expect(makerPage.getByRole('button', { name: /^Yayınla/ })).toHaveCount(0);
    const denied = await maker.call<{ code: string }>(
      'POST',
      `/api/v1/plan-versions/${version.id}/publish`,
      {},
      {
        expected: 403,
        etag: (await maker.call('GET', `/api/v1/plan-versions/${version.id}`)).etag,
      },
    );
    expect(denied.data.code).toBe('PERMISSION_DENIED');
    receipt.phase = 'MAKER_BLOCKED';
    evidence(receipt);

    await checkerPage.goto(`${origin}/plan-versions/${version.id}`);
    await expect(checkerPage.getByRole('button', { name: /^Yayınla/ })).toBeVisible();
    await expect(checkerPage.getByTestId('definitions-form')).toHaveCount(0);
    await checkerPage.getByRole('button', { name: /^Yayınla/ }).click();
    const publishDialog = checkerPage.getByRole('dialog');
    await publishDialog.getByRole('button', { name: /^Yayınla/ }).click();
    const stepUp = checkerPage.getByRole('dialog');
    await expect(stepUp).toBeVisible();
    await stepUp.locator('input[type="password"]').fill(process.env['KAPSORA_SEED_DEMO_PASSWORD']!);
    const publishResponse = checkerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === `/api/v1/plan-versions/${version.id}/publish` &&
        r.request().method() === 'POST' &&
        r.status() === 200,
    );
    await stepUp.getByRole('button', { name: /^Do/ }).click();
    expect((await publishResponse).status()).toBe(200);
    const published = (
      await checker.call<S<'PlanVersion'>>('GET', `/api/v1/plan-versions/${version.id}`)
    ).data;
    expect(published.status).toBe('PUBLISHED');
    expect(published.publishedBy).toBe(checkerAccount.actorId);
    expect(published.configurationHash).toMatch(/^[0-9a-f]{64}$/);
    expect(published.definitions).toHaveLength(1);
    expect(published.definitions[0]!.code).toBe(entitlementCode);
    receipt.configurationHash = published.configurationHash;
    receipt.phase = 'PUBLISHED';
    evidence(receipt);

    const person = (
      await maker.call<S<'Person'>>(
        'POST',
        '/api/v1/people',
        { firstName: 'Sentetik', lastName: `Plan${suffix}` },
        { expected: 201 },
      )
    ).data;
    const membership = (
      await maker.call<S<'SponsorMembership'>>(
        'POST',
        `/api/v1/people/${person.id}/memberships`,
        {
          sponsorOrganizationId: sponsorId,
          membershipType: 'EMPLOYEE',
          validFrom: start,
          validTo: end,
        },
        { expected: 201 },
      )
    ).data;
    const enrollment = (
      await maker.call<S<'Enrollment'>>(
        'POST',
        `/api/v1/people/${person.id}/enrollments`,
        {
          sponsorMembershipId: membership.id,
          planId: plan.id,
          validFrom: start,
          validTo: end,
          enrollmentReason: 'SYNTHETIC_PLAN_ACCEPTANCE',
        },
        { expected: 201 },
      )
    ).data;
    await expect
      .poll(async () =>
        String(
          (
            await maker.call<{ items: S<'EntitlementAccount'>[] }>(
              'GET',
              `/api/v1/people/${person.id}/entitlements?asOf=${start}`,
            )
          ).data.items.find(
            (a) => a.enrollmentId === enrollment.id && a.definition.code === entitlementCode,
          )?.available,
        ),
      )
      .toBe('20');
    receipt.personId = person.id;
    receipt.membershipId = membership.id;
    receipt.enrollmentId = enrollment.id;
    receipt.initialQuantity = '20';
    receipt.phase = 'ENROLLED';
    evidence(receipt);
  } finally {
    await checker.close();
    await maker.close();
  }
});
