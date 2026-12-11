import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';

const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
const enabled = process.env['E2E_HOSTED_ROLE_ACCEPTANCE'] === '1';
test.skip(!enabled || origin !== 'https://bioindex.net', 'designated hosted role cohort only');

interface RoleActor {
  roleCode: string;
  username: string;
  actorId: string;
  scopeType: string;
  scopeId?: string;
}
interface Manifest {
  runId: string;
  tenantId: string;
  memberPersonId: string;
  actors: RoleActor[];
}

const manifest = enabled
  ? (JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as Manifest)
  : null;

const cases = [
  {
    role: 'TENANT_ADMIN',
    app: 'backoffice',
    allowed: 'identity.user.manage',
    denied: 'health.case.read',
    positive: '/api/v1/admin/users/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'PROGRAM_MANAGER',
    app: 'backoffice',
    allowed: 'member.read',
    denied: 'contract.read',
    positive: '/api/v1/people/',
    negative: '/api/v1/contracts/',
  },
  {
    role: 'PLAN_PUBLISHER',
    app: 'backoffice',
    allowed: 'program.read',
    denied: 'catalog.read',
    positive: '/api/v1/programs/',
    negative: '/api/v1/service-definitions/',
  },
  {
    role: 'CONTRACT_MANAGER',
    app: 'backoffice',
    allowed: 'contract.read',
    denied: 'rule.read',
    positive: '/api/v1/contracts/',
    negative: '/api/v1/rule-sets/',
  },
  {
    role: 'CONTRACT_PUBLISHER',
    app: 'backoffice',
    allowed: 'contract.read',
    denied: 'provider.read',
    positive: '/api/v1/contracts/',
    negative: '/api/v1/providers/',
  },
  {
    role: 'RULE_AUTHOR',
    app: 'backoffice',
    allowed: 'rule.read',
    denied: 'contract.read',
    positive: '/api/v1/rule-sets/',
    negative: '/api/v1/contracts/',
  },
  {
    role: 'RULE_APPROVER',
    app: 'backoffice',
    allowed: 'rule.read',
    denied: 'program.read',
    positive: '/api/v1/rule-sets/',
    negative: '/api/v1/programs/',
  },
  {
    role: 'MEDICAL_REVIEWER',
    app: 'backoffice',
    allowed: 'health.case.read',
    denied: 'settlement.read',
    positive: '/api/v1/health-cases/',
    negative: '/api/v1/settlements/',
  },
  {
    role: 'FINANCIAL_REVIEWER',
    app: 'backoffice',
    allowed: 'claim.read',
    denied: 'health.case.read',
    positive: '/api/v1/claims/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'PAYER_APPROVER',
    app: 'backoffice',
    allowed: 'settlement.read',
    denied: 'health.case.read',
    positive: '/api/v1/settlements/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'AUDITOR',
    app: 'backoffice',
    allowed: 'report.read',
    denied: 'member.read',
    positive: '/api/v1/exports/',
    negative: '/api/v1/people/',
  },
  {
    role: 'PROVIDER_ADMIN',
    app: 'provider',
    allowed: 'provider.read',
    denied: 'health.case.read',
    positive: '/api/v1/providers/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'PROVIDER_STAFF',
    app: 'provider',
    allowed: 'catalog.read',
    denied: 'invoice.read',
    positive: '/api/v1/service-definitions/',
    negative: '/api/v1/invoices/',
  },
  {
    role: 'PROVIDER_BILLING',
    app: 'provider',
    allowed: 'claim.read',
    denied: 'health.case.read',
    positive: '/api/v1/claims/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'PROVIDER_RESERVATION',
    app: 'provider',
    allowed: 'accommodation.property.read',
    denied: 'health.case.read',
    positive: '/api/v1/accommodation/properties/',
    negative: '/api/v1/health-cases/',
  },
  {
    role: 'SPONSOR_HR',
    app: 'backoffice',
    allowed: 'member.read',
    denied: 'document.read',
    positive: '/api/v1/people/',
    negative: '/api/v1/documents/',
  },
  {
    role: 'MEMBER',
    app: 'member',
    allowed: 'entitlement.read',
    denied: 'member.read',
    positive: '/api/v1/me/person',
    negative: '/api/v1/people/',
  },
] as const;

test('fixture contains exactly the canonical 17 separate accounts', () => {
  expect(manifest?.runId).toMatch(/^ACCEPT_20261110_.*_ROLES$/);
  expect(manifest?.actors).toHaveLength(17);
  expect(new Set(manifest?.actors.map((actor) => actor.actorId)).size).toBe(17);
  expect(new Set(manifest?.actors.map((actor) => actor.roleCode))).toEqual(
    new Set(cases.map((row) => row.role)),
  );
});

for (const row of cases) {
  test(`${row.role}: browser login and actual allowed/refused reads`, async ({ page, baseURL }) => {
    test.setTimeout(120_000);
    expect(new URL(baseURL!).origin).toBe(origin);
    const actor = manifest!.actors.find((item) => item.roleCode === row.role)!;
    const password = process.env['KAPSORA_CHECK_DEMO_PASSWORD'];
    expect(password).toBeTruthy();
    await page.goto('/auth/login');
    await page.getByLabel(/Kullanıcı adı/).fill(actor.username);
    await page.getByLabel(/^Parola/).fill(password!);
    for (let attempt = 0; ; attempt++) {
      const responsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === 'POST' &&
          new URL(response.url()).pathname === '/api/v1/session/login',
      );
      await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
      const response = await responsePromise;
      if (response.status() !== 429 || attempt === 5) {
        expect(response.status(), `${row.role} login`).toBe(200);
        break;
      }
      const seconds = Number(response.headers()['retry-after']);
      expect(Number.isFinite(seconds) && seconds > 0 && seconds <= 30).toBe(true);
      await page.waitForTimeout(seconds * 1000);
    }
    const prefix = row.app === 'member' ? '/uye/' : row.app === 'provider' ? '/portal/' : '/';
    await expect(page).toHaveURL(
      (url) => url.pathname.startsWith(prefix) && !url.pathname.startsWith('/auth/'),
    );
    await expect
      .poll(async () =>
        page.evaluate(async () => {
          const response = await fetch('/api/v1/session', { credentials: 'include' });
          const session = (await response.json()) as { activeTenantId: string | null };
          return session.activeTenantId;
        }),
      )
      .toBe(manifest!.tenantId);
    const observed = await page.evaluate(
      async ({ tenantId, app, positive, negative }) => {
        const headers = { 'X-Tenant-ID': tenantId, 'X-Kapsora-App': app };
        const me = await fetch('/api/v1/me', {
          credentials: 'include',
          headers: { 'X-Kapsora-App': app },
        });
        const body = (await me.json()) as {
          actorId: string;
          tenants: Array<{
            tenant: { id: string };
            permissions: string[];
            apps: string[];
            personId: string | null;
          }>;
        };
        const allowed = await fetch(positive, { credentials: 'include', headers });
        const allowedCode = allowed.ok
          ? ''
          : (((await allowed.json()) as { code?: string }).code ?? '');
        const denied = await fetch(negative, { credentials: 'include', headers });
        const deniedCode = denied.ok
          ? ''
          : (((await denied.json()) as { code?: string }).code ?? '');
        return {
          meStatus: me.status,
          body,
          allowedStatus: allowed.status,
          allowedCode,
          deniedStatus: denied.status,
          deniedCode,
        };
      },
      {
        tenantId: manifest!.tenantId,
        app: row.app,
        positive: row.positive,
        negative: row.negative,
      },
    );
    expect(observed.meStatus).toBe(200);
    expect(observed.body.actorId).toBe(actor.actorId);
    const context = observed.body.tenants.find((entry) => entry.tenant.id === manifest!.tenantId);
    expect(context).toBeDefined();
    expect(context!.apps).toEqual([row.app]);
    expect(context!.permissions).toContain(row.allowed);
    expect(context!.permissions).not.toContain(row.denied);
    if (row.role === 'MEMBER') expect(context!.personId).toBe(manifest!.memberPersonId);
    else expect(context!.personId).toBeNull();
    expect(observed.allowedStatus, `${row.role} ${row.positive} ${observed.allowedCode}`).toBe(200);
    expect(observed.deniedStatus, `${row.role} ${row.negative} ${observed.deniedCode}`).toBe(403);
  });
}
