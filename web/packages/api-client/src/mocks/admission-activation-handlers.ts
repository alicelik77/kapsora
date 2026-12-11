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
  checkedScheduleRevisionId: string;
  tenantZone: string;
  dateBasis: 'tenant_calendar_day';
  dateTransitionAck: 'utc_to_tenant_calendar_day_v1';
  createdAt: string;
};
type TenantState = {
  activation: Activation | null;
  zone: string;
  receipts: Map<string, { raw: string; result: object }>;
};
const states = new WeakMap<MockApi, Map<string, TenantState>>();
const base = '*/api/v1/admin/health-finance-policy/admission-activation';
const keys = ['health.inpatient.backdate_days', 'health.inpatient.future_days'] as const;
const defaults = [3, 30] as const;

function state(api: MockApi, tenantId: string) {
  let tenants = states.get(api);
  if (!tenants) {
    tenants = new Map();
    states.set(api, tenants);
  }
  let value = tenants.get(tenantId);
  if (!value) {
    value = { activation: null, zone: 'UTC', receipts: new Map() };
    tenants.set(tenantId, value);
  }
  return value;
}
export function resetAdmissionActivationMock(api: MockApi) {
  states.delete(api);
}
export function admissionActivationMockState(api: MockApi, tenantId: string) {
  return state(api, tenantId).activation;
}
export function admissionActivationMockZone(api: MockApi, tenantId: string) {
  return state(api, tenantId).zone;
}
export function setAdmissionActivationMockZone(api: MockApi, tenantId: string, zone: string) {
  state(api, tenantId).zone = zone;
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
function validZone(zone: string) {
  try {
    new Intl.DateTimeFormat('en', { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}
async function preview(api: MockApi, tenantId: string, expectedHeadRevisionId: string) {
  const head = healthFinancePolicyMockHead(api, tenantId);
  const zone = state(api, tenantId).zone;
  const entries =
    head.schedule?.entries.filter((entry) => keys.some((key) => key === entry.key)) ?? [];
  const dates = [
    ...new Set([
      '0001-01-01',
      ...entries.flatMap((entry) =>
        [entry.effectiveFrom, entry.effectiveTo].filter((date): date is string => !!date),
      ),
    ]),
  ].sort();
  const blockers: string[] = [];
  if (!head.headRevisionId || head.headRevisionId !== expectedHeadRevisionId)
    blockers.push('head_changed');
  if (entries.some((entry) => entry.scope === 'payer'))
    blockers.push('payer_admission_requires_separate_activation');
  if (!validZone(zone)) blockers.push('zone_invalid');
  if (dates.length > 2048) blockers.push('coverage_too_complex');
  if (
    head.schedule &&
    entries.some(
      (entry) =>
        entry.scope !== 'tenant' ||
        entry.currency !== null ||
        (entry.effectiveTo !== null && entry.effectiveTo <= entry.effectiveFrom),
    )
  )
    blockers.push('schedule_invalid');
  for (const date of dates)
    for (let i = 0; i < keys.length; i += 1) {
      const matching = entries.filter(
        (entry) =>
          entry.key === keys[i] &&
          entry.effectiveFrom <= date &&
          (!entry.effectiveTo || date < entry.effectiveTo),
      );
      if (matching.length > 1) blockers.push('schedule_invalid');
      const value = matching[0] ? Number(matching[0].value) : defaults[i];
      if (value !== defaults[i]) blockers.push('value_mismatch');
    }
  const uniqueBlockers = [...new Set(blockers)];
  const ready = uniqueBlockers.length === 0;
  const source = (value: number) => ({
    status: 'absent',
    normalizedValue: String(value),
    rowVersion: null,
    createdAt: null,
    updatedAt: null,
  });
  const bytes = new TextEncoder().encode(
    JSON.stringify([
      tenantId,
      expectedHeadRevisionId,
      head.headRevisionId,
      zone,
      entries,
      defaults,
    ]),
  );
  const digest = ready ? await crypto.subtle.digest('SHA-256', bytes) : null;
  const reviewFingerprint = digest
    ? Array.from(new Uint8Array(digest))
        .map((part) => part.toString(16).padStart(2, '0'))
        .join('')
    : null;
  return {
    ready,
    blockers: uniqueBlockers,
    checkedScheduleRevisionId: head.headRevisionId ?? '',
    legacyDateBasis: 'utc_calendar_day' as const,
    dateBasis: 'tenant_calendar_day' as const,
    tenantZone: zone,
    outcomeParityProven: false as const,
    numericParityProven: ready,
    backdateSource: source(defaults[0]),
    futureSource: source(defaults[1]),
    legacyBackdateDays: defaults[0],
    legacyFutureDays: defaults[1],
    coverageDatePartitions: dates.length,
    reviewFingerprint,
  };
}

export function admissionActivationHandlers(api: MockApi): HttpHandler[] {
  return [
    http.get(base, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      return 'error' in g
        ? g.error
        : response({
            active: !!state(api, g.tenantId).activation,
            activation: state(api, g.tenantId).activation,
          });
    }),
    http.post(`${base}/preview`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const body = (await request.json()) as { expectedHeadRevisionId?: unknown };
      if (typeof body.expectedHeadRevisionId !== 'string')
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid preview body');
      return response(await preview(api, g.tenantId, body.expectedHeadRevisionId));
    }),
    http.post(base, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, true);
      if ('error' in g) return g.error;
      const raw = await request.text();
      let body: Record<string, unknown>;
      try {
        body = JSON.parse(raw);
      } catch {
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation body');
      }
      const commandKey = request.headers.get('Idempotency-Key');
      if (!commandKey)
        return problem(api, 400, 'IDEMPOTENCY_KEY_REQUIRED', 'Idempotency key required');
      const s = state(api, g.tenantId);
      const receiptKey = `${g.session.account.actorId}:${commandKey}`;
      const saved = s.receipts.get(receiptKey);
      if (saved)
        return saved.raw === raw
          ? response(saved.result, 201, { 'Idempotent-Replayed': 'true' })
          : problem(api, 409, 'IDEMPOTENCY_KEY_REUSE', 'Changed command under same key');
      if (
        typeof body.expectedHeadRevisionId !== 'string' ||
        typeof body.reviewFingerprint !== 'string' ||
        typeof body.tenantZone !== 'string' ||
        body.dateBasis !== 'tenant_calendar_day' ||
        body.dateTransitionAck !== 'utc_to_tenant_calendar_day_v1' ||
        !['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'].includes(String(body.reasonCode))
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation body');
      if (request.headers.get('If-Match') !== `"${body.expectedHeadRevisionId}"`)
        return problem(api, 412, 'ETAG_MISMATCH', 'Published revision changed');
      const readiness = await preview(api, g.tenantId, body.expectedHeadRevisionId);
      if (
        !readiness.ready ||
        readiness.reviewFingerprint !== body.reviewFingerprint ||
        readiness.tenantZone !== body.tenantZone
      )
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
      if (s.activation)
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_ACTIVATION_EXISTS', 'Already active');
      s.activation = {
        activationId: api.world.nextId(),
        checkedScheduleRevisionId: body.expectedHeadRevisionId,
        tenantZone: body.tenantZone,
        dateBasis: 'tenant_calendar_day',
        dateTransitionAck: 'utc_to_tenant_calendar_day_v1',
        createdAt: new Date().toISOString(),
      };
      const result = {
        activationId: s.activation.activationId,
        headRevisionId: body.expectedHeadRevisionId,
      };
      s.receipts.set(receiptKey, { raw, result });
      return response(result, 201);
    }),
  ];
}
