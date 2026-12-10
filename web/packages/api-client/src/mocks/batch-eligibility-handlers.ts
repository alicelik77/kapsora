import { HttpResponse, http, type HttpHandler } from 'msw';
import {
  MONTHLY_ORDINARY_STATUSES,
  type BatchEligibilityRuleInput,
  type BatchEligibilitySchedule,
} from '../batch-eligibility';
import { hasTenantUserPermission } from './admin-handlers';
import { batchCountMockEpoch } from './health-finance-policy-handlers';
import { sourceCoverage, sourceEvidenceOf } from './source-evidence';
import type { PolicySourceEvidence } from '../health-finance-policy';
import {
  appOfRequest,
  guardTenant,
  hasStepUp,
  problem,
  readJson,
  stepUpRequired,
  wait,
  type MockApi,
} from './handlers';

type State = {
  publicationId: string | null;
  scheduleId: string | null;
  activationId: string | null;
  monthlyActivationId: string | null;
  schedules: BatchEligibilitySchedule[];
  receipts: Map<string, { body: string; result: object }>;
};
const states = new WeakMap<MockApi, Map<string, State>>();
const base = '*/api/v1/admin/health-finance-policy/batch-eligibility';
const ACK = 'enforce_batch_period_and_configured_grouping_v1';
const response = (body: object, status = 200, etag?: string) =>
  HttpResponse.json(body, {
    status,
    headers: { 'Cache-Control': 'no-store', ...(etag ? { ETag: etag } : {}) },
  });
const tag = (id: string | null) => `"${id ?? 'none'}"`;
const civil = (v: string) => /^\d{4}-\d{2}-\d{2}$/.test(v) && v.slice(0, 4) !== '0000';
type WriterCapabilities = {
  supportedSchemaVersion?: 1 | 2;
  supportedMonthlyCountExceptionDefinitionVersion?: 'monthly-invoice-count-v1';
  supportedSourceEvidenceVersion?: 1;
};
const validWriterCapabilities = (v: WriterCapabilities) =>
  v.supportedSchemaVersion === undefined || v.supportedSchemaVersion === 1
    ? v.supportedMonthlyCountExceptionDefinitionVersion === undefined
    : v.supportedSchemaVersion === 2 &&
      v.supportedMonthlyCountExceptionDefinitionVersion === 'monthly-invoice-count-v1';
const supportsMonthlyWriter = (v: WriterCapabilities) =>
  v.supportedSchemaVersion === 2 &&
  v.supportedMonthlyCountExceptionDefinitionVersion === 'monthly-invoice-count-v1';
const unsupportedWriter = (api: MockApi) =>
  problem(
    api,
    409,
    'BATCH_ELIGIBILITY_WRITER_UNSUPPORTED',
    'Reload the application to review the complete current rule definition.',
  );
const state = (api: MockApi, tenantId: string): State => {
  let tenants = states.get(api);
  if (!tenants) {
    tenants = new Map();
    states.set(api, tenants);
  }
  let value = tenants.get(tenantId);
  if (!value) {
    value = {
      publicationId: null,
      scheduleId: null,
      activationId: null,
      monthlyActivationId: null,
      schedules: [],
      receipts: new Map(),
    };
    tenants.set(tenantId, value);
  }
  return value;
};
export function resetBatchEligibilityMock(api: MockApi) {
  states.delete(api);
}
export function batchEligibilityMockEpoch(api: MockApi, tenantId: string) {
  const s = state(api, tenantId);
  return {
    active: !!s.activationId,
    ...(s.activationId ? { activationId: s.activationId } : {}),
    ...(s.publicationId ? { publicationId: s.publicationId } : {}),
    ...(s.scheduleId ? { scheduleId: s.scheduleId } : {}),
  };
}
function gate(
  api: MockApi,
  request: Request,
  permission: 'read' | 'draft' | 'publish',
  mutation = false,
  stepUp = false,
) {
  const g = guardTenant(api, request, 'health_finance_policy.read', mutation);
  if ('error' in g) return g;
  const tenant = api.world.tenants.find((x) => x.id === g.tenantId)!;
  if (
    appOfRequest(request) !== 'backoffice' ||
    (g.session.account.actorType ?? 'HUMAN') !== 'HUMAN' ||
    !hasTenantUserPermission(g.session.account, tenant.code, `health_finance_policy.${permission}`)
  )
    return { error: problem(api, 403, 'PERMISSION_DENIED', 'Bu işlem için yetkiniz yok') };
  if (stepUp && !hasStepUp(g.session)) return { error: stepUpRequired(api) };
  return g;
}
function replay(api: MockApi, request: Request, s: State, body: object) {
  const key = request.headers.get('Idempotency-Key');
  if (!key || key.length < 16 || key.length > 128)
    return { error: problem(api, 400, 'IDEMPOTENCY_KEY_INVALID', 'İşlem anahtarı gerekli') };
  const fingerprint = JSON.stringify(body);
  const old = s.receipts.get(key);
  if (old && old.body !== fingerprint)
    return {
      error: problem(
        api,
        409,
        'IDEMPOTENCY_KEY_REUSED',
        'İşlem anahtarı farklı içerikle kullanıldı',
      ),
    };
  return { key, fingerprint, old };
}
const stale = (api: MockApi) => problem(api, 409, 'POLICY_HEAD_CONFLICT', 'Yayın başı değişti');

function validMonthly(rule: BatchEligibilityRuleInput) {
  const m = rule.monthlyCountException;
  if (!m) return true;
  return (
    m.definitionVersion === 'monthly-invoice-count-v1' &&
    ['INVOICE_DATE', 'CREATED_LOCAL_DATE'].includes(m.dateBasis) &&
    ['SAME_PROVIDER_PAYER_DOMAIN_CURRENCY', 'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS'].includes(
      m.cohort,
    ) &&
    ['NONE', 'HEALTH_CASE_TYPE'].includes(m.populationGrouping) &&
    m.countMode === 'INVOICE_ROWS' &&
    m.populationTiming === 'COMMAND_SNAPSHOT' &&
    m.sourceRelation === 'PREVIOUS_CALENDAR_MONTH' &&
    m.memberMode === 'ALL_MEMBERS_SOURCE_MONTH' &&
    Number.isInteger(m.thresholdExclusive) &&
    m.thresholdExclusive >= 1 &&
    m.thresholdExclusive <= 5000 &&
    ['MINIMUM', 'MAXIMUM', 'BOTH'].includes(m.waive) &&
    new Set(m.statuses).size === m.statuses.length &&
    m.statuses.every((status) =>
      ['DRAFT', ...MONTHLY_ORDINARY_STATUSES, 'CANCELLED'].includes(status),
    ) &&
    MONTHLY_ORDINARY_STATUSES.every((status) => m.statuses.includes(status))
  );
}

/** Bounded UI fixtures only. The Go API is authoritative for policy geometry, locks and clinical lineage. */
export function batchEligibilityHandlers(api: MockApi): HttpHandler[] {
  return [
    http.get(`${base}/head`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'read');
      if ('error' in g) return g.error;
      const s = state(api, g.tenantId);
      return response(
        { publicationId: s.publicationId, scheduleId: s.scheduleId, active: !!s.activationId },
        200,
        tag(s.publicationId),
      );
    }),
    http.get(`${base}/schedules`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'read');
      if ('error' in g) return g.error;
      const url = new URL(request.url);
      const limit = Number(url.searchParams.get('limit') ?? 50);
      const cursor = url.searchParams.get('cursor');
      if (
        !Number.isInteger(limit) ||
        limit < 1 ||
        limit > 100 ||
        (cursor && !/^[0-9a-f-]{36}$/i.test(cursor))
      )
        return problem(api, 400, 'INVALID_CURSOR', 'Sayfa bilgisi geçersiz');
      const rows = state(api, g.tenantId).schedules;
      const offset = cursor ? rows.findIndex((row) => row.id === cursor) + 1 : 0;
      if (cursor && offset === 0)
        return problem(api, 400, 'INVALID_CURSOR', 'Sayfa bilgisi geçersiz');
      return response({
        items: rows.slice(offset, offset + limit).map((r) => ({
          id: r.id,
          basePublicationId: r.basePublicationId,
          authorId: r.authorId,
          ruleCount: r.rules.length,
          createdAt: r.createdAt,
          published: r.published,
        })),
        nextCursor: offset + limit < rows.length ? rows[offset + limit - 1]!.id : null,
      });
    }),
    http.get(`${base}/schedules/:scheduleId`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request, 'read');
      if ('error' in g) return g.error;
      const row = state(api, g.tenantId).schedules.find((r) => r.id === params.scheduleId);
      return row ? response(row) : problem(api, 404, 'RESOURCE_NOT_FOUND', 'Takvim bulunamadı');
    }),
    http.post(`${base}/schedules`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'draft', true, true);
      if ('error' in g) return g.error;
      const body = await readJson<
        WriterCapabilities & {
          expectedHeadId: string | null;
          reasonCode: string;
          rules: BatchEligibilityRuleInput[];
          sourceEvidence?: PolicySourceEvidence[];
        }
      >(request);
      const evidence = sourceEvidenceOf(body?.sourceEvidence, true);
      if (
        !body ||
        !evidence ||
        (body.supportedSourceEvidenceVersion !== undefined &&
          body.supportedSourceEvidenceVersion !== 1) ||
        (evidence.length > 0 && body.supportedSourceEvidenceVersion !== 1) ||
        !validWriterCapabilities(body) ||
        !Array.isArray(body.rules) ||
        body.rules.length > 100 ||
        !body.reasonCode ||
        body.rules.some(
          (r) =>
            !civil(r.effectiveFrom) ||
            (!!r.effectiveTo && !civil(r.effectiveTo)) ||
            r.carryOvers.length > 100 ||
            !validMonthly(r),
        )
      )
        return problem(api, 422, 'VALIDATION_FAILED', 'Takvim alanlarını denetleyin');
      const s = state(api, g.tenantId);
      const receipt = replay(api, request, s, body);
      if ('error' in receipt) return receipt.error;
      if (receipt.old) return response(receipt.old.result, 201);
      if (
        request.headers.get('If-Match') !== tag(s.publicationId) ||
        body.expectedHeadId !== s.publicationId
      )
        return stale(api);
      if (
        (s.schedules.find((r) => r.id === s.scheduleId)?.schemaVersion === 2 ||
          body.rules.some((r) => !!r.monthlyCountException)) &&
        !supportsMonthlyWriter(body)
      )
        return unsupportedWriter(api);
      if (
        (s.schedules.find((r) => r.id === s.scheduleId)?.sourceEvidence.length ||
          body.rules.some((rule) => !!rule.ruleId)) &&
        body.supportedSourceEvidenceVersion !== 1
      )
        return problem(
          api,
          409,
          'BATCH_ELIGIBILITY_SOURCE_WRITER_UNSUPPORTED',
          'Kaynak atıfları için güncel istemci gerekli',
        );
      const requestedIds = body.rules.map((rule) => rule.ruleId).filter((id): id is string => !!id);
      if (
        new Set(requestedIds).size !== requestedIds.length ||
        evidence.some((entry) => !entry.ruleId || !requestedIds.includes(entry.ruleId))
      )
        return problem(api, 422, 'VALIDATION_FAILED', 'Kaynak kural bağı geçersiz');
      const id = crypto.randomUUID();
      const ruleMap = new Map(requestedIds.map((requested) => [requested, crypto.randomUUID()]));
      const storedEvidence = evidence.map((entry) => ({
        ...entry,
        ruleId: ruleMap.get(entry.ruleId!)!,
      }));
      const row: BatchEligibilitySchedule = {
        id,
        schemaVersion: body.rules.some((rule) => !!rule.monthlyCountException) ? 2 : 1,
        basePublicationId: s.publicationId,
        authorId: g.session.account.actorId,
        reasonCode: body.reasonCode,
        createdAt: new Date().toISOString(),
        published: false,
        sourceEvidence: storedEvidence,
        sourceCoverage: sourceCoverage(storedEvidence),
        rules: body.rules.map((r) => ({
          ...r,
          ruleId: r.ruleId ? ruleMap.get(r.ruleId)! : crypto.randomUUID(),
          carryOvers: r.carryOvers.map((c) => ({ ...c, exceptionId: crypto.randomUUID() })),
        })),
      };
      s.schedules.unshift(row);
      const result = { scheduleId: id };
      s.receipts.set(receipt.key, { body: receipt.fingerprint, result });
      return response(result, 201);
    }),
    http.post(`${base}/schedules/:scheduleId/publish`, async ({ request, params }) => {
      await wait(api);
      const g = gate(api, request, 'publish', true, true);
      if ('error' in g) return g.error;
      const body = await readJson<
        WriterCapabilities & { expectedHeadId: string | null; reasonCode: string }
      >(request);
      if (
        !body?.reasonCode ||
        !validWriterCapabilities(body) ||
        (body.supportedSourceEvidenceVersion !== undefined &&
          body.supportedSourceEvidenceVersion !== 1)
      )
        return problem(api, 422, 'VALIDATION_FAILED', 'Yayın gerekçesi gerekli');
      const s = state(api, g.tenantId);
      const receipt = replay(api, request, s, { ...body, scheduleId: params.scheduleId });
      if ('error' in receipt) return receipt.error;
      if (receipt.old) return response(receipt.old.result, 201);
      const row = s.schedules.find((r) => r.id === params.scheduleId);
      if (!row) return problem(api, 404, 'RESOURCE_NOT_FOUND', 'Takvim bulunamadı');
      if (row.authorId === g.session.account.actorId)
        return problem(api, 403, 'MAKER_CHECKER_REQUIRED', 'Yazar kendi önerisini yayımlayamaz');
      if (
        row.published ||
        request.headers.get('If-Match') !== tag(s.publicationId) ||
        body.expectedHeadId !== s.publicationId ||
        row.basePublicationId !== s.publicationId
      )
        return stale(api);
      if (
        (s.schedules.find((r) => r.id === s.scheduleId)?.schemaVersion === 2 ||
          row.schemaVersion === 2) &&
        !supportsMonthlyWriter(body)
      )
        return unsupportedWriter(api);
      if (
        (s.schedules.find((r) => r.id === s.scheduleId)?.sourceEvidence.length ||
          row.sourceEvidence.length) &&
        body.supportedSourceEvidenceVersion !== 1
      )
        return problem(
          api,
          409,
          'BATCH_ELIGIBILITY_SOURCE_WRITER_UNSUPPORTED',
          'Kaynak atıfları için güncel istemci gerekli',
        );
      const publicationId = crypto.randomUUID();
      row.published = true;
      s.publicationId = publicationId;
      s.scheduleId = row.id;
      const result = { publicationId, scheduleId: row.id };
      s.receipts.set(receipt.key, { body: receipt.fingerprint, result });
      return response(result, 201);
    }),
    http.post(`${base}/preview`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'read', true);
      if ('error' in g) return g.error;
      const body = await readJson<{
        scheduleId: string;
        payerId: string | null;
        batchPeriodFrom: string;
        batchPeriodTo: string;
        domainCode: string;
        invoices: { invoiceDate: string }[];
      }>(request);
      const row = state(api, g.tenantId).schedules.find((r) => r.id === body?.scheduleId);
      if (!row) return problem(api, 404, 'RESOURCE_NOT_FOUND', 'Takvim bulunamadı');
      if (
        !body ||
        !civil(body.batchPeriodFrom) ||
        !civil(body.batchPeriodTo) ||
        body.batchPeriodFrom > body.batchPeriodTo ||
        body.invoices.length > 100
      )
        return problem(api, 422, 'VALIDATION_FAILED', 'Önizleme tarihleri geçersiz');
      const rule =
        row.rules.find(
          (r) =>
            r.payerId === body.payerId &&
            r.effectiveFrom <= body.batchPeriodFrom &&
            (!r.effectiveTo || body.batchPeriodFrom < r.effectiveTo),
        ) ??
        row.rules.find(
          (r) =>
            r.payerId === null &&
            r.effectiveFrom <= body.batchPeriodFrom &&
            (!r.effectiveTo || body.batchPeriodFrom < r.effectiveTo),
        );
      return response({
        origin: rule ? (rule.payerId ? 'PAYER' : 'TENANT') : 'DEFAULT',
        grouping: rule?.grouping ?? 'NONE',
        results: body.invoices.map((i) => {
          const carry = rule?.carryOvers.find(
            (c) =>
              c.sourceFrom <= i.invoiceDate &&
              i.invoiceDate <= c.sourceTo &&
              c.targetFrom <= body.batchPeriodFrom &&
              body.batchPeriodFrom <= c.targetTo,
          );
          const eligible =
            (body.batchPeriodFrom <= i.invoiceDate && i.invoiceDate <= body.batchPeriodTo) ||
            !!carry;
          return {
            eligible,
            ...(eligible ? {} : { code: 'BATCH_PERIOD_INELIGIBLE' }),
            ...(carry ? { matchedExceptionId: carry.exceptionId } : {}),
          };
        }),
      });
    }),
    http.get(`${base}/activation`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'read');
      if ('error' in g) return g.error;
      const s = state(api, g.tenantId);
      return response({
        active: !!s.activationId,
        activation: s.activationId
          ? { activationId: s.activationId, checkedPublicationId: s.publicationId }
          : null,
      });
    }),
    http.post(`${base}/activation/preview`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'publish', true);
      if ('error' in g) return g.error;
      const body = await readJson<{ expectedPublicationId: string }>(request);
      const s = state(api, g.tenantId);
      if (!body || body.expectedPublicationId !== s.publicationId) return stale(api);
      const row = s.schedules.find((r) => r.id === s.scheduleId);
      return response({
        ready: !!row && !s.activationId,
        active: !!s.activationId,
        blockers: row
          ? s.activationId
            ? ['BATCH_ELIGIBILITY_ALREADY_ACTIVE']
            : []
          : ['BATCH_ELIGIBILITY_NO_PUBLICATION'],
        checkedPublicationId: s.publicationId,
        reviewFingerprint: `mock-fixture:${s.publicationId}`,
        validatorVersion: 'batch-eligibility-v1',
        ruleCount: row?.rules.length ?? 0,
        groupingEnabledCount:
          row?.rules.filter((r) => r.grouping === 'HEALTH_CASE_TYPE').length ?? 0,
        newGateAcknowledgementCode: ACK,
        impactUnavailable: true,
      });
    }),
    http.post(`${base}/activation`, async ({ request }) => {
      await wait(api);
      const g = gate(api, request, 'publish', true, true);
      if ('error' in g) return g.error;
      const body = await readJson<{
        expectedPublicationId: string;
        reviewFingerprint: string;
        acknowledgementCode: string;
        reasonCode: string;
      }>(request);
      if (!body?.reasonCode || body.acknowledgementCode !== ACK)
        return problem(api, 422, 'VALIDATION_FAILED', 'Yeni davranış onayı ve gerekçe gerekli');
      const s = state(api, g.tenantId);
      const receipt = replay(api, request, s, body);
      if ('error' in receipt) return receipt.error;
      if (receipt.old) return response(receipt.old.result, 201);
      if (
        !s.publicationId ||
        body.expectedPublicationId !== s.publicationId ||
        request.headers.get('If-Match') !== tag(s.publicationId) ||
        body.reviewFingerprint !== `mock-fixture:${s.publicationId}`
      )
        return problem(
          api,
          409,
          'BATCH_ELIGIBILITY_REVIEW_STALE',
          'Etkinleştirme incelemesi eskidi',
        );
      if (s.activationId)
        return problem(api, 409, 'BATCH_ELIGIBILITY_ALREADY_ACTIVE', 'Kurallar etkin');
      if (s.schedules.find((r) => r.id === s.scheduleId)?.authorId === g.session.account.actorId)
        return problem(api, 403, 'MAKER_CHECKER_REQUIRED', 'Yazar kendi takvimini etkinleştiremez');
      s.activationId = crypto.randomUUID();
      const result = { activationId: s.activationId, publicationId: s.publicationId };
      s.receipts.set(receipt.key, { body: receipt.fingerprint, result });
      return response(result, 201);
    }),
    http.get(
      '*/api/v1/admin/health-finance-policy/batch-monthly-count-exception/activation',
      async ({ request }) => {
        await wait(api);
        const g = gate(api, request, 'read');
        if ('error' in g) return g.error;
        const s = state(api, g.tenantId);
        const count = batchCountMockEpoch(api, g.tenantId);
        return response({
          active: !!s.monthlyActivationId,
          activation: s.monthlyActivationId
            ? {
                id: s.monthlyActivationId,
                checkedCountScheduleId: count.scheduleId,
                checkedCountActivationId: count.activationId,
                checkedEligibilityPublicationId: s.publicationId,
                checkedEligibilityActivationId: s.activationId,
                capturedZone: 'Europe/Istanbul',
                createdAt: new Date().toISOString(),
              }
            : null,
        });
      },
    ),
    http.post(
      '*/api/v1/admin/health-finance-policy/batch-monthly-count-exception/activation/preview',
      async ({ request }) => {
        await wait(api);
        const g = gate(api, request, 'publish', true);
        if ('error' in g) return g.error;
        const body = await readJson<{ expectedEligibilityPublicationId: string }>(request);
        const s = state(api, g.tenantId);
        if (!body || body.expectedEligibilityPublicationId !== s.publicationId) return stale(api);
        const count = batchCountMockEpoch(api, g.tenantId);
        const schedule = s.schedules.find((row) => row.id === s.scheduleId);
        const exceptionRuleCount =
          schedule?.rules.filter((rule) => !!rule.monthlyCountException).length ?? 0;
        const blockers = [
          ...(!count.activationId ? ['BATCH_COUNT_NOT_ACTIVE'] : []),
          ...(!s.activationId ? ['BATCH_ELIGIBILITY_NOT_ACTIVE'] : []),
          ...(!exceptionRuleCount ? ['BATCH_MONTHLY_EXCEPTION_NOT_CONFIGURED'] : []),
          ...(s.monthlyActivationId ? ['BATCH_MONTHLY_EXCEPTION_ALREADY_ACTIVE'] : []),
        ];
        return response({
          ready: blockers.length === 0,
          active: !!s.monthlyActivationId,
          blockers,
          checkedCountScheduleId: count.scheduleId,
          checkedCountActivationId: count.activationId,
          checkedEligibilityPublicationId: s.publicationId,
          checkedEligibilityActivationId: s.activationId,
          capturedZone: 'Europe/Istanbul',
          exceptionRuleCount,
          reviewFingerprint: `mock-monthly:${count.scheduleId}:${count.activationId}:${s.publicationId}:${s.activationId}`,
          validatorVersion: 'monthly-invoice-count-v1',
        });
      },
    ),
    http.post(
      '*/api/v1/admin/health-finance-policy/batch-monthly-count-exception/activation',
      async ({ request }) => {
        await wait(api);
        const g = gate(api, request, 'publish', true, true);
        if ('error' in g) return g.error;
        const body = await readJson<{
          expectedEligibilityPublicationId: string;
          reviewFingerprint: string;
          acknowledgementCode: string;
          reasonCode: string;
        }>(request);
        if (
          !body?.reasonCode ||
          body.acknowledgementCode !== 'enforce_monthly_batch_count_exception_v1'
        )
          return problem(api, 422, 'VALIDATION_FAILED', 'Aylık istisna onayı ve gerekçe gerekli');
        const s = state(api, g.tenantId);
        const receipt = replay(api, request, s, body);
        if ('error' in receipt) return receipt.error;
        if (receipt.old) return response(receipt.old.result, 201);
        const count = batchCountMockEpoch(api, g.tenantId);
        const expectedFingerprint = `mock-monthly:${count.scheduleId}:${count.activationId}:${s.publicationId}:${s.activationId}`;
        if (
          body.expectedEligibilityPublicationId !== s.publicationId ||
          request.headers.get('If-Match') !== tag(s.publicationId) ||
          body.reviewFingerprint !== expectedFingerprint
        )
          return stale(api);
        if (
          !count.activationId ||
          !s.activationId ||
          !s.schedules
            .find((row) => row.id === s.scheduleId)
            ?.rules.some((rule) => !!rule.monthlyCountException)
        )
          return problem(api, 409, 'BATCH_MONTHLY_EXCEPTION_PREREQUISITE', 'Ön koşullar eksik');
        if (s.monthlyActivationId)
          return problem(api, 409, 'BATCH_MONTHLY_EXCEPTION_ALREADY_ACTIVE', 'Aylık istisna etkin');
        if (
          s.schedules.find((row) => row.id === s.scheduleId)?.authorId === g.session.account.actorId
        )
          return problem(
            api,
            403,
            'MAKER_CHECKER_REQUIRED',
            'Yazar kendi takvimini etkinleştiremez',
          );
        s.monthlyActivationId = crypto.randomUUID();
        const result = {
          activationId: s.monthlyActivationId,
          eligibilityPublicationId: s.publicationId,
        };
        s.receipts.set(receipt.key, { body: receipt.fingerprint, result });
        return response(result, 201);
      },
    ),
    http.post(
      '*/api/v1/admin/health-finance-policy/batch-monthly-count-exception/preview',
      async ({ request }) => {
        await wait(api);
        const g = gate(api, request, 'read', true);
        if ('error' in g) return g.error;
        const body = await readJson<{ batchId: string }>(request);
        if (!body?.batchId) return problem(api, 422, 'VALIDATION_FAILED', 'İcmal kimliği gerekli');
        return problem(
          api,
          422,
          'BATCH_MONTHLY_FACTUAL_PREVIEW_UNAVAILABLE',
          'Demo ortamında gerçek fatura verisi bulunmuyor.',
        );
      },
    ),
  ];
}
