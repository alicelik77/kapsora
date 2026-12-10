import { randomUUID } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { HostedActor, readCohort, recordEvidence } from './hosted-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    process.env['KAPSORA_COMPLETION_SUPPLEMENT'] !== '1',
  'explicit owned-fixture supplement only',
);

test('close the owned request left by the initial malformed approval probe', async () => {
  const cohort = readCohort();
  expect(cohort.runId).toBe('ACCEPT_20261110_E8FB70F6');
  const provider = new HostedActor(await request.newContext(), 'provider');
  const id = '01a1c68e-c498-7cbf-bdf7-ae6157a30a76';
  try {
    await provider.login('provider.a');
    const path = `/api/v1/service-requests/${id}`;
    const current = await provider.call<S<'ServiceRequest'>>('GET', path);
    expect(current.data.personId).toBe(cohort.health.personId);
    expect(current.data.providerOrganizationId).toBe(cohort.health.providerOrganizationId);
    if (current.data.status === 'PENDING_REVIEW') {
      await provider.call(
        'POST',
        path + '/cancel',
        { reasonCode: 'INPUT_ERROR' },
        { etag: current.etag },
      );
    }
    expect((await provider.call<S<'ServiceRequest'>>('GET', path)).data.status).toBe('CANCELLED');
    recordEvidence('completion-initial-probe-cleanup', { requestId: id, status: 'CANCELLED' });
  } finally {
    await provider.close();
  }
});

test('owned person contact masks and stale version protect the saved record', async () => {
  const admin = new HostedActor(await request.newContext(), 'backoffice');
  const suffix = randomUUID().replaceAll('-', '');
  try {
    await admin.login('admin.a');
    const created = await admin.call<S<'Person'>>(
      'POST',
      '/api/v1/people',
      {
        firstName: 'Sentetik',
        lastName: `Completion${suffix}`,
        birthDate: '1990-01-01',
      },
      { expected: 201 },
    );
    const path = `/api/v1/people/${created.data.id}`;
    recordEvidence('completion-person', { personId: created.data.id, stage: 'created' });
    const current = await admin.call<S<'Person'>>('GET', path);
    const changed = await admin.call<S<'Person'>>(
      'PATCH',
      path,
      { middleName: 'Version' },
      { etag: current.etag },
    );
    expect(changed.data.middleName).toBe('Version');
    await admin.call('PATCH', path, { middleName: 'Stale' }, { etag: current.etag, expected: 412 });
    expect((await admin.call<S<'Person'>>('GET', path)).data).toEqual(changed.data);
    const address = `completion-${suffix}@example.invalid`;
    const contacts = await admin.call<{ items: S<'PersonContact'>[] }>(
      'PUT',
      path + '/contacts',
      {
        items: [{ channel: 'EMAIL', value: address, primary: true, verified: false }],
      },
      { etag: changed.etag },
    );
    expect(contacts.data.items).toHaveLength(1);
    expect(JSON.stringify(contacts.data)).not.toContain(address);
    const saved = await admin.call<{ items: S<'PersonContact'>[] }>('GET', path + '/contacts');
    expect(saved.data).toEqual(contacts.data);
    await admin.call(
      'PUT',
      path + '/contacts',
      { items: [] },
      { etag: changed.etag, expected: 412 },
    );
    expect((await admin.call('GET', path + '/contacts')).data).toEqual(saved.data);
    recordEvidence('completion-person', {
      personId: created.data.id,
      stage: 'passed',
      patchStale: 412,
      contactStale: 412,
      masked: true,
    });
  } finally {
    await admin.close();
  }
});

test('owned request submission replay, stale decision and terminal transition preserve balances', async () => {
  test.setTimeout(120_000);
  const cohort = readCohort();
  const provider = new HostedActor(await request.newContext(), 'provider');
  const doctor = new HostedActor(await request.newContext(), 'backoffice');
  const admin = new HostedActor(await request.newContext(), 'backoffice');
  try {
    await provider.login('provider.a');
    await doctor.login('doctor.a');
    await admin.login('admin.a');
    const balances = async () =>
      (
        await admin.call(
          'GET',
          `/api/v1/people/${cohort.health.personId}/entitlements?asOf=${cohort.today}`,
        )
      ).data;
    const before = await balances();
    const services = (
      await provider.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?active=true&limit=200',
      )
    ).data.items;
    const service = services.find((item) => item.code === 'PHYSIO_SESSION')!;
    expect(service).toBeTruthy();
    const created = await provider.call<S<'ServiceRequest'>>(
      'POST',
      '/api/v1/service-requests',
      {
        personId: cohort.health.personId,
        enrollmentId: cohort.health.enrollmentId,
        providerOrganizationId: cohort.health.providerOrganizationId,
        requestType: 'PREAUTHORIZATION',
        channel: 'PROVIDER_PORTAL',
        serviceDate: cohort.today,
        items: [{ serviceDefinitionId: service.id, requestedQuantity: '1', unitType: 'SESSION' }],
      },
      { expected: 201 },
    );
    const path = `/api/v1/service-requests/${created.data.id}`;
    recordEvidence('completion-request', { requestId: created.data.id, stage: 'created' });
    const key = randomUUID();
    const submitted = await provider.call<S<'ServiceRequest'>>(
      'POST',
      path + '/submit',
      {},
      { etag: created.etag, key },
    );
    expect(submitted.data.status).toBe('PENDING_REVIEW');
    const replay = await provider.call<S<'ServiceRequest'>>(
      'POST',
      path + '/submit',
      {},
      { etag: created.etag, key },
    );
    expect(replay.data).toEqual(submitted.data);
    expect(replay.etag).toBe(submitted.etag);
    await doctor.call(
      'POST',
      path + '/approve',
      { reasonCode: 'ACCEPTANCE_APPROVAL' },
      { etag: created.etag, expected: 412 },
    );
    expect((await provider.call('GET', path)).data).toEqual(submitted.data);
    const cancelled = await provider.call<S<'ServiceRequest'>>(
      'POST',
      path + '/cancel',
      { reasonCode: 'INPUT_ERROR' },
      { etag: submitted.etag },
    );
    expect(cancelled.data.status).toBe('CANCELLED');
    await provider.call('POST', path + '/submit', {}, { etag: cancelled.etag, expected: 409 });
    expect((await provider.call('GET', path)).data).toEqual(cancelled.data);
    expect(await balances()).toEqual(before);
    recordEvidence('completion-request', {
      requestId: created.data.id,
      stage: 'passed',
      replay: true,
      stale: 412,
      terminal: 409,
      balanceUnchanged: true,
    });
  } finally {
    await Promise.allSettled([provider.close(), doctor.close(), admin.close()]);
  }
});

test('owned paid settlement refuses another payment without changing its ledger', async () => {
  const cohort = readCohort();
  const prior = JSON.parse(
    readFileSync(
      join(process.env['KAPSORA_ACCEPTANCE_OUTPUT']!, 'hosted-health-billing-acceptance.json'),
      'utf8',
    ),
  ) as { ids: Record<string, string> };
  expect(prior.ids['runId']).toBe(cohort.runId);
  const payer = new HostedActor(await request.newContext(), 'backoffice');
  try {
    await payer.login('payer.approver');
    const path = `/api/v1/settlements/${prior.ids['settlementId']}`;
    const before = await payer.call<S<'Settlement'>>('GET', path);
    expect(before.data.status).toBe('PAID');
    const payments = (await payer.call('GET', path + '/payment-records')).data;
    const refused = await payer.call<{ code: string }>(
      'POST',
      path + '/payment-records',
      {
        externalReference: `ACCEPT-COMPLETION-${randomUUID()}`,
        amount: '1',
        paidAt: new Date().toISOString(),
      },
      { expected: 409 },
    );
    expect((await payer.call('GET', path)).data).toEqual(before.data);
    expect((await payer.call('GET', path + '/payment-records')).data).toEqual(payments);
    recordEvidence('completion-paid-transition', {
      settlementId: prior.ids['settlementId'],
      stage: 'passed',
      refusedCode: refused.data.code,
      ledgerUnchanged: true,
    });
  } finally {
    await payer.close();
  }
});
