import { HttpResponse, http, type HttpHandler } from 'msw';
import { hasTenantUserPermission } from './admin-handlers';
import { healthFinancePolicyMockHead } from './health-finance-policy-handlers';
import {
  appOfRequest,
  guardTenant,
  hasStepUp,
  problem,
  stepUpRequired,
  wait,
  type MockApi,
} from './handlers';

type Activation = {
  activationId: string;
  fieldKey: string;
  currencySelector: string | null;
  checkedScheduleRevisionId: string;
  createdAt: string;
};
type PreviewBody = {
  fieldKey: string;
  currencySelector: string | null;
  checkingCurrency: string;
  expectedHeadRevisionId: string;
};
type Preview = PreviewBody & {
  ready: boolean;
  blockers: string[];
  checkedScheduleRevisionId: string;
  legacyValue: string | null;
  legacySourceStatus: string;
  legacyRowVersion: number | null;
  legacyCreatedAt: string | null;
  legacyUpdatedAt: string | null;
  coverageDatePartitions: number;
  coveragePayerContexts: number;
  reviewFingerprint: string | null;
};
type TenantState = {
  items: Activation[];
  receipts: Map<string, { body: string; result: object }>;
};
const states = new WeakMap<MockApi, Map<string, TenantState>>();
const base = '*/api/v1/admin/health-finance-policy/invoice-activations';
const supportedFields = [
  {
    fieldKey: 'billing.allocation_tolerance',
    currencySelectorRequired: true,
    checkingCurrencyRequired: true,
  },
  {
    fieldKey: 'billing.invoice_requires_image',
    currencySelectorRequired: false,
    checkingCurrencyRequired: true,
  },
];

function state(api: MockApi, tenantId: string) {
  let tenants = states.get(api);
  if (!tenants) {
    tenants = new Map();
    states.set(api, tenants);
  }
  let value = tenants.get(tenantId);
  if (!value) {
    value = { items: [], receipts: new Map() };
    tenants.set(tenantId, value);
  }
  return value;
}
export function resetInvoiceActivationMock(api: MockApi) {
  states.delete(api);
}
function response(body: object, status = 200, headers: Record<string, string> = {}) {
  return HttpResponse.json(body, { status, headers: { 'Cache-Control': 'no-store', ...headers } });
}
function gate(api: MockApi, request: Request, publish = false) {
  const g = guardTenant(api, request, 'health_finance_policy.read', publish);
  if ('error' in g) return g;
  const tenant = api.world.tenants.find((item) => item.id === g.tenantId)!;
  if (
    (appOfRequest(request) !== null && appOfRequest(request) !== 'backoffice') ||
    (g.session.account.actorType ?? 'HUMAN') !== 'HUMAN' ||
    !hasTenantUserPermission(g.session.account, tenant.code, 'health_finance_policy.read') ||
    (publish &&
      !hasTenantUserPermission(g.session.account, tenant.code, 'health_finance_policy.publish'))
  )
    return { error: problem(api, 403, 'PERMISSION_DENIED', 'Permission denied') };
  if (publish && !hasStepUp(g.session)) return { error: stepUpRequired(api) };
  return g;
}
function valid(body: PreviewBody) {
  const field = supportedFields.find((item) => item.fieldKey === body.fieldKey);
  return (
    !!field &&
    /^[A-Z]{3}$/.test(body.checkingCurrency) &&
    (field.currencySelectorRequired
      ? /^[A-Z]{3}$/.test(body.currencySelector ?? '') &&
        body.currencySelector === body.checkingCurrency
      : body.currencySelector === null) &&
    typeof body.expectedHeadRevisionId === 'string'
  );
}
async function preview(api: MockApi, tenantId: string, body: PreviewBody): Promise<Preview> {
  const head = healthFinancePolicyMockHead(api, tenantId);
  const value = body.fieldKey === 'billing.invoice_requires_image' ? 'true' : '0.01';
  const applicable =
    head.schedule?.entries.filter(
      (entry) =>
        entry.key === body.fieldKey &&
        (entry.currency === null || entry.currency === body.checkingCurrency),
    ) ?? [];
  const blockers: string[] = [];
  if (!head.headRevisionId || head.headRevisionId !== body.expectedHeadRevisionId)
    blockers.push('head_changed');
  if (applicable.some((entry) => entry.value !== value)) blockers.push('value_mismatch');
  const ready = blockers.length === 0;
  const bytes = new TextEncoder().encode(
    JSON.stringify([
      tenantId,
      body.fieldKey,
      body.currencySelector,
      body.checkingCurrency,
      body.expectedHeadRevisionId,
      head.headRevisionId,
      applicable,
    ]),
  );
  const digest = ready ? await crypto.subtle.digest('SHA-256', bytes) : null;
  const fingerprint = digest
    ? Array.from(new Uint8Array(digest))
        .map((part) => part.toString(16).padStart(2, '0'))
        .join('')
    : null;
  return {
    ...body,
    ready,
    blockers,
    checkedScheduleRevisionId: head.headRevisionId ?? '',
    legacyValue: value,
    legacySourceStatus: 'absent',
    legacyCreatedAt: null,
    legacyUpdatedAt: null,
    legacyRowVersion: null,
    coverageDatePartitions: Math.max(1, applicable.length + 1),
    coveragePayerContexts:
      1 + new Set(applicable.map((entry) => entry.payerId).filter(Boolean)).size,
    reviewFingerprint: fingerprint,
  };
}

export function invoiceActivationHandlers(api: MockApi): HttpHandler[] {
  return [
    http.get(base, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      return 'error' in g
        ? g.error
        : response({ items: state(api, g.tenantId).items, supportedFields });
    }),
    http.post(`${base}/preview`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const body = (await request.json()) as PreviewBody;
      if (!valid(body))
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation tuple');
      return response(await preview(api, g.tenantId, body));
    }),
    http.post(base, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, true);
      if ('error' in g) return g.error;
      const raw = await request.text();
      let body: PreviewBody & { reviewFingerprint: string; reasonCode: string };
      try {
        body = JSON.parse(raw);
      } catch {
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation body');
      }
      const key = request.headers.get('Idempotency-Key');
      if (!key) return problem(api, 400, 'IDEMPOTENCY_KEY_REQUIRED', 'Idempotency key required');
      const s = state(api, g.tenantId);
      const receiptKey = `${g.session.account.actorId}:${key}`;
      const saved = s.receipts.get(receiptKey);
      if (saved)
        return saved.body === raw
          ? response(saved.result, 201, { 'Idempotent-Replayed': 'true' })
          : problem(api, 409, 'IDEMPOTENCY_KEY_REUSE', 'Changed command under same key');
      if (
        !valid(body) ||
        !['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'].includes(body.reasonCode)
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation body');
      if (request.headers.get('If-Match') !== `"${body.expectedHeadRevisionId}"`)
        return problem(api, 412, 'ETAG_MISMATCH', 'Published revision changed');
      const readiness = await preview(api, g.tenantId, body);
      if (!readiness.ready || readiness.reviewFingerprint !== body.reviewFingerprint)
        return problem(
          api,
          409,
          'HEALTH_FINANCE_POLICY_ACTIVATION_NOT_READY',
          'Activation readiness changed',
        );
      const schedule = healthFinancePolicyMockHead(api, g.tenantId).schedule;
      if (
        schedule &&
        (schedule.authorId === g.session.account.actorId ||
          schedule.entries.some((entry) => entry.authorId === g.session.account.actorId))
      )
        return problem(api, 403, 'MAKER_CHECKER_SAME_ACTOR', 'Maker and checker must differ');
      if (
        s.items.some(
          (item) =>
            item.fieldKey === body.fieldKey && item.currencySelector === body.currencySelector,
        )
      )
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_ACTIVATION_EXISTS', 'Already active');
      const item: Activation = {
        activationId: api.world.nextId(),
        fieldKey: body.fieldKey,
        currencySelector: body.currencySelector,
        checkedScheduleRevisionId: body.expectedHeadRevisionId,
        createdAt: new Date().toISOString(),
      };
      s.items.push(item);
      const result = {
        activationId: item.activationId,
        contentVersionId: null,
        scheduleRevisionId: null,
        headRevisionId: body.expectedHeadRevisionId,
      };
      s.receipts.set(receiptKey, { body: raw, result });
      return response(result, 201);
    }),
  ];
}
