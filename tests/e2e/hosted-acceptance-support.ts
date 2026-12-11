import { randomUUID } from 'node:crypto';
import { appendFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { expect, type APIRequestContext, type Page } from '@playwright/test';

export const origin = 'https://bioindex.net';
type App = 'backoffice' | 'provider' | 'member';
type CohortPerson = {
  personId: string;
  enrollmentId: string;
  programId: string;
  planId: string;
  providerOrganizationId: string;
  memberUsername?: string;
};
export type HostedCohort = {
  runId: string;
  today: string;
  tenantId: string;
  sponsorOrganizationId: string;
  health: CohortPerson;
  lodging: CohortPerson & { propertyId: string; roomTypeId: string };
  [key: string]: unknown;
};

export function readCohort(): HostedCohort {
  const path = process.env['KAPSORA_HOSTED_COHORT'];
  if (!path) throw new Error('KAPSORA_HOSTED_COHORT must name the owned synthetic cohort');
  const value = JSON.parse(readFileSync(path, 'utf8').replace(/^\uFEFF/, '')) as HostedCohort;
  if (!/^ACCEPT_[A-Z0-9_]+$/.test(value.runId)) throw new Error('Invalid cohort run ID');
  return value;
}

export function recordEvidence(name: string, value: unknown) {
  if (!/^[a-zA-Z0-9_-]+$/.test(name)) throw new Error('Invalid evidence name');
  const directory = process.env['KAPSORA_ACCEPTANCE_OUTPUT'];
  if (!directory) throw new Error('KAPSORA_ACCEPTANCE_OUTPUT required');
  mkdirSync(directory, { recursive: true });
  writeFileSync(join(directory, name + '.json'), JSON.stringify(value, null, 2));
}

export class HostedActor {
  private csrf = '';
  private tenant = '';
  constructor(
    public readonly context: APIRequestContext,
    public readonly app: App,
  ) {}
  async call<T = Record<string, unknown>>(
    method: string,
    path: string,
    body?: unknown,
    options: {
      expected?: number | readonly number[];
      etag?: string;
      key?: string;
      access?: { purpose?: string; reason?: string; projection?: 'FINANCIAL' };
    } = {},
  ) {
    if (!path.startsWith('/api/v1/') || new URL(path, origin).origin !== origin)
      throw new Error('Only the designated hosted API is allowed');
    if (process.env['KAPSORA_HOSTED_WRITE'] !== '1')
      throw new Error('Hosted acceptance opt-in required');
    const key = options.key ?? randomUUID();
    const fetch = async () => {
      try {
        return await this.context.fetch(origin + path, {
          method,
          maxRedirects: 0,
          timeout: 30_000,
          headers: {
            Origin: origin,
            Referer: origin + '/',
            'X-Kapsora-App': this.app,
            ...(this.csrf ? { 'X-CSRF-Token': this.csrf } : {}),
            ...(this.tenant ? { 'X-Tenant-ID': this.tenant } : {}),
            ...(!['GET', 'HEAD'].includes(method) ? { 'Idempotency-Key': key } : {}),
            ...(options.etag ? { 'If-Match': options.etag } : {}),
            ...(method === 'PATCH' ? { 'Content-Type': 'application/merge-patch+json' } : {}),
            ...(options.access?.purpose ? { 'X-Access-Purpose': options.access.purpose } : {}),
            ...(options.access?.reason
              ? { 'X-Access-Reason': encodeURIComponent(options.access.reason) }
              : {}),
            ...(options.access?.projection
              ? { 'X-Access-Projection': options.access.projection }
              : {}),
          },
          ...(body === undefined ? {} : { data: body }),
        });
      } catch {
        throw new Error(`Transport failure: ${method} ${path.split('?')[0]}`);
      }
    };
    let response = await fetch();
    const expected = Array.isArray(options.expected) ? options.expected : [options.expected ?? 200];
    for (
      let attempt = 0;
      response.status() === 429 && !expected.includes(429) && attempt < 4;
      attempt++
    ) {
      const seconds = Number(response.headers()['retry-after']);
      if (!Number.isFinite(seconds) || seconds <= 0 || seconds > 60) break;
      await delay(seconds * 1000);
      response = await fetch();
    }
    for (
      let attempt = 0;
      method === 'GET' &&
      [502, 503, 504].includes(response.status()) &&
      !expected.includes(response.status()) &&
      attempt < 4;
      attempt++
    ) {
      const supplied = Number(response.headers()['retry-after']);
      const seconds =
        Number.isFinite(supplied) && supplied > 0 && supplied <= 60 ? supplied : 2 ** attempt;
      const directory = process.env['KAPSORA_ACCEPTANCE_OUTPUT'];
      if (directory)
        appendFileSync(
          join(directory, 'transport-retries.jsonl'),
          JSON.stringify({
            at: new Date().toISOString(),
            method,
            path: path.split('?')[0],
            status: response.status(),
            waitSeconds: seconds,
          }) + '\n',
        );
      await delay(seconds * 1000);
      response = await fetch();
    }
    let data: Record<string, unknown> | null = null;
    if (response.status() !== 204) {
      try {
        data = await response.json();
      } catch {
        throw new Error(
          `Non-JSON response: ${method} ${path.split('?')[0]} returned ${response.status()}`,
        );
      }
    }
    const errorCode = data && typeof data.code === 'string' ? data.code : '';
    if (!expected.includes(response.status()) && data && Array.isArray(data.errors)) {
      recordEvidence('last-validation-fields', {
        path: path.split('?')[0],
        status: response.status(),
        code: errorCode,
        errors: data.errors.map((entry: { field?: string; code?: string }) => ({
          field: entry.field,
          code: entry.code,
        })),
      });
    }
    expect(
      expected,
      `${method} ${path.split('?')[0]} returned ${response.status()} ${errorCode}`,
    ).toContain(response.status());
    return {
      data: data as T,
      etag: response.headers()['etag'] ?? '',
      status: response.status(),
      headers: response.headers(),
    };
  }
  async login(username: string, password = process.env['KAPSORA_CHECK_DEMO_PASSWORD']) {
    if (!password) throw new Error('Runtime acceptance password required');
    const login = await this.call<{ csrfToken: string }>('POST', '/api/v1/session/login', {
      username,
      password,
    });
    this.csrf = login.data.csrfToken;
    const tenants = await this.call<{ items: { id: string; code: string }[] }>(
      'GET',
      '/api/v1/tenants',
    );
    const tenant = tenants.data.items.find((item) => item.code === 'DEMO_A');
    if (!tenant) throw new Error('Explicit DEMO_A membership required');
    this.tenant = tenant.id;
    const switched = await this.call<{ csrfToken: string }>(
      'POST',
      '/api/v1/session/switch-tenant',
      { tenantId: this.tenant },
    );
    this.csrf = switched.data.csrfToken || this.csrf;
  }
  async close() {
    try {
      if (this.csrf)
        await this.call('POST', '/api/v1/session/logout', undefined, { expected: 204 });
    } finally {
      await this.context.dispose();
    }
  }
}

export async function signIn(
  page: Page,
  username: string,
  app: App,
  password = process.env['KAPSORA_CHECK_DEMO_PASSWORD'],
) {
  if (!password) throw new Error('Runtime acceptance password required');
  const prefix = app === 'provider' ? '/portal' : app === 'member' ? '/uye' : '';
  await page.goto(origin + '/auth/login?returnTo=' + encodeURIComponent(prefix + '/'));
  await page.getByLabel(/Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill(password);
  for (let attempt = 0; attempt < 5; attempt++) {
    const result = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === '/api/v1/session/login' &&
        response.request().method() === 'POST',
    );
    await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
    const response = await result;
    if (response.status() === 429 && attempt < 4) {
      const seconds = Number(response.headers()['retry-after']);
      if (Number.isFinite(seconds) && seconds > 0 && seconds <= 60) {
        await delay(seconds * 1000);
        continue;
      }
    }
    expect(response.status(), `Browser login for ${username}`).toBe(200);
    break;
  }
  await expect(page).not.toHaveURL(/\/auth\/login(?:\?|$)/, { timeout: 30_000 });
  await expect(page.getByRole('button', { name: 'Giriş yap', exact: true })).toHaveCount(0);
}
