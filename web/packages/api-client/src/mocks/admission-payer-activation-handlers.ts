import { HttpResponse, http, type HttpHandler } from 'msw';
import { hasTenantUserPermission } from './admin-handlers';
import {
  admissionActivationMockState,
  admissionActivationMockZone,
} from './admission-activation-handlers';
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
  baseActivationId: string;
  checkedScheduleRevisionId: string;
  tenantZone: string;
  contextVersion: 'admission-payer-context-v1';
  createdAt: string;
};
type TenantState = {
  activation: Activation | null;
  receipts: Map<string, { raw: string; result: object }>;
};
const states = new WeakMap<MockApi, Map<string, TenantState>>();
const base = '*/api/v1/admin/health-finance-policy/admission-payer-activation';
const admissionKeys = ['health.inpatient.backdate_days', 'health.inpatient.future_days'];

function state(api: MockApi, tenantId: string) {
  let tenants = states.get(api);
  if (!tenants) {
    tenants = new Map();
    states.set(api, tenants);
  }
  let value = tenants.get(tenantId);
  if (!value) {
    value = { activation: null, receipts: new Map() };
    tenants.set(tenantId, value);
  }
  return value;
}
export function resetAdmissionPayerActivationMock(api: MockApi) {
  states.delete(api);
}
export function admissionPayerActivationMockActive(api: MockApi, tenantId: string) {
  return !!state(api, tenantId).activation;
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
async function preview(api: MockApi, tenantId: string, expectedHeadRevisionId: string) {
  const head = healthFinancePolicyMockHead(api, tenantId);
  const baseActivation = admissionActivationMockState(api, tenantId);
  const current = state(api, tenantId).activation;
  const entries = head.schedule?.entries.filter((entry) => admissionKeys.includes(entry.key)) ?? [];
  const dates = [
    ...new Set([
      '0001-01-01',
      ...entries.flatMap((entry) =>
        [entry.effectiveFrom, entry.effectiveTo].filter((date): date is string => !!date),
      ),
    ]),
  ].sort();
  const payers = api.world.relationships.filter(
    (rel) =>
      rel.tenantId === tenantId &&
      rel.relationshipRole === 'PAYER' &&
      rel.relationshipStatus === 'ACTIVE',
  );
  const namedPayers = [
    ...new Set(entries.filter((entry) => entry.scope === 'payer').map((entry) => entry.payerId)),
  ];
  const blockers: string[] = [];
  if (!baseActivation) blockers.push('base_admission_inactive');
  if (
    baseActivation &&
    (!baseActivation.tenantZone || baseActivation.dateBasis !== 'tenant_calendar_day')
  )
    blockers.push('base_admission_invalid');
  if (baseActivation && baseActivation.tenantZone !== admissionActivationMockZone(api, tenantId))
    blockers.push('zone_changed');
  if (!head.headRevisionId || head.headRevisionId !== expectedHeadRevisionId)
    blockers.push('schedule_invalid');
  if (dates.length > 2001 || namedPayers.length + 1 > 1001) blockers.push('coverage_too_complex');
  if (entries.some((entry) => entry.scope !== 'payer' && entry.scope !== 'tenant'))
    blockers.push('schedule_invalid');
  if (
    entries.some(
      (entry) => entry.scope === 'payer' && !payers.some((payer) => payer.id === entry.payerId),
    )
  )
    blockers.push('payer_invalid');
  if (current) blockers.push('already_active');
  const uniqueBlockers = [...new Set(blockers)];
  const ready = uniqueBlockers.length === 0;
  const bytes = new TextEncoder().encode(
    JSON.stringify([
      tenantId,
      expectedHeadRevisionId,
      head.headRevisionId,
      baseActivation?.activationId,
      baseActivation?.tenantZone,
      entries,
      payers.map((payer) => payer.id),
    ]),
  );
  const digest = ready ? await crypto.subtle.digest('SHA-256', bytes) : null;
  return {
    ready,
    blockers: uniqueBlockers,
    checkedScheduleRevisionId: head.headRevisionId,
    baseActivationId: baseActivation?.activationId ?? null,
    tenantZone: baseActivation?.tenantZone ?? null,
    contextVersion: 'admission-payer-context-v1' as const,
    outcomeParityProven: false as const,
    lineageValidation: 'per_case_at_command' as const,
    errorOrderChange: 'payer_context_before_window_decision' as const,
    coverageDatePartitions: dates.length,
    coveragePayerContexts: namedPayers.length + 1,
    reviewFingerprint: digest
      ? Array.from(new Uint8Array(digest))
          .map((part) => part.toString(16).padStart(2, '0'))
          .join('')
      : null,
  };
}

export function admissionPayerActivationHandlers(api: MockApi): HttpHandler[] {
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
        body.contextVersion !== 'admission-payer-context-v1' ||
        !['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'].includes(String(body.reasonCode))
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Invalid activation body');
      if (request.headers.get('If-Match') !== `"${body.expectedHeadRevisionId}"`)
        return problem(api, 412, 'ETAG_MISMATCH', 'Published revision changed');
      const readiness = await preview(api, g.tenantId, body.expectedHeadRevisionId);
      if (s.activation)
        return problem(api, 409, 'ADMISSION_PAYER_ALREADY_ACTIVE', 'Already active');
      if (!readiness.ready)
        return problem(api, 409, 'ADMISSION_PAYER_ACTIVATION_BLOCKED', 'Activation not ready');
      if (
        readiness.reviewFingerprint !== body.reviewFingerprint ||
        readiness.tenantZone !== body.tenantZone
      )
        return problem(api, 412, 'ADMISSION_PAYER_REVIEW_STALE', 'Review changed');
      const schedule = healthFinancePolicyMockHead(api, g.tenantId).schedule;
      if (
        schedule &&
        (schedule.authorId === g.session.account.actorId ||
          schedule.entries.some((entry) => entry.authorId === g.session.account.actorId))
      )
        return problem(api, 409, 'POLICY_MAKER_CHECKER_CONFLICT', 'Separate checker required');
      s.activation = {
        activationId: api.world.nextId(),
        baseActivationId: readiness.baseActivationId!,
        checkedScheduleRevisionId: body.expectedHeadRevisionId,
        tenantZone: readiness.tenantZone!,
        contextVersion: 'admission-payer-context-v1',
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
