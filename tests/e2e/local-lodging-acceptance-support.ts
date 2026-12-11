import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, type Page } from '@playwright/test';
import { Actor } from './real-api-actor';

export const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
export { Actor as HostedActor };

export function readCohort() {
  const host = new URL(origin).hostname;
  if (!['localhost', '127.0.0.1'].includes(host))
    throw new Error('Local lodging acceptance requires a loopback origin');
  const lodgingPath = process.env['E2E_LOCAL_LODGING_COHORT'];
  const foreignPath = process.env['E2E_LOCAL_REIMBURSEMENT_COHORT'];
  if (!lodgingPath || !foreignPath)
    throw new Error('Both dedicated local cohort paths are required');
  const lodging = JSON.parse(readFileSync(lodgingPath, 'utf8').replace(/^\uFEFF/, '')) as Record<
    string,
    string
  >;
  const foreign = JSON.parse(readFileSync(foreignPath, 'utf8').replace(/^\uFEFF/, '')) as Record<
    string,
    string
  >;
  if (!lodging.runId?.startsWith('ACCEPT_LOCAL_') || !foreign.runId?.startsWith('ACCEPT_LOCAL_'))
    throw new Error('Only isolated synthetic local cohorts are allowed');
  if (!lodging.memberUsername || !lodging.memberActorId)
    throw new Error('The lodging member must have a fresh PERSON-bound login');
  return {
    runId: lodging.runId,
    today: lodging.today,
    tenantId: lodging.tenantId,
    lodging,
    health: { personId: foreign.personId },
  };
}

export function recordEvidence(name: string, value: unknown) {
  if (!/^[a-zA-Z0-9_-]+$/.test(name)) throw new Error('Invalid evidence name');
  const directory = 'tmp/local-lodging-acceptance/evidence';
  mkdirSync(directory, { recursive: true });
  writeFileSync(join(directory, `${name}.json`), JSON.stringify(value, null, 2));
}

export async function signIn(
  page: Page,
  username: string,
  app: 'member' | 'provider' | 'backoffice',
) {
  const password = process.env['KAPSORA_SEED_DEMO_PASSWORD'];
  if (!password) throw new Error('Local runtime password required');
  const prefix = app === 'member' ? '/uye' : app === 'provider' ? '/portal' : '';
  await page.goto(`${origin}${prefix}/auth/login`);
  await page.getByLabel(/Kullanıcı adı/i).fill(username);
  await page.getByLabel(/^Parola/).fill(password);
  const loginResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/session/login' &&
      response.request().method() === 'POST',
  );
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  const login = await loginResponse;
  if (login.status() !== 200) {
    const data = (await login.json().catch(() => ({}))) as { code?: string };
    throw new Error(`Local ${app} sign-in returned ${login.status()} ${data.code ?? ''}`);
  }
  await expect(page).toHaveURL(
    new RegExp(app === 'member' ? '/uye/' : app === 'provider' ? '/portal/' : '/'),
  );
  await expect(page.getByRole('button', { name: 'Giriş yap', exact: true })).toBeHidden();
}
