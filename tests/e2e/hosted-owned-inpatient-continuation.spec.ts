import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
test.skip(
  process.env['E2E_HOSTED_OWNED_INPATIENT_CONTINUATION'] !== '1' ||
    process.env['E2E_EXISTING_UI_URL'] !== 'https://bioindex.net',
);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

test('finish the existing owned inpatient extension, discharge, and claim', async () => {
  test.setTimeout(180_000);
  const manifest = JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as {
    runId: string;
    actors: { roleCode: string; username: string }[];
  };
  const receipt = JSON.parse(
    readFileSync('tmp/hosted-owned-inpatient/receipt.json', 'utf8'),
  ) as Record<string, unknown> & {
    runId: string;
    personId: string;
    enrollmentId: string;
    caseId: string;
    stayId: string;
    serviceCode: string;
    serviceDefinitionId: string;
    claimId?: string;
  };
  expect(receipt.runId).toBe(manifest.runId);
  for (const field of ['personId', 'enrollmentId', 'caseId', 'stayId', 'serviceDefinitionId'])
    expect(receipt[field], field).toBeTruthy();
  const role = (code: string) => manifest.actors.find((a) => a.roleCode === code)!.username;
  const manager = new Actor(await request.newContext(), 'backoffice', true);
  const provider = new Actor(await request.newContext(), 'provider', true);
  const billing = new Actor(await request.newContext(), 'provider', true);
  const save = () => {
    mkdirSync('tmp/hosted-owned-inpatient', { recursive: true });
    writeFileSync('tmp/hosted-owned-inpatient/receipt.json', JSON.stringify(receipt, null, 2));
  };
  delete receipt.failure;
  delete receipt.priorFailure;
  receipt.priorFailureReceipts = [
    'tmp/hosted-owned-inpatient/receipt-rc6-failed.json',
    'tmp/hosted-owned-inpatient/receipt-rc8-ui-failed.json',
    'tmp/hosted-owned-inpatient/receipt-rc8-resume2-failed.json',
  ];
  receipt.phase = 'CONTINUING_EXISTING_STAY';
  save();
  try {
    await Promise.all([
      manager.login(role('PROGRAM_MANAGER')),
      provider.login(role('PROVIDER_STAFF')),
      billing.login(role('PROVIDER_BILLING')),
    ]);
    const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
      new Date(),
    );
    const accounts = async () => {
      const rows = (
        await manager.call<{ items: S<'EntitlementAccount'>[] }>(
          'GET',
          `/api/v1/people/${receipt.personId}/entitlements?asOf=${today}`,
        )
      ).data.items.filter((a) => a.enrollmentId === receipt.enrollmentId);
      expect(rows).toHaveLength(1);
      return rows[0]!;
    };
    const stayPath = `/api/v1/inpatient-stays/${receipt.stayId}`;
    let stay = await provider.call<S<'InpatientStay'>>('GET', stayPath);
    expect(stay.data.extensions).toHaveLength(1);
    expect(Number(stay.data.authorizedDays)).toBe(8);
    if (stay.data.status === 'AUTHORIZED') {
      const reserved = await accounts();
      expect([reserved.available, reserved.reserved, reserved.consumed].map(Number)).toEqual([
        12, 8, 0,
      ]);
      const dischargeAt = new Date();
      dischargeAt.setSeconds(0, 0);
      stay = await provider.call<S<'InpatientStay'>>(
        'POST',
        `${stayPath}/discharge`,
        { dischargeAt: dischargeAt.toISOString() },
        { etag: stay.etag },
      );
    }
    expect(stay.data.status).toBe('DISCHARGED');
    expect(Number(stay.data.actualDays)).toBe(2);
    expect(Number(stay.data.releasedDays)).toBe(6);
    const afterDischarge = await accounts();
    expect(
      [afterDischarge.available, afterDischarge.reserved, afterDischarge.consumed].map(Number),
    ).toEqual([18, 2, 0]);
    receipt.ledgerAfterDischarge = [
      afterDischarge.available,
      afterDischarge.reserved,
      afterDischarge.consumed,
    ];
    receipt.phase = 'DISCHARGED';
    save();

    if (!receipt.claimId) {
      const sourcePath = `/api/v1/claims/case-sources/${receipt.caseId}`;
      const source = await billing.call<S<'ClaimCaseSourceDetail'>>('GET', sourcePath);
      expect(source.data.lines).toHaveLength(1);
      expect(source.data.lines[0]!.serviceCode).toBe(receipt.serviceCode);
      expect(Number(source.data.lines[0]!.quantity)).toBe(2);
      const claim = await billing.call<S<'Claim'>>(
        'POST',
        sourcePath,
        {
          lines: [
            { serviceDefinitionId: receipt.serviceDefinitionId, quantity: '2', lineAmount: '1500' },
          ],
        },
        { etag: source.etag, expected: 201 },
      );
      receipt.claimId = claim.data.id;
      receipt.phase = 'CLAIM_CREATED';
      save();
    }
    const claimPath = `/api/v1/claims/${receipt.claimId}`;
    let claim = await billing.call<S<'Claim'>>('GET', claimPath);
    if (claim.data.status === 'DRAFT') {
      claim = await billing.call<S<'Claim'>>(
        'POST',
        `${claimPath}/submit`,
        {},
        { etag: claim.etag },
      );
    }
    expect(claim.data.status).toBe('APPROVED');
    const final = await accounts();
    expect(
      [final.totalGranted, final.available, final.reserved, final.consumed].map(Number),
    ).toEqual([20, 18, 0, 2]);
    const readiness = (
      await billing.call<S<'ClaimInvoiceReadiness'>>('GET', `${claimPath}/invoice-readiness`)
    ).data;
    expect(readiness.ready).toBe(true);
    receipt.ledgerFinal = [final.available, final.reserved, final.consumed];
    receipt.invoiceReady = true;
    receipt.phase = 'PASS';
    save();
  } catch (error) {
    receipt.phase = 'FAILED';
    receipt.failure = error instanceof Error ? error.message : String(error);
    save();
    throw error;
  } finally {
    await Promise.allSettled([manager.close(), provider.close(), billing.close()]);
  }
});
