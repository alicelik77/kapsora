import { expect, request, test } from '@playwright/test';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import {
  HostedActor,
  origin,
  readCohort,
  recordEvidence,
  signIn,
} from './hosted-acceptance-support';
import { syntheticPDF } from './synthetic-pdf';
type S<K extends keyof components['schemas']> = components['schemas'][K];
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    process.env['KAPSORA_COMPLETION_SUPPLEMENT'] !== '1',
  'explicit owned worklist supplement only',
);

test('owned medical work item claim, release, re-claim and complete with exact replay', async ({
  page,
}) => {
  test.setTimeout(150_000);
  page.setDefaultTimeout(15_000);
  const cohort = readCohort();
  const provider = new HostedActor(await request.newContext(), 'provider');
  const doctor = new HostedActor(await request.newContext(), 'backoffice');
  const finance = new HostedActor(await request.newContext(), 'backoffice');
  const ids: Record<string, string> = { personId: cohort.health.personId, runId: cohort.runId };
  let stage = 'start';
  try {
    await provider.login('provider.a');
    await doctor.login('doctor.a');
    await finance.login('financial.reviewer');
    await signIn(page, 'provider.a', 'provider');
    const service = (
      await provider.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?active=true&limit=200',
      )
    ).data.items.find((s) => s.code === 'PHYSIO_SESSION')!;
    const receiptPath = join(process.env['KAPSORA_ACCEPTANCE_OUTPUT']!, 'completion-worklist.json');
    const prior = existsSync(receiptPath)
      ? (JSON.parse(readFileSync(receiptPath, 'utf8')) as {
          ids: Record<string, string>;
          stage: string;
        })
      : undefined;
    const resumeId =
      prior?.ids.runId === cohort.runId && prior.stage === 'created'
        ? prior.ids.reportId
        : undefined;
    const report = resumeId
      ? await provider.call<S<'MedicalReport'>>('GET', `/api/v1/medical-reports/${resumeId}`)
      : await provider.call<S<'MedicalReport'>>(
          'POST',
          '/api/v1/medical-reports',
          {
            personId: cohort.health.personId,
            reportType: 'FIZIK_TEDAVI',
            issuedAt: cohort.today,
            issuingProviderOrganizationId: cohort.health.providerOrganizationId,
            validFrom: cohort.today,
            validTo: cohort.today,
            clinicalSummary: 'Synthetic completion queue check',
          },
          { expected: 201 },
        );
    expect(report.data.personId).toBe(cohort.health.personId);
    ids.reportId = report.data.id;
    recordEvidence('completion-worklist', { ids, stage: 'created' });
    const path = `/api/v1/medical-reports/${report.data.id}`;
    await provider.call(
      'PUT',
      path + '/services',
      { items: [{ serviceDefinitionId: service.id, coveredQuantity: '1' }] },
      { etag: report.etag },
    );
    await page.goto(origin + `/portal/reports/${report.data.id}`);
    const form = page.getByTestId('document-upload-form');
    const filename = `completion-queue-${report.data.id.slice(-8)}.pdf`;
    await form
      .getByLabel(/Dosya seç/)
      .setInputFiles({ name: filename, mimeType: 'application/pdf', buffer: syntheticPDF() });
    await form.getByLabel(/Belge türü/).selectOption('MEDICAL_REPORT');
    await expect(form.getByLabel(/Gizlilik/)).toHaveValue('HEALTH');
    await form.getByRole('button', { name: 'Belge yükle', exact: true }).click();
    await expect(
      page
        .getByTestId('documents-table')
        .getByRole('row')
        .filter({ hasText: filename })
        .getByText('Temiz', { exact: true }),
    ).toBeVisible({ timeout: 45_000 });
    const current = await provider.call<S<'MedicalReport'>>('GET', path);
    await provider.call('POST', path + '/submit', {}, { etag: current.etag });
    const list = `/api/v1/work-items?aggregateType=MEDICAL_REPORT&aggregateId=${report.data.id}`;
    const queue = (await doctor.call<S<'WorkItemPage'>>('GET', list)).data.items;
    expect(queue).toHaveLength(1);
    ids.workItemId = queue[0]!.id;
    stage = 'submitted';
    recordEvidence('completion-worklist', { ids, stage });
    const itemPath = `/api/v1/work-items/${ids.workItemId}`;
    expect((await finance.call<S<'WorkItemPage'>>('GET', list)).data.items).toEqual([]);
    await finance.call('GET', itemPath, undefined, { expected: 404 });
    const open = await doctor.call<S<'WorkItem'>>('GET', itemPath);
    const claimed = await doctor.call<S<'WorkItem'>>(
      'POST',
      itemPath + '/claim',
      {},
      { etag: open.etag },
    );
    expect(claimed.data.status).toBe('CLAIMED');
    await doctor.call(
      'POST',
      itemPath + '/release',
      { reasonCode: 'ACCEPTANCE_RECHECK' },
      { etag: open.etag, expected: 412 },
    );
    const released = await doctor.call<S<'WorkItem'>>(
      'POST',
      itemPath + '/release',
      { reasonCode: 'ACCEPTANCE_RECHECK' },
      { etag: claimed.etag },
    );
    expect(released.data.status).toBe('OPEN');
    await doctor.call('POST', itemPath + '/claim', {}, { etag: released.etag });
    const review = await doctor.call<S<'MedicalReport'>>('GET', path);
    await doctor.call(
      'POST',
      path + '/reject',
      { rejectReasonCode: 'ACCEPTANCE_FINISHED' },
      { etag: review.etag },
    );
    const held = await doctor.call<S<'WorkItem'>>('GET', itemPath);
    const key = `completion-${report.data.id}`;
    const completed = await doctor.call<S<'WorkItem'>>(
      'POST',
      itemPath + '/complete',
      { outcomeCode: 'REJECTED' },
      { etag: held.etag, key },
    );
    expect(completed.data.status).toBe('COMPLETED');
    const replay = await doctor.call<S<'WorkItem'>>(
      'POST',
      itemPath + '/complete',
      { outcomeCode: 'REJECTED' },
      { etag: held.etag, key },
    );
    expect(replay.data).toEqual(completed.data);
    await page.reload();
    await expect(page.getByTestId('report-status')).toHaveText('Reddedildi');
    stage = 'passed';
  } finally {
    recordEvidence('completion-worklist', { ids, stage });
    await Promise.allSettled([provider.close(), doctor.close(), finance.close()]);
  }
});
