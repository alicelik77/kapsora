import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import { Actor } from './real-api-actor';

type S<K extends keyof components['schemas']> = components['schemas'][K];
const base = process.env['E2E_EXISTING_UI_URL'] ?? '';
test.skip(
  process.env['E2E_HOSTED_INPATIENT_TARIFF_READINESS'] !== '1' || base !== 'https://bioindex.net',
);

test('owned program inpatient tariff availability without changing configuration', async () => {
  const roles = JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as {
    providerOrganizationId: string;
    actors: { roleCode: string; username: string }[];
  };
  const plan = JSON.parse(
    readFileSync('tmp/hosted-clinical-plan-supplement/plan-maker-checker-receipt.json', 'utf8'),
  ) as {
    programId: string;
    personId: string;
    phase: string;
  };
  expect(plan.phase).toBe('ENROLLED');
  const maker = new Actor(await apiRequest.newContext(), 'backoffice', true);
  const provider = new Actor(await apiRequest.newContext(), 'provider', true);
  try {
    await maker.login(roles.actors.find((a) => a.roleCode === 'PROGRAM_MANAGER')!.username);
    await provider.login(roles.actors.find((a) => a.roleCode === 'PROVIDER_ADMIN')!.username);
    const profiles = (
      await provider.call<{ items: S<'Provider'>[] }>(
        'GET',
        '/api/v1/providers?limit=100&status=ACTIVE',
      )
    ).data.items;
    const profile = profiles.find((p) => p.tenantOrganizationId === roles.providerOrganizationId);
    expect(profile).toBeTruthy();
    const service = (
      await maker.call<{ items: S<'ServiceDefinition'>[] }>(
        'GET',
        '/api/v1/service-definitions?limit=200',
      )
    ).data.items.find((s) => s.code === 'INPATIENT_DAY');
    const receipt: Record<string, unknown> = {
      providerProfileId: profile!.id,
      programId: plan.programId,
      serviceDefinitionId: service?.id ?? null,
      serviceExists: !!service,
    };
    if (service) {
      const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
        new Date(),
      );
      const quote = await maker.call<S<'PriceQuote'> & { code?: string }>(
        'POST',
        '/api/v1/pricing/quotes',
        {
          personId: plan.personId,
          programId: plan.programId,
          providerProfileId: profile!.id,
          serviceDate: today,
          items: [{ serviceDefinitionId: service.id, quantity: '1' }],
          context: { domain: 'HEALTH' },
        } satisfies S<'CreatePriceQuoteRequest'>,
        { expected: [200, 422, 409] },
      );
      receipt.quoteStatus = quote.status;
      receipt.outcome = quote.data.outcome ?? null;
      receipt.code = quote.data.code ?? null;
      receipt.contractAmount = quote.data.contractAmount ?? null;
    }
    mkdirSync('tmp/hosted-inpatient-tariff-readiness', { recursive: true });
    writeFileSync(
      'tmp/hosted-inpatient-tariff-readiness/receipt.json',
      JSON.stringify(receipt, null, 2),
    );
  } finally {
    await Promise.allSettled([maker.close(), provider.close()]);
  }
});
