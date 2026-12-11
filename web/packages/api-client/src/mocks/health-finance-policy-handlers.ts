import { HttpResponse, http, type HttpHandler } from 'msw';
import { hasTenantUserPermission } from './admin-handlers';
import { sourceCoverage, sourceEvidenceOf } from './source-evidence';
import { admissionPayerActivationMockActive } from './admission-payer-activation-handlers';
import type { PolicySourceCoverage, PolicySourceEvidence } from '../health-finance-policy';
import {
  appOfRequest,
  guardTenant,
  hasStepUp,
  problem,
  stepUpRequired,
  wait,
  type MockApi,
} from './handlers';

type Content = {
  contentVersionId: string;
  key: string;
  kind: string;
  scope: string;
  payerId: string | null;
  currency: string | null;
  value: string;
  authorId: string;
  sourceEvidence: PolicySourceEvidence[];
  sourceCoverage: PolicySourceCoverage;
};
type Interval = Content & { effectiveFrom: string; effectiveTo: string | null };
type Schedule = {
  scheduleRevisionId: string;
  expectedHeadId: string | null;
  headRevisionId: string | null;
  authorId: string;
  published: boolean;
  entries: Interval[];
  createdAt: string;
};
type TenantState = {
  head: string | null;
  batchCountActivation: {
    activationId: string;
    checkedScheduleRevisionId: string;
    createdAt: string;
  } | null;
  contents: Content[];
  schedules: Schedule[];
  receipts: Map<string, { fingerprint: string; result: object; status: number }>;
};
const states = new WeakMap<MockApi, Map<string, TenantState>>();
export function batchCountMockEpoch(api: MockApi, tenantId: string) {
  const value = state(api, tenantId);
  return { scheduleId: value.head, activationId: value.batchCountActivation?.activationId ?? null };
}
const base = '*/api/v1/admin/health-finance-policy';
const payerAdmission = (row: { key: string; scope: string }) =>
  row.scope === 'payer' &&
  (row.key === 'health.inpatient.backdate_days' || row.key === 'health.inpatient.future_days');
const fields = [
  [
    'health.inpatient.backdate_days',
    'integer',
    ['payer', 'tenant'],
    'admission',
    'admission_date',
    '',
    '3',
    '0',
    '3650',
  ],
  [
    'health.inpatient.future_days',
    'integer',
    ['payer', 'tenant'],
    'admission',
    'admission_date',
    '',
    '30',
    '0',
    '3650',
  ],
  [
    'billing.allocation_tolerance',
    'money',
    ['payer', 'tenant'],
    'invoice',
    'invoice_date',
    'invoice_currency',
    '0.01',
    '0',
    '1000',
  ],
  [
    'billing.invoice_requires_image',
    'boolean',
    ['payer', 'tenant'],
    'invoice',
    'invoice_date',
    '',
    'true',
    '',
    '',
  ],
  [
    'billing.batch_min_invoices',
    'integer',
    ['payer', 'tenant'],
    'batch',
    'batch_period_start',
    '',
    '1',
    '1',
    '5000',
  ],
  [
    'billing.batch_max_invoices',
    'integer',
    ['payer', 'tenant'],
    'batch',
    'batch_period_start',
    '',
    '500',
    '1',
    '5000',
  ],
  [
    'billing.batch_decision_threshold',
    'money',
    ['payer', 'tenant'],
    'batch',
    'command_local_date',
    'batch_currency',
    '100000',
    '0',
    '100000000000',
  ],
  [
    'billing.settlement_checker_threshold',
    'money',
    ['tenant'],
    'settlement',
    'command_local_date',
    'settlement_currency',
    '50000',
    '0',
    '100000000000',
  ],
  [
    'billing.reimbursement_duplicate_window_days',
    'integer',
    ['tenant'],
    'reimbursement',
    'command_local_date',
    '',
    '180',
    '1',
    '1825',
  ],
].map(
  ([key, kind, scopes, consumer, dateBasis, currencyBasis, defaultValue, minimum, maximum]) => ({
    key,
    kind,
    scopes,
    consumer,
    dateBasis,
    currencyBasis,
    defaultValue,
    minimum,
    maximum,
  }),
);

function state(api: MockApi, tenantId: string): TenantState {
  let tenants = states.get(api);
  if (!tenants) {
    tenants = new Map();
    states.set(api, tenants);
  }
  let value = tenants.get(tenantId);
  if (!value) {
    value = {
      head: null,
      batchCountActivation: null,
      contents: [],
      schedules: [],
      receipts: new Map(),
    };
    tenants.set(tenantId, value);
  }
  return value;
}
export function resetHealthFinancePolicyMock(api: MockApi) {
  states.delete(api);
}
export function healthFinancePolicyMockHead(api: MockApi, tenantId: string) {
  const s = state(api, tenantId);
  return {
    headRevisionId: s.head,
    schedule: s.schedules.find((item) => item.scheduleRevisionId === s.head) ?? null,
  };
}
function etag(head: string | null) {
  return `"${head ?? 'none'}"`;
}
function response(body: object, status = 200, headers: Record<string, string> = {}) {
  return HttpResponse.json(body, { status, headers: { 'Cache-Control': 'no-store', ...headers } });
}
function gate(
  api: MockApi,
  request: Request,
  permission = 'health_finance_policy.read',
  mutation = false,
) {
  const guarded = guardTenant(api, request, 'health_finance_policy.read', mutation);
  if ('error' in guarded) return guarded;
  const tenant = api.world.tenants.find((item) => item.id === guarded.tenantId)!;
  if (
    (appOfRequest(request) !== null && appOfRequest(request) !== 'backoffice') ||
    (guarded.session.account.actorType ?? 'HUMAN') !== 'HUMAN' ||
    !hasTenantUserPermission(guarded.session.account, tenant.code, 'health_finance_policy.read') ||
    !hasTenantUserPermission(guarded.session.account, tenant.code, permission)
  )
    return { error: problem(api, 403, 'PERMISSION_DENIED', 'Bu işlem için yetkiniz yok') };
  if (mutation && !hasStepUp(guarded.session)) return { error: stepUpRequired(api) };
  return guarded;
}
function page<T>(items: T[], request: Request, id: (item: T) => string) {
  const url = new URL(request.url);
  const rawLimit = url.searchParams.get('limit');
  const limit = rawLimit === null ? 50 : Number(rawLimit);
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) return null;
  const cursor = url.searchParams.get('cursor');
  const sorted = [...items]
    .sort((a, b) => id(b).localeCompare(id(a)))
    .filter((item) => !cursor || id(item) < cursor);
  return {
    items: sorted.slice(0, limit),
    nextCursor: sorted.length > limit ? id(sorted[limit - 1]!) : null,
  };
}
function id(api: MockApi) {
  return api.world.nextId();
}
function reason(body: Record<string, unknown>) {
  return body.reasonCode === 'OPERATING_REQUIREMENT' || body.reasonCode === 'CORRECT_CONFIGURATION';
}
function validValue(field: (typeof fields)[number], raw: string, currency: unknown) {
  if (field.kind === 'boolean') return (raw === 'true' || raw === 'false') && currency === null;
  if (field.kind === 'integer')
    return (
      /^\d+$/.test(raw) &&
      Number.isSafeInteger(Number(raw)) &&
      Number(raw) >= Number(field.minimum) &&
      Number(raw) <= Number(field.maximum) &&
      currency === null
    );
  if (
    field.kind !== 'money' ||
    !/^[A-Z]{3}$/.test(String(currency)) ||
    !/^(?:0|[1-9]\d*)(?:\.\d{1,6})?$/.test(raw)
  )
    return false;
  const scaled = (text: string) => {
    const [whole, fraction = ''] = text.split('.');
    return BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
  };
  return (
    scaled(raw) >= scaled(String(field.minimum)) && scaled(raw) <= scaled(String(field.maximum))
  );
}
function validSchedule(entries: Interval[]) {
  for (const entry of entries) {
    if (entry.effectiveTo !== null && entry.effectiveTo <= entry.effectiveFrom) return false;
  }
  for (let i = 0; i < entries.length; i += 1)
    for (let j = i + 1; j < entries.length; j += 1) {
      const a = entries[i]!,
        b = entries[j]!;
      if (
        a.key === b.key &&
        a.scope === b.scope &&
        a.payerId === b.payerId &&
        a.currency === b.currency &&
        a.effectiveFrom < (b.effectiveTo ?? '9999-12-31') &&
        b.effectiveFrom < (a.effectiveTo ?? '9999-12-31')
      )
        return false;
    }
  // Compare inherited batch bounds at every interval boundary and each payer scope.
  const boundaries = [
    ...new Set(
      entries.flatMap((entry) =>
        [entry.effectiveFrom, entry.effectiveTo].filter((date): date is string => !!date),
      ),
    ),
  ];
  const payers = [
    null,
    ...new Set(entries.map((entry) => entry.payerId).filter((payer): payer is string => !!payer)),
  ];
  for (const date of boundaries)
    for (const payer of payers) {
      const value = (key: string, fallback: number) => {
        const active = entries.filter(
          (entry) =>
            entry.key === key &&
            entry.effectiveFrom <= date &&
            (!entry.effectiveTo || date < entry.effectiveTo),
        );
        const chosen =
          active.find((entry) => payer && entry.payerId === payer) ??
          active.find((entry) => entry.scope === 'tenant');
        return chosen ? Number(chosen.value) : fallback;
      };
      if (value('billing.batch_min_invoices', 1) > value('billing.batch_max_invoices', 500))
        return false;
    }
  return true;
}
function key(request: Request) {
  const raw = request.headers.get('Idempotency-Key');
  return raw && raw.length >= 16 && raw.length <= 128 && raw.trim() === raw ? raw : null;
}
function ifMatch(request: Request) {
  const raw = request.headers.get('If-Match');
  return raw && /^"(?:none|[0-9a-f-]{36})"$/i.test(raw) ? raw : null;
}
function receipt(
  api: MockApi,
  tenantId: string,
  actorId: string,
  operation: string,
  request: Request,
  fingerprint: string,
) {
  const token = key(request);
  if (!token)
    return { error: problem(api, 400, 'IDEMPOTENCY_KEY_REQUIRED', 'İstek anahtarı gerekli') };
  const bag = state(api, tenantId).receipts;
  const name = `${actorId}:${operation}:${token}`;
  const saved = bag.get(name);
  if (saved && saved.fingerprint !== fingerprint)
    return {
      error: problem(
        api,
        409,
        'IDEMPOTENCY_KEY_REUSED',
        'İstek anahtarı farklı içerikle kullanıldı',
      ),
    };
  return {
    saved,
    save: (result: object, status: number) => bag.set(name, { fingerprint, result, status }),
  };
}

export function healthFinancePolicyHandlers(api: MockApi): HttpHandler[] {
  return [
    http.get(`${base}/batch-count-activation`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const activation = state(api, g.tenantId).batchCountActivation;
      return response({ active: activation !== null, activation });
    }),
    http.post(`${base}/batch-count-activation/preview`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const body = (await request.json().catch(() => null)) as {
        expectedHeadRevisionId?: string;
      } | null;
      const s = state(api, g.tenantId);
      if (!body || typeof body.expectedHeadRevisionId !== 'string')
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz inceleme');
      if (body.expectedHeadRevisionId !== s.head)
        return problem(api, 412, 'ETAG_MISMATCH', 'Çizelge değişti');
      const schedule = s.schedules.find((item) => item.scheduleRevisionId === s.head);
      const counts =
        schedule?.entries.filter(
          (entry) =>
            entry.key === 'billing.batch_min_invoices' ||
            entry.key === 'billing.batch_max_invoices',
        ) ?? [];
      const dates = [
        ...new Set([
          '0001-01-01',
          ...counts.flatMap((entry) =>
            [entry.effectiveFrom, entry.effectiveTo].filter((value): value is string => !!value),
          ),
        ]),
      ];
      const payers = [
        null,
        ...new Set(
          counts.map((entry) => entry.payerId).filter((value): value is string => !!value),
        ),
      ];
      const value = (key: string, fallback: number, date: string, payer: string | null) => {
        const matching = counts.filter(
          (entry) =>
            entry.key === key &&
            entry.effectiveFrom <= date &&
            (!entry.effectiveTo || date < entry.effectiveTo),
        );
        return Number(
          (
            matching.find((entry) => payer && entry.payerId === payer) ??
            matching.find((entry) => entry.scope === 'tenant')
          )?.value ?? fallback,
        );
      };
      const equal =
        !!schedule &&
        dates.every((date) =>
          payers.every(
            (payer) =>
              value('billing.batch_min_invoices', 1, date, payer) === 1 &&
              value('billing.batch_max_invoices', 500, date, payer) === 500,
          ),
        );
      const blockers = !schedule ? ['schedule_invalid'] : equal ? [] : ['value_mismatch'];
      const source = {
        status: 'absent',
        normalizedValue: null,
        rowVersion: null,
        createdAt: null,
        updatedAt: null,
      };
      return response({
        checkedScheduleRevisionId: s.head,
        active: s.batchCountActivation !== null,
        ready: equal && !s.batchCountActivation,
        blockers: s.batchCountActivation ? ['already_active'] : blockers,
        countPredicateParityProven: equal,
        minimumSource: source,
        maximumSource: source,
        legacyMinimum: 1,
        legacyMaximum: 500,
        coverageDatePartitions: dates.length,
        coveragePayerContexts: payers.length,
        validatorVersion: 'batch-count-parity-v1',
        reviewFingerprint:
          equal && !s.batchCountActivation
            ? `${s.head!.replaceAll('-', '').padEnd(64, '0')}`
            : null,
      });
    }),
    http.post(`${base}/batch-count-activation`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'health_finance_policy.publish', true);
      if ('error' in g) return g.error;
      const tag = ifMatch(request);
      if (!tag) return problem(api, 428, 'IF_MATCH_REQUIRED', 'Sürüm gerekli');
      const raw = await request.text();
      const body = JSON.parse(raw) as Record<string, unknown>;
      const r = receipt(
        api,
        g.tenantId,
        g.session.account.actorId,
        'batch_count.activate',
        request,
        `${tag}:${raw}`,
      );
      if ('error' in r) return r.error;
      if (r.saved)
        return response(r.saved.result, r.saved.status, { 'Idempotent-Replayed': 'true' });
      const s = state(api, g.tenantId);
      if (etag(s.head) !== tag || body.expectedHeadRevisionId !== s.head)
        return problem(api, 412, 'ETAG_MISMATCH', 'Çizelge değişti');
      if (s.batchCountActivation)
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_ALREADY_ACTIVE', 'Sınırlar zaten etkin');
      if (
        !reason(body) ||
        typeof body.reviewFingerprint !== 'string' ||
        body.reviewFingerprint !== s.head!.replaceAll('-', '').padEnd(64, '0')
      )
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_REVIEW_STALE', 'İnceleme değişti');
      const schedule = s.schedules.find((item) => item.scheduleRevisionId === s.head);
      if (
        schedule?.entries.some(
          (entry) =>
            (entry.key === 'billing.batch_min_invoices' && Number(entry.value) !== 1) ||
            (entry.key === 'billing.batch_max_invoices' && Number(entry.value) !== 500),
        )
      )
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_REVIEW_STALE', 'İnceleme değişti');
      if (
        !schedule ||
        schedule.authorId === g.session.account.actorId ||
        schedule.entries.some((entry) => entry.authorId === g.session.account.actorId)
      )
        return problem(api, 409, 'POLICY_MAKER_CHECKER_CONFLICT', 'Ayrı onaylayan gerekli');
      s.batchCountActivation = {
        activationId: id(api),
        checkedScheduleRevisionId: s.head!,
        createdAt: new Date().toISOString(),
      };
      const result = { activationId: s.batchCountActivation.activationId, headRevisionId: s.head };
      r.save(result, 201);
      return response(result, 201);
    }),
    http.get(`${base}/registry`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      return 'error' in g ? g.error : response({ fields });
    }),
    http.get(`${base}/head`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const s = state(api, g.tenantId);
      return response(
        {
          headRevisionId: s.head,
          schedule: s.schedules.find((item) => item.scheduleRevisionId === s.head) ?? null,
        },
        200,
        { ETag: etag(s.head) },
      );
    }),
    http.get(`${base}/schedules`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const result = page(
        state(api, g.tenantId).schedules.map(({ entries, ...item }) => ({
          ...item,
          entryCount: entries.length,
        })),
        request,
        (item) => item.scheduleRevisionId,
      );
      return result
        ? response(result)
        : problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz sayfalama');
    }),
    http.get(`${base}/schedules/:scheduleId`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const item = state(api, g.tenantId).schedules.find(
        (row) => row.scheduleRevisionId === params['scheduleId'],
      );
      return item ? response(item) : problem(api, 404, 'RESOURCE_NOT_FOUND', 'Bulunamadı');
    }),
    http.get(`${base}/contents`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const result = page(
        state(api, g.tenantId).contents,
        request,
        (item) => item.contentVersionId,
      );
      return result
        ? response(result)
        : problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz sayfalama');
    }),
    http.get(`${base}/contents/:contentId`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const item = state(api, g.tenantId).contents.find(
        (row) => row.contentVersionId === params['contentId'],
      );
      return item ? response(item) : problem(api, 404, 'RESOURCE_NOT_FOUND', 'Bulunamadı');
    }),
    http.get(`${base}/payers`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const items = api.world.relationships
        .filter(
          (r) =>
            r.tenantId === g.tenantId &&
            r.relationshipRole === 'PAYER' &&
            r.relationshipStatus === 'ACTIVE',
        )
        .map((r) => ({
          payerId: r.id,
          displayName: api.world.organizations.get(r.organizationId)?.displayName ?? r.id,
        }));
      const result = page(items, request, (item) => item.payerId);
      return result
        ? response(result)
        : problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz sayfalama');
    }),
    http.post(`${base}/contents`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'health_finance_policy.draft', true);
      if ('error' in g) return g.error;
      const raw = await request.text();
      let body: Record<string, unknown>;
      try {
        body = JSON.parse(raw);
      } catch {
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz içerik');
      }
      const r = receipt(api, g.tenantId, g.session.account.actorId, 'content', request, raw);
      if ('error' in r) return r.error;
      if (r.saved)
        return response(r.saved.result, r.saved.status, { 'Idempotent-Replayed': 'true' });
      const field = fields.find((item) => item.key === body.key);
      const scope = body.scope;
      const sourceEvidence = sourceEvidenceOf(body.sourceEvidence, false);
      if (
        !sourceEvidence ||
        (body.supportedSourceEvidenceVersion !== undefined &&
          body.supportedSourceEvidenceVersion !== 1) ||
        (sourceEvidence.length > 0 && body.supportedSourceEvidenceVersion !== 1) ||
        (body.supportedAdmissionContextVersion !== undefined &&
          body.supportedAdmissionContextVersion !== 1) ||
        (scope === 'payer' &&
          (body.key === 'health.inpatient.backdate_days' ||
            body.key === 'health.inpatient.future_days') &&
          body.supportedAdmissionContextVersion !== 1) ||
        !reason(body) ||
        !field ||
        !Array.isArray(field.scopes) ||
        !field.scopes.includes(scope as string) ||
        typeof body.value !== 'string' ||
        !validValue(field, body.value, body.currency) ||
        (scope === 'payer' && typeof body.payerId !== 'string') ||
        (scope !== 'payer' && body.payerId !== null) ||
        (scope === 'payer' &&
          !api.world.relationships.some(
            (rel) =>
              rel.id === body.payerId &&
              rel.tenantId === g.tenantId &&
              rel.relationshipRole === 'PAYER' &&
              rel.relationshipStatus === 'ACTIVE',
          ))
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz içerik');
      const item: Content = {
        contentVersionId: id(api),
        key: String(body.key),
        kind: String(field.kind),
        scope: String(scope),
        payerId: body.payerId as string | null,
        currency: body.currency as string | null,
        value: body.value,
        authorId: g.session.account.actorId,
        sourceEvidence,
        sourceCoverage: sourceCoverage(sourceEvidence),
      };
      state(api, g.tenantId).contents.push(item);
      const result = {
        contentVersionId: item.contentVersionId,
        scheduleRevisionId: null,
        headRevisionId: null,
      };
      r.save(result, 201);
      return response(result, 201);
    }),
    http.post(`${base}/schedules`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'health_finance_policy.draft', true);
      if ('error' in g) return g.error;
      const tag = ifMatch(request);
      if (!tag) return problem(api, 428, 'IF_MATCH_REQUIRED', 'Sürüm gerekli');
      const raw = await request.text();
      let body: Record<string, unknown>;
      try {
        body = JSON.parse(raw);
      } catch {
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz çizelge');
      }
      const r = receipt(
        api,
        g.tenantId,
        g.session.account.actorId,
        'submit',
        request,
        `${tag}:${raw}`,
      );
      if ('error' in r) return r.error;
      if (r.saved)
        return response(r.saved.result, r.saved.status, { 'Idempotent-Replayed': 'true' });
      const s = state(api, g.tenantId);
      if (etag(s.head) !== tag) return problem(api, 412, 'ETAG_MISMATCH', 'Çizelge değişti');
      if (
        !reason(body) ||
        !Array.isArray(body.entries) ||
        body.entries.length > 1000 ||
        (body.supportedAdmissionContextVersion !== undefined &&
          body.supportedAdmissionContextVersion !== 1)
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz çizelge');
      const entries: Interval[] = [];
      for (const row of body.entries) {
        if (!row || typeof row !== 'object')
          return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz aralık');
        const e = row as Record<string, unknown>;
        const content = s.contents.find((item) => item.contentVersionId === e.contentVersionId);
        if (
          !content ||
          typeof e.effectiveFrom !== 'string' ||
          !/^\d{4}-\d{2}-\d{2}$/.test(e.effectiveFrom) ||
          (e.effectiveTo !== null && typeof e.effectiveTo !== 'string')
        )
          return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz aralık');
        entries.push({
          ...content,
          effectiveFrom: e.effectiveFrom,
          effectiveTo: e.effectiveTo as string | null,
        });
      }
      if (!validSchedule(entries))
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz çizelge');
      if (entries.some(payerAdmission) && body.supportedAdmissionContextVersion !== 1)
        return problem(
          api,
          422,
          'HEALTH_FINANCE_POLICY_INVALID',
          'Admission context version required',
        );
      const schedule: Schedule = {
        scheduleRevisionId: id(api),
        expectedHeadId: s.head,
        headRevisionId: s.head,
        authorId: g.session.account.actorId,
        published: false,
        entries,
        createdAt: new Date().toISOString(),
      };
      s.schedules.push(schedule);
      const result = {
        contentVersionId: null,
        scheduleRevisionId: schedule.scheduleRevisionId,
        headRevisionId: null,
      };
      r.save(result, 201);
      return response(result, 201);
    }),
    http.post(`${base}/schedules/:scheduleId/publish`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request, 'health_finance_policy.publish', true);
      if ('error' in g) return g.error;
      const tag = ifMatch(request);
      if (!tag) return problem(api, 428, 'IF_MATCH_REQUIRED', 'Sürüm gerekli');
      const raw = await request.text();
      let body: Record<string, unknown>;
      try {
        body = JSON.parse(raw);
      } catch {
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz yayın');
      }
      const r = receipt(
        api,
        g.tenantId,
        g.session.account.actorId,
        'publish',
        request,
        `${params['scheduleId']}:${tag}:${raw}`,
      );
      if ('error' in r) return r.error;
      if (r.saved)
        return response(r.saved.result, r.saved.status, { 'Idempotent-Replayed': 'true' });
      const s = state(api, g.tenantId),
        schedule = s.schedules.find((item) => item.scheduleRevisionId === params['scheduleId']);
      if (!schedule) return problem(api, 404, 'RESOURCE_NOT_FOUND', 'Bulunamadı');
      if (schedule.published)
        return problem(api, 409, 'HEALTH_FINANCE_POLICY_INVALID', 'Öneri zaten yayımlandı');
      if (etag(s.head) !== tag || schedule.expectedHeadId !== s.head)
        return problem(api, 412, 'ETAG_MISMATCH', 'Çizelge değişti');
      if (!reason(body))
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz yayın');
      if (
        body.supportedAdmissionContextVersion !== undefined &&
        body.supportedAdmissionContextVersion !== 1
      )
        return problem(
          api,
          422,
          'HEALTH_FINANCE_POLICY_INVALID',
          'Invalid admission context version',
        );
      const currentHead = s.schedules.find((item) => item.scheduleRevisionId === s.head);
      if (
        (schedule.entries.some(payerAdmission) || currentHead?.entries.some(payerAdmission)) &&
        body.supportedAdmissionContextVersion !== 1
      )
        return problem(
          api,
          422,
          'HEALTH_FINANCE_POLICY_INVALID',
          'Admission context version required',
        );
      if (
        schedule.entries.some(payerAdmission) &&
        !admissionPayerActivationMockActive(api, g.tenantId)
      )
        return problem(
          api,
          409,
          'ADMISSION_PAYER_ACTIVATION_BLOCKED',
          'Activate payer admission context first',
        );
      if (
        body.supportedSourceEvidenceVersion !== undefined &&
        body.supportedSourceEvidenceVersion !== 1
      )
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz kaynak sürümü');
      if (
        (schedule.entries.some((entry) => entry.sourceEvidence.length > 0) ||
          s.schedules
            .find((item) => item.scheduleRevisionId === s.head)
            ?.entries.some((entry) => entry.sourceEvidence.length > 0)) &&
        body.supportedSourceEvidenceVersion !== 1
      )
        return problem(
          api,
          409,
          'HEALTH_FINANCE_POLICY_SOURCE_WRITER_UNSUPPORTED',
          'Kaynak atıfları için güncel istemci gerekli',
        );
      if (
        schedule.authorId === g.session.account.actorId ||
        schedule.entries.some((entry) => entry.authorId === g.session.account.actorId)
      )
        return problem(api, 409, 'POLICY_MAKER_CHECKER_CONFLICT', 'Ayrı onaylayan gerekli');
      schedule.published = true;
      schedule.headRevisionId = schedule.scheduleRevisionId;
      s.head = schedule.scheduleRevisionId;
      const result = {
        contentVersionId: null,
        scheduleRevisionId: schedule.scheduleRevisionId,
        headRevisionId: s.head,
      };
      r.save(result, 200);
      return response(result);
    }),
    http.get(`${base}/schedules/:scheduleId/preview`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request);
      if ('error' in g) return g.error;
      const schedule = state(api, g.tenantId).schedules.find(
        (item) => item.scheduleRevisionId === params['scheduleId'],
      );
      if (!schedule) return problem(api, 404, 'RESOURCE_NOT_FOUND', 'Bulunamadı');
      const url = new URL(request.url),
        businessDate = url.searchParams.get('businessDate') ?? '',
        currency = url.searchParams.get('currency') ?? '';
      if (!/^\d{4}-\d{2}-\d{2}$/.test(businessDate) || !/^[A-Z]{3}$/.test(currency))
        return problem(api, 422, 'HEALTH_FINANCE_POLICY_INVALID', 'Geçersiz simülasyon');
      const payerId = url.searchParams.get('payerId');
      if (
        payerId &&
        !api.world.relationships.some(
          (rel) =>
            rel.id === payerId &&
            rel.tenantId === g.tenantId &&
            rel.relationshipRole === 'PAYER' &&
            rel.relationshipStatus === 'ACTIVE',
        )
      )
        return problem(api, 404, 'RESOURCE_NOT_FOUND', 'Bulunamadı');
      const decisions = fields.map((field) => {
        const applicable = schedule.entries.filter(
          (entry) =>
            entry.key === field.key &&
            entry.effectiveFrom <= businessDate &&
            (!entry.effectiveTo || businessDate < entry.effectiveTo) &&
            (field.kind !== 'money' || entry.currency === currency),
        );
        const match =
          (payerId &&
            applicable.find((entry) => entry.scope === 'payer' && entry.payerId === payerId)) ||
          applicable.find((entry) => entry.scope === 'tenant');
        return {
          key: field.key,
          kind: field.kind,
          value: match?.value ?? field.defaultValue,
          currency: field.kind === 'money' ? currency : null,
          scope: match?.scope ?? 'default',
          origin: match ? 'configured' : 'application_default',
          contentVersionId: match?.contentVersionId ?? null,
          effectiveFrom: match?.effectiveFrom ?? null,
          effectiveTo: match?.effectiveTo ?? null,
          businessDate,
          payerId,
        };
      });
      return response({ scheduleRevisionId: schedule.scheduleRevisionId, decisions });
    }),
  ];
}
