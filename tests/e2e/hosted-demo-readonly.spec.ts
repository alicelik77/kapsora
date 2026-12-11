import { mkdirSync, writeFileSync } from 'node:fs';
import {
  expect,
  test,
  type Browser,
  type BrowserContext,
  type Page,
  type Response,
  type TestInfo,
} from '@playwright/test';
import {
  classifyBrowserErrors,
  isMissingElectronicNumber,
  type BrowserError,
} from './hosted-error-evidence';
import {
  loadCandidatePreview,
  preservedDocumentHeaders,
  previewDecision,
  type CandidatePreview,
} from './candidate-preview';

// Opt in explicitly. This suite reads only the approved synthetic bioindex.net demo.
const origin = 'https://bioindex.net';
const password = process.env['KAPSORA_CHECK_DEMO_PASSWORD'];
test.skip(
  process.env['KAPSORA_HOSTED_READONLY'] !== '1' || !password,
  'set KAPSORA_HOSTED_READONLY=1 and KAPSORA_CHECK_DEMO_PASSWORD for hosted read-only journeys',
);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });

type App = 'backoffice' | 'portal' | 'uye';
type Observation = { page: string; viewport: number; get200: number; getFailures: string[] };
type PreviewReceipt = {
  version: string;
  manifestSha256: string;
  sourceSha256: string;
  served: Array<{ path: string; sha256: string; count: number }>;
  staticPathCount: number;
  hashMatches: boolean;
  apiOutcomes: Array<{ method: string; path: string; status: number; count: number }>;
  activeApiVersionEvidence: { reference: string; provenance: 'operator-supplied readback' };
};

const uuid = '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}';
const electronicNumberPath = '/api/v1/invoices/:id/electronic-number';
const authWrite = /^\/api\/v1\/session\/(login|switch-tenant|logout)$/;
const requiredGet: Record<string, RegExp> = {
  'admin-programs': /^\/api\/v1\/programs$/,
  'admin-program': new RegExp(`^/api/v1/programs/${uuid}$`, 'i'),
  'admin-plan': new RegExp(`^/api/v1/plans/${uuid}$`, 'i'),
  'admin-contracts': /^\/api\/v1\/contracts$/,
  'admin-contract': new RegExp(`^/api/v1/contracts/${uuid}$`, 'i'),
  'member-home': new RegExp(`^/api/v1/people/${uuid}/entitlements$`, 'i'),
  'member-reimbursements': /^\/api\/v1\/me\/reimbursements$/,
  'member-reimbursement': new RegExp(`^/api/v1/reimbursements/${uuid}$`, 'i'),
  'member-bookings': /^\/api\/v1\/accommodation\/bookings$/,
  'clinical-requests': /^\/api\/v1\/service-requests$/,
  'clinical-request': new RegExp(`^/api/v1/service-requests/${uuid}$`, 'i'),
  'clinical-cases': /^\/api\/v1\/health-cases$/,
  'clinical-case': new RegExp(`^/api/v1/health-cases/${uuid}$`, 'i'),
  'billing-claims': /^\/api\/v1\/claims$/,
  'billing-claim': new RegExp(`^/api/v1/claims/${uuid}$`, 'i'),
  'billing-earnings': new RegExp(`^/api/v1/providers/${uuid}/earnings$`, 'i'),
  'billing-invoices': /^\/api\/v1\/invoices$/,
  'billing-invoice': new RegExp(`^/api/v1/invoices/${uuid}$`, 'i'),
  'billing-batches': /^\/api\/v1\/batches$/,
  'billing-batch': new RegExp(`^/api/v1/batches/${uuid}$`, 'i'),
  'review-worklist': /^\/api\/v1\/work-items$/,
  'review-claims': /^\/api\/v1\/claims$/,
  'review-claim': new RegExp(`^/api/v1/claims/${uuid}$`, 'i'),
  'review-batches': /^\/api\/v1\/batches$/,
  'review-settlements': /^\/api\/v1\/settlements$/,
  'review-reimbursements': /^\/api\/v1\/reimbursements$/,
  'review-reconciliation': /^\/api\/v1\/reconciliation-runs$/,
  'review-exports': /^\/api\/v1\/exports$/,
  'review-batch': new RegExp(`^/api/v1/batches/${uuid}$`, 'i'),
  'preview-settlements': /^\/api\/v1\/settlements$/,
  'preview-reimbursements': /^\/api\/v1\/reimbursements$/,
  'preview-batches': /^\/api\/v1\/batches$/,
};

function safePath(raw: string): string {
  return new URL(raw).pathname.replace(new RegExp(uuid, 'gi'), ':id');
}

function safeConsoleSource(raw: string): string {
  try {
    const url = new URL(raw);
    if (url.origin !== origin) return 'external';
    if (url.pathname.startsWith('/api/v1/')) return safePath(raw);
    if (/^\/assets\/[a-zA-Z0-9._-]+$/.test(url.pathname)) return url.pathname;
    return 'same-origin other';
  } catch {
    return 'unknown';
  }
}

async function electronicNumberProblemCode(response: Response): Promise<string | undefined> {
  if (
    response.request().method() !== 'GET' ||
    response.status() !== 404 ||
    safePath(response.url()) !== electronicNumberPath
  )
    return undefined;
  try {
    const body: unknown = await response.json();
    if (body && typeof body === 'object' && 'code' in body && typeof body.code === 'string')
      return body.code;
  } catch {
    // A malformed problem remains an unexpected 404.
  }
  return undefined;
}

async function guardBusinessWrites(context: BrowserContext, blocked: string[]) {
  context.on('request', (request) => {
    if (new URL(request.url()).origin === origin) return;
    blocked.push('external request');
    void context.close();
  });
  context.on('response', (response) => {
    if (response.status() < 300 || response.status() >= 400) return;
    const location = response.headers()['location'];
    if (!location) return;
    try {
      if (new URL(location, response.url()).origin === origin) return;
    } catch {
      blocked.push('invalid redirect location');
      void context.close();
      return;
    }
    blocked.push('redirect left origin');
    // Playwright does not re-route redirects after route.continue(). Stop the isolated
    // context as soon as the redirect response arrives, before the next hop is followed.
    void context.close();
  });
  await context.route('**/*', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const method = request.method();
    if (url.origin !== origin) {
      blocked.push(`${method} external origin`);
      await route.abort('blockedbyclient');
      return;
    }
    if (
      !['GET', 'HEAD', 'OPTIONS'].includes(method) &&
      !(url.origin === origin && method === 'POST' && authWrite.test(url.pathname))
    ) {
      blocked.push(`${method} ${safePath(request.url())}`);
      await route.abort('blockedbyclient');
      return;
    }
    await route.fallback();
  });
}

async function installCandidatePreview(
  context: BrowserContext,
  candidate: CandidatePreview,
  blocked: string[],
) {
  let active = false;
  const served = new Map<string, number>();
  const apiOutcomes = new Map<string, PreviewReceipt['apiOutcomes'][number]>();
  context.on('response', (response) => {
    if (!active) return;
    const url = new URL(response.url());
    if (url.origin !== origin || !url.pathname.startsWith('/api/v1/')) return;
    const normalized = safePath(response.url());
    const path =
      /^\/api\/v1\/(?:claims|settlements|reimbursements|batches|work-items)(?:\/:id)?$/.test(
        normalized,
      ) ||
      /^\/api\/v1\/providers\/:id\/earnings$/.test(normalized) ||
      /^\/api\/v1\/(?:me|people\/:id)(?:\/entitlements|\/reimbursements)?$/.test(normalized)
        ? normalized
        : 'other-api';
    const method = response.request().method();
    const status = response.status();
    const key = `${method} ${path} ${status}`;
    const existing = apiOutcomes.get(key);
    apiOutcomes.set(key, { method, path, status, count: (existing?.count ?? 0) + 1 });
  });
  // Registered before the business guard. Its allowed requests fall through to this route.
  await context.route('**/*', async (route) => {
    if (!active) return route.continue();
    const request = route.request();
    const decision = previewDecision(candidate, request.url(), request.method(), origin);
    if (decision.kind === 'passthrough') return route.continue();
    if (decision.kind === 'blocked') {
      blocked.push(`${request.method()} preview ${decision.reason}`);
      return route.abort('blockedbyclient');
    }
    if (decision.kind === 'document' && !request.isNavigationRequest()) {
      blocked.push('non-navigation candidate document');
      return route.abort('blockedbyclient');
    }
    if (decision.kind === 'document') {
      const hosted = await route.fetch({ maxRedirects: 0 });
      if (
        hosted.status() !== 200 ||
        new URL(hosted.url()).origin !== origin ||
        !hosted.headers()['content-type']?.toLowerCase().includes('text/html')
      ) {
        blocked.push('candidate document did not have a same-origin hosted HTML baseline');
        return route.abort('blockedbyclient');
      }
      await route.fulfill({
        status: 200,
        headers: preservedDocumentHeaders(hosted.headers()),
        body: decision.file.bytes,
      });
    } else {
      await route.fulfill({
        status: 200,
        headers: { 'content-type': decision.file.contentType, 'cache-control': 'no-store' },
        body: decision.file.bytes,
      });
    }
    served.set(decision.file.path, (served.get(decision.file.path) ?? 0) + 1);
  });
  return {
    activate: () => {
      active = true;
    },
    deactivate: () => {
      active = false;
    },
    receipt: (): PreviewReceipt => ({
      version: candidate.version,
      manifestSha256: candidate.manifestSha256,
      sourceSha256: candidate.sourceSha256,
      served: [...served].map(([path, count]) => ({
        path,
        sha256: [...candidate.documents.values(), ...candidate.files.values()].find(
          (file) => file.path === path,
        )!.sha256,
        count,
      })),
      staticPathCount: [...served.keys()].filter((path) => !path.endsWith('/index.html')).length,
      hashMatches: true,
      apiOutcomes: [...apiOutcomes.values()],
      activeApiVersionEvidence: {
        reference: process.env['KAPSORA_PREVIEW_ACTIVE_API_EVIDENCE']!,
        provenance: 'operator-supplied readback',
      },
    }),
  };
}

async function signIn(page: Page, username: string, app: App) {
  const loginDocument = await page.goto(`${origin}/auth/login`);
  expect(new URL(page.url()).origin, 'login document origin before credentials').toBe(origin);
  expect(loginDocument?.status(), 'hosted login document').toBe(200);
  await page.getByLabel(/^Kullanıcı adı/).fill(username);
  await page.getByLabel(/^Parola/).fill(password!);
  const loginResponse = page.waitForResponse(
    (response) => new URL(response.url()).pathname === '/api/v1/session/login',
  );
  await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
  const response = await loginResponse;
  if (response.status() === 429) {
    const seconds = Number(response.headers()['retry-after']);
    expect(Number.isFinite(seconds) && seconds >= 1 && seconds <= 120).toBe(true);
    await page.waitForTimeout(seconds * 1000);
    await page.getByLabel(/^Parola/).fill(password!);
    const retry = page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/session/login',
    );
    await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
    expect((await retry).status(), `${username} hosted login retry`).toBe(200);
  } else {
    expect(response.status(), `${username} hosted login`).toBe(200);
  }
  await expect(page).toHaveURL(
    app === 'backoffice' ? /^https:\/\/bioindex\.net\/$/ : new RegExp(`/${app}/`),
  );
  const tour = page.getByTestId('onboarding-tour');
  if (
    await tour
      .waitFor({ state: 'visible', timeout: 5_000 })
      .then(() => true)
      .catch(() => false)
  ) {
    await tour.getByRole('button', { name: 'Turu atla', exact: true }).click();
    await expect(tour).toBeHidden();
  }
  return response.status() === 429;
}

async function visit(
  page: Page,
  info: TestInfo,
  path: string,
  label: string,
  observations: Observation[],
) {
  const responses: { path: string; status: number; matched: boolean; problemCode?: string }[] = [];
  const pending: Promise<void>[] = [];
  const listener = (response: Response) => {
    const url = new URL(response.url());
    if (
      url.origin === origin &&
      url.pathname.startsWith('/api/v1/') &&
      response.request().method() === 'GET'
    ) {
      const observed = {
        path: safePath(response.url()),
        status: response.status(),
        matched: requiredGet[label]!.test(url.pathname),
        problemCode: undefined as string | undefined,
      };
      responses.push(observed);
      if (observed.path === electronicNumberPath && observed.status === 404)
        pending.push(
          electronicNumberProblemCode(response).then((code) => {
            observed.problemCode = code;
          }),
        );
    }
  };
  page.on('response', listener);
  try {
    for (const width of [1440, 390]) {
      const start = responses.length;
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      const navigation = await page.goto(`${origin}${path}`, { waitUntil: 'domcontentloaded' });
      expect(navigation?.status(), `${label} document`).toBe(200);
      expect(new URL(page.url()).pathname, `${label} stayed on the requested page`).toBe(
        new URL(`${origin}${path}`).pathname,
      );
      await expect(page.getByRole('main')).toBeVisible();
      await page.waitForLoadState('networkidle', { timeout: 15_000 }).catch(() => undefined);
      await Promise.all(pending);
      const current = responses.slice(start);
      expect(
        current.some((r) => r.matched && r.status === 200),
        `${label} ${width}px required GET`,
      ).toBe(true);
      expect(
        current.filter(
          (r) =>
            r.status >= 400 &&
            !(
              label === 'billing-invoice' &&
              isMissingElectronicNumber({
                kind: 'response',
                method: 'GET',
                path: r.path,
                status: r.status,
                preAuth: false,
                problemCode: r.problemCode,
              })
            ),
        ),
        `${label} ${width}px GET failures`,
      ).toEqual([]);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      expect(overflow, `${label} ${width}px horizontal overflow`).toBeLessThanOrEqual(1);
      await page.screenshot({ path: info.outputPath(`${label}-${width}.png`), fullPage: true });
      observations.push({
        page: safePath(`${origin}${path}`),
        viewport: width,
        get200: current.filter((r) => r.status === 200).length,
        getFailures: current
          .filter((r) => r.status >= 400)
          .map((r) => `${r.path} ${r.status}${r.problemCode ? ` ${r.problemCode}` : ''}`),
      });
    }
  } finally {
    page.off('response', listener);
  }
}

async function hostedLink(page: Page, collection: string): Promise<string> {
  const pattern = new RegExp(`^/(?:portal/|uye/)?${collection}/${uuid}$`, 'i');
  const hrefs = await page
    .locator('main a[href]')
    .evaluateAll((anchors) => anchors.map((a) => (a as HTMLAnchorElement).href));
  const found = hrefs
    .map((href) => new URL(href))
    .find((url) => url.origin === origin && pattern.test(url.pathname));
  expect(found, `hosted ${collection} detail fixture is absent`).toBeDefined();
  return found!.pathname;
}

async function logout(page: Page, app: App) {
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/v1/session/logout' && r.request().method() === 'POST',
  );
  if (app === 'backoffice') {
    await page.getByRole('button', { name: 'Kullanıcı menüsü' }).click();
    await page.getByRole('menuitem', { name: 'Çıkış yap', exact: true }).click();
  } else {
    await page.getByRole('button', { name: 'Çıkış yap', exact: true }).click();
  }
  expect((await response).status(), 'hosted logout').toBe(204);
}

async function journey(
  browser: Browser,
  info: TestInfo,
  username: string,
  app: App,
  steps: (page: Page, observations: Observation[]) => Promise<void>,
  candidate?: CandidatePreview,
) {
  test.setTimeout(240_000);
  const context = await browser.newContext({
    locale: 'tr-TR',
    timezoneId: 'Europe/Istanbul',
    serviceWorkers: 'block',
  });
  const blocked: string[] = [];
  const observations: Observation[] = [];
  const preview = candidate ? await installCandidatePreview(context, candidate, blocked) : null;
  await guardBusinessWrites(context, blocked);
  const page = await context.newPage();
  let authenticated = false;
  page.on('response', (response) => {
    if (new URL(response.url()).pathname === '/api/v1/session/login' && response.status() === 200) {
      authenticated = true;
    }
  });
  const browserErrors: BrowserError[] = [];
  const pendingBrowserProblems: Promise<void>[] = [];
  page.on('console', (entry) => {
    if (entry.type() !== 'error') return;
    const location = entry.location();
    browserErrors.push({
      kind: 'console',
      source: safeConsoleSource(location.url),
      line: location.lineNumber,
      column: location.columnNumber,
      preAuth: !authenticated,
    });
  });
  page.on('pageerror', (error) => browserErrors.push({ kind: 'page', name: error.name }));
  page.on('response', (response) => {
    if (response.status() < 400) return;
    const url = new URL(response.url());
    if (url.origin !== origin) return;
    const observed: BrowserError = {
      kind: 'response',
      method: response.request().method(),
      path: safePath(response.url()),
      status: response.status(),
      preAuth: !authenticated,
    };
    browserErrors.push(observed);
    if (
      observed.path === electronicNumberPath &&
      observed.status === 404 &&
      observed.method === 'GET'
    )
      pendingBrowserProblems.push(
        electronicNumberProblemCode(response).then((code) => {
          observed.problemCode = code;
        }),
      );
  });
  page.setDefaultTimeout(15_000);
  let recoveredLogin429 = false;
  let classification: ReturnType<typeof classifyBrowserErrors>;
  try {
    recoveredLogin429 = await signIn(page, username, app);
    preview?.activate();
    await steps(page, observations);
    if (preview) {
      const served = preview.receipt().served;
      const appPath =
        app === 'backoffice' ? 'backoffice' : app === 'portal' ? 'provider' : 'member';
      expect(served.some((entry) => entry.path === `web/${appPath}/index.html`)).toBe(true);
      expect(
        served.some(
          (entry) => entry.path.startsWith(`web/${appPath}/assets/`) && entry.path.endsWith('.js'),
        ),
      ).toBe(true);
    }
    expect(blocked, `${username} attempted business writes (blocked before sending)`).toEqual([]);
  } finally {
    try {
      preview?.deactivate();
      if (authenticated) await logout(page, app);
    } finally {
      await Promise.all(pendingBrowserProblems);
      classification = classifyBrowserErrors(browserErrors, recoveredLogin429);
      mkdirSync(info.outputDir, { recursive: true });
      writeFileSync(
        info.outputPath('journey.json'),
        JSON.stringify(
          {
            role: username,
            observations,
            blocked,
            browserErrors,
            expectedBrowserErrors: classification.expected,
            unexpectedBrowserErrors: classification.unexpected,
            ...(preview ? { candidateFrontendPreviewAgainstActiveRC2Api: preview.receipt() } : {}),
          },
          null,
          2,
        ),
      );
      await context.close();
    }
  }
  expect(classification.unexpected, `${username} unexpected browser errors`).toEqual([]);
}

test('hosted administrator opens program and plan details', async ({ browser }, info) => {
  await journey(browser, info, 'admin.a', 'backoffice', async (page, seen) => {
    await visit(page, info, '/programs', 'admin-programs', seen);
    await expect(page.getByTestId('program-table')).toBeVisible();
    const program = await hostedLink(page, 'programs');
    await visit(page, info, program, 'admin-program', seen);
    await expect(page.getByTestId('plan-table')).toBeVisible();
    const plan = await hostedLink(page, 'plans');
    await visit(page, info, plan, 'admin-plan', seen);
    await expect(page.getByTestId('version-table')).toBeVisible();
    await visit(page, info, '/contracts', 'admin-contracts', seen);
    await expect(page.getByTestId('contract-table')).toBeVisible();
    const contract = await hostedLink(page, 'contracts');
    await visit(page, info, contract, 'admin-contract', seen);
    await expect(page.getByTestId('contract-version-table')).toBeVisible();
  });
});

test('hosted member opens own benefits, reimbursements and bookings', async ({ browser }, info) => {
  await journey(browser, info, 'member.a', 'uye', async (page, seen) => {
    await visit(page, info, '/uye/', 'member-home', seen);
    await expect(page.getByTestId('remaining-list')).toBeVisible();
    await visit(page, info, '/uye/reimbursements', 'member-reimbursements', seen);
    await expect(page.getByTestId('reimbursement-list')).toBeVisible();
    const reimbursement = await hostedLink(page, 'reimbursements');
    await visit(page, info, reimbursement, 'member-reimbursement', seen);
    await expect(page.getByTestId('reimbursement-status')).toBeVisible();
    await visit(page, info, '/uye/bookings', 'member-bookings', seen);
  });
});

test('hosted clinical provider opens requests and permitted cases', async ({ browser }, info) => {
  await journey(browser, info, 'provider.a', 'portal', async (page, seen) => {
    await visit(page, info, '/portal/requests', 'clinical-requests', seen);
    await expect(page.getByTestId('my-requests-cards')).toBeVisible();
    const request = await hostedLink(page, 'requests');
    await visit(page, info, request, 'clinical-request', seen);
    await expect(page.getByTestId('request-next-action')).toBeVisible();
    await visit(page, info, '/portal/cases', 'clinical-cases', seen);
    await expect(page.getByTestId('case-list-cards')).toBeVisible();
    const clinicalCase = await hostedLink(page, 'cases');
    await visit(page, info, clinicalCase, 'clinical-case', seen);
    await expect(page.getByTestId('case-chapter-navigation')).toBeVisible();
  });
});

test('hosted provider billing opens claim, earnings, invoice and batch', async ({
  browser,
}, info) => {
  await journey(browser, info, 'billing.a', 'portal', async (page, seen) => {
    await visit(page, info, '/portal/claims', 'billing-claims', seen);
    await expect(page.getByTestId('claim-cards')).toBeVisible();
    const claim = await hostedLink(page, 'claims');
    await visit(page, info, claim, 'billing-claim', seen);
    await expect(page.getByTestId('claim-status')).toBeVisible();
    const claimId = claim.split('/').at(-1)!;
    await visit(page, info, `/portal/billing?claimId=${claimId}`, 'billing-earnings', seen);
    await expect(page.getByTestId('selected-claim-period-note')).toBeVisible();
    await expect(page.getByTestId('selected-claim-context')).toBeVisible();
    await visit(page, info, '/portal/billing/invoices', 'billing-invoices', seen);
    await expect(page.getByTestId('invoice-table')).toBeVisible();
    const invoice = await hostedLink(page, 'billing/invoices');
    await visit(page, info, invoice, 'billing-invoice', seen);
    await expect(page.getByTestId('invoice-status')).toBeVisible();
    await expect(page.getByText('Henüz elektronik fatura numarası kaydedilmedi.')).toBeVisible();
    await visit(page, info, '/portal/billing/batches', 'billing-batches', seen);
    await expect(page.getByTestId('batch-table')).toBeVisible();
    const batch = await hostedLink(page, 'billing/batches');
    await visit(page, info, batch, 'billing-batch', seen);
    await expect(page.getByTestId('batch-status')).toBeVisible();
  });
});

test('hosted financial reviewer opens assigned work and financial projection', async ({
  browser,
}, info) => {
  await journey(browser, info, 'financial.reviewer', 'backoffice', async (page, seen) => {
    await visit(page, info, '/worklist?view=mine', 'review-worklist', seen);
    await expect(page.locator('select[name="queueId"]')).toBeVisible();
    await visit(page, info, '/claims', 'review-claims', seen);
    await expect(
      page.getByTestId('claim-table').or(page.getByTestId('claim-cards')).first(),
    ).toBeVisible();
    const claim = await hostedLink(page, 'claims');
    await visit(page, info, claim, 'review-claim', seen);
    await expect(page.getByTestId('claim-lines').first()).toHaveAttribute(
      'data-projection',
      'FINANCIAL',
    );
    await visit(page, info, '/billing/settlements', 'review-settlements', seen);
    await visit(page, info, '/billing/reimbursements', 'review-reimbursements', seen);
    await visit(page, info, '/billing/batches', 'review-batches', seen);
    await expect(page.getByTestId('batch-table')).toBeVisible();
    const batch = await hostedLink(page, 'billing/batches');
    await visit(page, info, batch, 'review-batch', seen);
    await expect(page.getByTestId('batch-totals')).toBeVisible();
    await visit(page, info, '/billing/reconciliation?scope=TENANT', 'review-reconciliation', seen);
    await expect(page.locator('select[name="scope"]')).toHaveValue('TENANT');
    await visit(page, info, '/billing/exports', 'review-exports', seen);
    await expect(page.getByTestId('export-form')).toBeVisible();
  });
});

const previewEnabled = process.env['KAPSORA_HOSTED_CANDIDATE_PREVIEW'] === '1';
function candidateForPreview() {
  const manifest = process.env['KAPSORA_PREVIEW_MANIFEST'];
  const version = process.env['KAPSORA_PREVIEW_VERSION'];
  const activeEvidence = process.env['KAPSORA_PREVIEW_ACTIVE_API_EVIDENCE'];
  if (!manifest || !version || !activeEvidence || !/^[A-Za-z0-9._:-]{1,120}$/.test(activeEvidence))
    throw new Error(
      'candidate preview requires manifest, version and sanitized active API evidence',
    );
  return loadCandidatePreview(manifest, version, process.cwd());
}

test('candidate frontend preview: financial reviewer claim and payer lists against active API', async ({
  browser,
}, info) => {
  test.skip(!previewEnabled, 'candidate preview is opt-in');
  const candidate = candidateForPreview();
  await journey(
    browser,
    info,
    'financial.reviewer',
    'backoffice',
    async (page, seen) => {
      const forbiddenServiceReads: string[] = [];
      page.on('request', (request) => {
        if (
          request.method() === 'GET' &&
          new URL(request.url()).pathname.startsWith('/api/v1/service-definitions/')
        )
          forbiddenServiceReads.push('service definition read');
      });
      await visit(page, info, '/claims', 'review-claims', seen);
      await expect(
        page.getByTestId('claim-table').or(page.getByTestId('claim-cards')).first(),
      ).toBeVisible();
      const claim = await hostedLink(page, 'claims');
      await visit(page, info, claim, 'review-claim', seen);
      await expect(page.getByTestId('claim-lines').first()).toHaveAttribute(
        'data-projection',
        'FINANCIAL',
      );
      await visit(page, info, '/billing/settlements', 'preview-settlements', seen);
      await visit(page, info, '/billing/reimbursements', 'preview-reimbursements', seen);
      await visit(page, info, '/billing/batches', 'preview-batches', seen);
      expect(
        forbiddenServiceReads,
        'financial claim fetched a forbidden catalog definition',
      ).toEqual([]);
    },
    candidate,
  );
});

test('candidate frontend preview: provider earnings against active API', async ({
  browser,
}, info) => {
  test.skip(!previewEnabled, 'candidate preview is opt-in');
  const candidate = candidateForPreview();
  await journey(
    browser,
    info,
    'billing.a',
    'portal',
    async (page, seen) => {
      await visit(page, info, '/portal/claims', 'billing-claims', seen);
      const claim = await hostedLink(page, 'claims');
      await visit(
        page,
        info,
        `/portal/billing?claimId=${claim.split('/').at(-1)!}`,
        'billing-earnings',
        seen,
      );
      await expect(page.getByTestId('selected-claim-context')).toBeVisible();
    },
    candidate,
  );
});

test('candidate frontend preview: member home against active API', async ({ browser }, info) => {
  test.skip(!previewEnabled, 'candidate preview is opt-in');
  const candidate = candidateForPreview();
  await journey(
    browser,
    info,
    'member.a',
    'uye',
    async (page, seen) => {
      await visit(page, info, '/uye/', 'member-home', seen);
      await expect(page.getByTestId('remaining-list')).toBeVisible();
    },
    candidate,
  );
});
