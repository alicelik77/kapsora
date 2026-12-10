import { readFileSync } from 'node:fs';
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
  'requires the owned hosted synthetic cohort',
);

test('hosted sponsor and finance projections hide clinical case, report and document', async ({
  browser,
}) => {
  test.setTimeout(90_000);
  const cohort = readCohort();
  const receipt = JSON.parse(
    readFileSync(
      join(process.env['KAPSORA_ACCEPTANCE_OUTPUT']!, 'hosted-health-acceptance.json'),
      'utf8',
    ),
  ) as { ids: Record<string, string>; states: Record<string, string> };
  expect(receipt.ids['runId']).toBe(cohort.runId);
  expect(receipt.states['claim']).toBe('APPROVED');
  const ids = receipt.ids;
  const marker = `Synthetic hosted clinical ${cohort.runId}`;
  const hrPage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const financePage = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const hr = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const finance = new HostedActor(await apiRequest.newContext(), 'backoffice');
  const provider = new HostedActor(await apiRequest.newContext(), 'provider');
  const outcomes: Record<string, unknown> = { runId: cohort.runId, caseId: ids['caseId'] };
  try {
    await hr.login('sponsor.hr');
    await finance.login('financial.reviewer');
    await provider.login('provider.a');
    await signIn(hrPage, 'sponsor.hr', 'backoffice');
    await signIn(financePage, 'financial.reviewer', 'backoffice');
    const clinical = (
      await provider.call<S<'HealthCase'>>('GET', `/api/v1/health-cases/${ids['caseId']}`)
    ).data;
    expect(clinical.encounters.some((row) => row.notesClinical === marker)).toBe(true);
    const limited = (await hr.call<S<'HealthCase'>>('GET', `/api/v1/health-cases/${ids['caseId']}`))
      .data;
    expect(limited.projection).toBe('FINANCIAL');
    expect(JSON.stringify(limited)).not.toContain(marker);
    for (const encounter of clinical.encounters) {
      await hr.call('GET', `/api/v1/encounters/${encounter.id}/diagnoses`, undefined, {
        expected: 403,
      });
    }
    const report = (
      await hr.call<S<'MedicalReport'>>('GET', `/api/v1/medical-reports/${ids['reportId']}`)
    ).data;
    expect(report.projection).toBe('FINANCIAL');
    expect(report.documents).toEqual([]);
    expect(JSON.stringify(report)).not.toContain(marker);
    await hr.call(
      'POST',
      `/api/v1/documents/${ids['documentId']}/download`,
      {},
      {
        expected: 403,
      },
    );
    await hr.call('GET', `/api/v1/health-access-log?personId=${ids['personId']}`, undefined, {
      expected: 403,
    });
    const financialClaim = (
      await finance.call<S<'Claim'>>('GET', `/api/v1/claims/${ids['claimId']}`)
    ).data;
    expect(financialClaim.projection).toBe('FINANCIAL');
    expect(JSON.stringify(financialClaim)).not.toContain(marker);
    for (const row of financialClaim.lines) {
      expect(row.diagnosisId).toBeUndefined();
      expect(row.medicalReportId).toBeUndefined();
    }
    await hrPage.goto(`${origin}/people/${ids['personId']}`);
    expect(await hrPage.locator('body').innerText()).not.toContain(marker);
    await financePage.goto(`${origin}/claims/${ids['claimId']}`);
    await expect(financePage.getByTestId('claim-lines')).toHaveAttribute(
      'data-projection',
      'FINANCIAL',
    );
    expect(await financePage.locator('body').innerText()).not.toContain(marker);
    outcomes['hrCaseProjection'] = limited.projection;
    outcomes['hrReportProjection'] = report.projection;
    outcomes['financeClaimProjection'] = financialClaim.projection;
    outcomes['hrClinicalReadDenied'] = true;
    outcomes['hrDocumentDownloadDenied'] = true;
    outcomes['browserClinicalMarkerHidden'] = true;
    recordEvidence('hosted-health-privacy', outcomes);
  } finally {
    await Promise.allSettled([
      hr.close(),
      finance.close(),
      provider.close(),
      hrPage.close(),
      financePage.close(),
    ]);
  }
});
