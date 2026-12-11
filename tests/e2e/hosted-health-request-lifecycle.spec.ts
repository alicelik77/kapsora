import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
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
  'requires explicit hosted synthetic-write opt-in and new cohort',
);

test('hosted synthetic request return, correction, resubmission and cancellation', async ({
  browser,
}) => {
  test.setTimeout(180_000);
  const cohort = readCohort();
  const priorPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-health-request-lifecycle.json',
  );
  const prior = existsSync(priorPath)
    ? (JSON.parse(readFileSync(priorPath, 'utf8')) as { ids: Record<string, string> })
    : undefined;
  const ids: Record<string, string> = { runId: cohort.runId, personId: cohort.health.personId };
  if (prior?.ids['runId'] === cohort.runId) Object.assign(ids, prior.ids);
  let stage = 'fixture';
  const receipt = () => recordEvidence('hosted-health-request-lifecycle', { ids, stage });
  const providerPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const doctorPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const provider = new HostedActor(await apiRequest.newContext(), 'provider');
  const doctor = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const admin = new HostedActor(await apiRequest.newContext(), 'backoffice');
  try {
    await provider.login('provider.a');
    await doctor.login('doctor.a');
    await admin.login('admin.a');
    await signIn(providerPage, 'provider.a', 'provider');
    await signIn(doctorPage, 'doctor.a', 'backoffice');
    const service = (
      await provider.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?active=true&limit=200',
      )
    ).data.items.find((row) => row.code === 'PHYSIO_SESSION');
    expect(service).toBeDefined();
    const wallet = async () =>
      (
        await admin.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${cohort.health.personId}/entitlements?asOf=${cohort.today}`,
        )
      ).data.items.find((row) => row.definition.code === 'PHYSIO_SESSION')!;
    const before = await wallet();
    const create = async (key: string) => {
      if (ids[key])
        return provider.call<S<'ServiceRequest'>>('GET', `/api/v1/service-requests/${ids[key]}`);
      const draft = await provider.call<S<'ServiceRequest'>>(
        'POST',
        '/api/v1/service-requests',
        {
          personId: cohort.health.personId,
          enrollmentId: cohort.health.enrollmentId,
          providerOrganizationId: cohort.health.providerOrganizationId,
          requestType: 'PREAUTHORIZATION',
          channel: 'PROVIDER_PORTAL',
          serviceDate: cohort.today,
          items: [
            { serviceDefinitionId: service!.id, requestedQuantity: '1', unitType: 'SESSION' },
          ],
        } satisfies S<'CreateServiceRequest'>,
        { expected: 201 },
      );
      ids[key] = draft.data.id;
      await receipt();
      return draft;
    };
    const correction = await create('correctionRequestId');
    const correctionPath = `/api/v1/service-requests/${correction.data.id}`;
    let current =
      correction.data.status === 'DRAFT' && correction.data.currentVersionNo === 1
        ? await provider.call<S<'ServiceRequest'>>(
            'POST',
            correctionPath + '/submit',
            {},
            { etag: correction.etag },
          )
        : correction;
    expect(['PENDING_REVIEW', 'APPROVED', 'DRAFT']).toContain(current.data.status);
    stage = 'clinical return';
    await receipt();
    if (
      current.data.status === 'PENDING_REVIEW' &&
      Number(current.data.items[0]!.requestedQuantity) === 1
    ) {
      await doctorPage.goto(`${origin}/requests/${correction.data.id}`);
      await doctorPage.getByRole('button', { name: 'İade et', exact: true }).click();
      const dialog = doctorPage.getByRole('dialog');
      await dialog.locator('[name="reasonCode"]').fill('ACCEPTANCE_CORRECTION');
      await dialog
        .locator('[name="reasonText"]')
        .fill('Synthetic correction: change quantity to two.');
      const returned = doctorPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === correctionPath + '/return' &&
          r.request().method() === 'POST',
      );
      await dialog.getByRole('button', { name: 'İade et', exact: true }).click();
      expect((await returned).status()).toBe(200);
      current = await provider.call<S<'ServiceRequest'>>('GET', correctionPath);
    }
    expect(['DRAFT', 'PENDING_REVIEW', 'APPROVED']).toContain(current.data.status);
    if (current.data.status === 'DRAFT' && Number(current.data.items[0]!.requestedQuantity) === 1) {
      stage = 'provider correction';
      await receipt();
      const loaded = providerPage.waitForResponse(
        (r) => new URL(r.url()).pathname === correctionPath && r.request().method() === 'GET',
      );
      await providerPage.goto(`${origin}/portal/requests/${correction.data.id}`);
      const browserResponse = await loaded;
      const browserRequest = (await browserResponse.json()) as S<'ServiceRequest'>;
      recordEvidence('hosted-health-request-read-diagnostic', {
        browserHttpStatus: browserResponse.status(),
        browserStatus: browserRequest.status,
        browserVersion: browserRequest.currentVersionNo,
        browserReturned: Boolean(browserRequest.returnReasonCode),
        actorStatus: current.data.status,
        actorVersion: current.data.currentVersionNo,
        actorReturned: Boolean(current.data.returnReasonCode),
      });
      const form = providerPage.getByTestId('request-correction');
      await expect(form).toBeVisible();
      await form.getByLabel(/^Miktar/).fill('2');
      const saved = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === correctionPath + '/items' && r.request().method() === 'PUT',
      );
      await form.getByRole('button', { name: 'Değişiklikleri kaydet', exact: true }).click();
      expect((await saved).status()).toBe(200);
      const resubmitted = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === correctionPath + '/submit' &&
          r.request().method() === 'POST',
      );
      await form.getByRole('button', { name: 'Talebi gönder', exact: true }).click();
      expect((await resubmitted).status()).toBe(200);
      current = await provider.call<S<'ServiceRequest'>>('GET', correctionPath);
    }
    expect(['PENDING_REVIEW', 'APPROVED']).toContain(current.data.status);
    expect(current.data.currentVersionNo).toBeGreaterThanOrEqual(2);
    ids['correctedVersionNo'] = String(current.data.currentVersionNo);
    expect(Number(current.data.items[0]!.requestedQuantity)).toBe(2);
    const firstVersion = (
      await provider.call<S<'ServiceRequestVersion'>>('GET', correctionPath + '/versions/1')
    ).data;
    expect(Number(firstVersion.items[0]!.requestedQuantity)).toBe(1);
    if (current.data.status === 'PENDING_REVIEW') {
      await doctorPage.goto(`${origin}/requests/${correction.data.id}`);
      await doctorPage.getByRole('button', { name: 'Onayla', exact: true }).click();
      const approval = doctorPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === correctionPath + '/approve' &&
          r.request().method() === 'POST',
      );
      await doctorPage
        .getByRole('dialog')
        .getByRole('button', { name: 'Onayla', exact: true })
        .click();
      expect((await approval).status()).toBe(200);
    }
    expect((await doctor.call<S<'ServiceRequest'>>('GET', correctionPath)).data.status).toBe(
      'APPROVED',
    );
    stage = 'provider cancel';
    await receipt();
    const cancellation = await create('cancelledRequestId');
    const cancelPath = `/api/v1/service-requests/${cancellation.data.id}`;
    const pendingCancel =
      cancellation.data.status === 'DRAFT'
        ? await provider.call<S<'ServiceRequest'>>(
            'POST',
            cancelPath + '/submit',
            {},
            { etag: cancellation.etag },
          )
        : cancellation;
    if (pendingCancel.data.status === 'PENDING_REVIEW') {
      await providerPage.goto(`${origin}/portal/requests/${cancellation.data.id}`);
      const cancel = providerPage.getByRole('button', { name: 'Talebi iptal et', exact: true });
      await cancel.click();
      const dialog = providerPage.getByRole('dialog');
      await dialog.getByRole('combobox').selectOption('INPUT_ERROR');
      const cancelled = providerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === cancelPath + '/cancel' && r.request().method() === 'POST',
      );
      await dialog.getByRole('button', { name: 'Talebi iptal et', exact: true }).click();
      expect((await cancelled).status()).toBe(200);
    }
    expect((await provider.call<S<'ServiceRequest'>>('GET', cancelPath)).data.status).toBe(
      'CANCELLED',
    );
    const after = await wallet();
    expect([after.available, after.reserved, after.consumed]).toEqual([
      before.available,
      before.reserved,
      before.consumed,
    ]);
    stage = 'return correction cancel and wallet verified';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([
      provider.close(),
      doctor.close(),
      admin.close(),
      providerPage.close(),
      doctorPage.close(),
    ]);
  }
});
