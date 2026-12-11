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

type FieldKey =
  | 'billing.batch_decision_threshold'
  | 'billing.settlement_checker_threshold'
  | 'billing.reimbursement_duplicate_window_days';
type Tuple = {
  fieldKey: FieldKey;
  currencySelector: string | null;
  expectedHeadRevisionId: string;
};
type Activation = {
  activationId: string;
  fieldKey: FieldKey;
  currencySelector: string | null;
  checkedScheduleRevisionId: string;
  createdAt: string;
};
type TenantState = { items: Activation[]; receipts: Map<string, { body: string; result: object }> };
const states = new WeakMap<MockApi, Map<string, TenantState>>();
const base = '*/api/v1/admin/health-finance-policy/finance-activations';
const supportedFields = [
  { fieldKey: 'billing.batch_decision_threshold', currencySelectorRequired: true },
  { fieldKey: 'billing.settlement_checker_threshold', currencySelectorRequired: true },
  { fieldKey: 'billing.reimbursement_duplicate_window_days', currencySelectorRequired: false },
] as const;
const defaults: Record<FieldKey, string> = {
  'billing.batch_decision_threshold': '100000',
  'billing.settlement_checker_threshold': '50000',
  'billing.reimbursement_duplicate_window_days': '180',
};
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
export function resetFinanceActivationMock(api: MockApi) {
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
function valid(body: Tuple) {
  const field = supportedFields.find((item) => item.fieldKey === body.fieldKey);
  return (
    !!field &&
    typeof body.expectedHeadRevisionId === 'string' &&
    (field.currencySelectorRequired
      ? /^[A-Z]{3}$/.test(body.currencySelector ?? '')
      : body.currencySelector === null)
  );
}
async function preview(api: MockApi, tenantId: string, body: Tuple) {
  const head = healthFinancePolicyMockHead(api, tenantId);
  const active = state(api, tenantId).items.some(
    (item) => item.fieldKey === body.fieldKey && item.currencySelector === body.currencySelector,
  );
  const entries =
    head.schedule?.entries.filter(
      (entry) =>
        entry.key === body.fieldKey &&
        (body.currencySelector === null || entry.currency === body.currencySelector),
    ) ?? [];
  const blockers: string[] = [];
  if (!head.headRevisionId || head.headRevisionId !== body.expectedHeadRevisionId)
    blockers.push('head_changed');
  if (active) blockers.push('already_active');
  if (entries.some((entry) => entry.value !== defaults[body.fieldKey]))
    blockers.push('value_mismatch');
  const ready = blockers.length === 0;
  const bytes = new TextEncoder().encode(
    JSON.stringify([
      tenantId,
      [body.fieldKey, body.currencySelector, body.expectedHeadRevisionId],
      head.headRevisionId,
      entries,
      defaults[body.fieldKey],
      'finance-field-parity-v1',
    ]),
  );
  const digest = ready ? await crypto.subtle.digest('SHA-256', bytes) : null;
  const reviewFingerprint = digest
    ? Array.from(new Uint8Array(digest))
        .map((part) => part.toString(16).padStart(2, '0'))
        .join('')
    : null;
  return {
    fieldKey: body.fieldKey,
    currencySelector: body.currencySelector,
    checkedScheduleRevisionId: head.headRevisionId,
    active,
    ready,
    blockers,
    legacyValue: defaults[body.fieldKey],
    legacySource: {
      status: 'absent',
      normalizedValue: defaults[body.fieldKey],
      rowVersion: null,
      createdAt: null,
      updatedAt: null,
    },
    coverageDatePartitions: Math.max(1, entries.length + 1),
    coveragePayerContexts:
      body.fieldKey === 'billing.batch_decision_threshold'
        ? 1 + new Set(entries.map((entry) => entry.payerId).filter(Boolean)).size
        : 1,
    validatorVersion: 'finance-field-parity-v1',
    reviewFingerprint,
  };
}
export function financeActivationHandlers(api: MockApi): HttpHandler[] {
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
      const body = (await request.json()) as Tuple;
      if (!valid(body))
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation tuple');
      return response(await preview(api, g.tenantId, body));
    }),
    http.post(base, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, true);
      if ('error' in g) return g.error;
      const raw = await request.text();
      let body: Tuple & { reviewFingerprint: string; reasonCode: string };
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
        headRevisionId: body.expectedHeadRevisionId,
      };
      s.receipts.set(receiptKey, { body: raw, result });
      return response(result, 201);
    }),
  ];
}
