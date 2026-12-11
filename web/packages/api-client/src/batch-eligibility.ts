/** Public administration projection. No member or clinical classification is exposed here. */
import type { PolicySourceCoverage, PolicySourceEvidence } from './health-finance-policy';
export type BatchEligibilityGrouping = 'NONE' | 'HEALTH_CASE_TYPE';
export interface BatchCarryOverInput {
  sourceFrom: string;
  sourceTo: string;
  targetFrom: string;
  targetTo: string;
}
export const MONTHLY_ORDINARY_STATUSES = [
  'SUBMITTED',
  'IN_BATCH',
  'RETURNED',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'REJECTED',
  'SETTLED',
] as const;
export type MonthlyInvoiceStatus =
  (typeof MONTHLY_ORDINARY_STATUSES)[number] | 'DRAFT' | 'CANCELLED';
export interface MonthlyCountExceptionInput {
  definitionVersion: 'monthly-invoice-count-v1';
  dateBasis: 'INVOICE_DATE' | 'CREATED_LOCAL_DATE';
  cohort: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY' | 'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS';
  populationGrouping: BatchEligibilityGrouping;
  statuses: MonthlyInvoiceStatus[];
  countMode: 'INVOICE_ROWS';
  populationTiming: 'COMMAND_SNAPSHOT';
  sourceRelation: 'PREVIOUS_CALENDAR_MONTH';
  memberMode: 'ALL_MEMBERS_SOURCE_MONTH';
  thresholdExclusive: number;
  waive: 'MINIMUM' | 'MAXIMUM' | 'BOTH';
}
export interface BatchEligibilityRuleInput {
  /** Request-local provisional identity when source evidence links to this rule. */
  ruleId?: string;
  payerId: string | null;
  effectiveFrom: string;
  effectiveTo: string | null;
  grouping: BatchEligibilityGrouping;
  carryOvers: BatchCarryOverInput[];
  monthlyCountException?: MonthlyCountExceptionInput | null;
}
export interface BatchEligibilityRule extends Omit<BatchEligibilityRuleInput, 'carryOvers'> {
  ruleId: string;
  carryOvers: (BatchCarryOverInput & { exceptionId: string })[];
}
export interface BatchEligibilitySchedule {
  id: string;
  schemaVersion: 1 | 2;
  basePublicationId: string | null;
  authorId: string;
  reasonCode: string;
  createdAt: string;
  published: boolean;
  rules: BatchEligibilityRule[];
  sourceEvidence: PolicySourceEvidence[];
  sourceCoverage: PolicySourceCoverage;
}
export interface BatchEligibilitySummary {
  id: string;
  basePublicationId: string | null;
  authorId: string;
  ruleCount: number;
  createdAt: string;
  published: boolean;
}
export interface BatchEligibilityHead {
  publicationId: string | null;
  scheduleId: string | null;
  active: boolean;
}
export interface BatchEligibilityActivationPreview {
  ready: boolean;
  active: boolean;
  blockers: string[];
  checkedPublicationId: string | null;
  reviewFingerprint: string;
  validatorVersion: string;
  ruleCount: number;
  groupingEnabledCount: number;
  newGateAcknowledgementCode: string;
  impactUnavailable?: boolean;
  impact?: {
    checked: number;
    affected: number;
    unsupported: number;
    checkedAt: string;
    complete: boolean;
  };
}
export interface BatchEligibilityPreview {
  origin: string;
  grouping: BatchEligibilityGrouping;
  results: { eligible: boolean; code?: string; matchedExceptionId?: string | null }[];
}
export type BatchEligibilityPreviewRequest = {
  scheduleId: string;
  payerId: string | null;
  batchPeriodFrom: string;
  batchPeriodTo: string;
  domainCode: string;
  invoices: { invoiceDate: string; class?: string; classificationKnown?: boolean }[];
};

import type { KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned } from './versioned';

type Schemas = components['schemas'];
type CreateRequest = Schemas['BatchEligibilityCreateRequest'];
type PublishRequest = Schemas['BatchEligibilityPublishRequest'];
type ActivateRequest = Schemas['BatchEligibilityActivateRequest'];
type PreviewRequest = Schemas['BatchEligibilityPreviewRequest'];
export type BatchEligibilityReadiness = Schemas['BatchEligibilityActivationPreview'] & {
  impactUnavailable?: boolean;
  impact?: {
    checked: number;
    affected: number;
    unsupported: number;
    checkedAt: string;
    complete: boolean;
  };
};

export function batchEligibilityOperations(client: KapsoraClient) {
  const base = '/api/v1/admin/health-finance-policy/batch-eligibility' as const;
  const monthlyBase = '/api/v1/admin/health-finance-policy/batch-monthly-count-exception' as const;
  const read = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const command = (tenantId: string, etag: string, key: string) => ({
    'X-Tenant-ID': tenantId,
    'If-Match': etag,
    'Idempotency-Key': key,
  });
  return {
    async head(tenantId: string) {
      const r = await unwrap(client.GET(`${base}/head`, { params: { header: read(tenantId) } }));
      return versioned(r.data, r.response);
    },
    async schedules(tenantId: string, query: { cursor?: string; limit?: number } = {}) {
      return (
        await unwrap(client.GET(`${base}/schedules`, { params: { header: read(tenantId), query } }))
      ).data;
    },
    async schedule(tenantId: string, scheduleId: string) {
      return (
        await unwrap(
          client.GET(`${base}/schedules/{scheduleId}`, {
            params: { header: read(tenantId), path: { scheduleId } },
          }),
        )
      ).data;
    },
    async createSchedule(tenantId: string, body: CreateRequest, etag: string, key: string) {
      return (
        await unwrap(
          client.POST(`${base}/schedules`, {
            params: { header: command(tenantId, etag, key) },
            body,
          }),
        )
      ).data;
    },
    async publishSchedule(
      tenantId: string,
      scheduleId: string,
      body: PublishRequest,
      etag: string,
      key: string,
    ) {
      return (
        await unwrap(
          client.POST(`${base}/schedules/{scheduleId}/publish`, {
            params: { header: command(tenantId, etag, key), path: { scheduleId } },
            body,
          }),
        )
      ).data;
    },
    async preview(tenantId: string, body: PreviewRequest) {
      return (
        await unwrap(client.POST(`${base}/preview`, { params: { header: read(tenantId) }, body }))
      ).data;
    },
    async activation(tenantId: string) {
      return (
        await unwrap(client.GET(`${base}/activation`, { params: { header: read(tenantId) } }))
      ).data;
    },
    async previewActivation(
      tenantId: string,
      body: Schemas['BatchEligibilityActivationPreviewRequest'],
    ): Promise<BatchEligibilityReadiness> {
      return (
        await unwrap(
          client.POST(`${base}/activation/preview`, { params: { header: read(tenantId) }, body }),
        )
      ).data;
    },
    async activate(tenantId: string, body: ActivateRequest, etag: string, key: string) {
      return (
        await unwrap(
          client.POST(`${base}/activation`, {
            params: { header: command(tenantId, etag, key) },
            body,
          }),
        )
      ).data;
    },
    async monthlyActivation(tenantId: string) {
      return (
        await unwrap(
          client.GET(`${monthlyBase}/activation`, { params: { header: read(tenantId) } }),
        )
      ).data;
    },
    async previewMonthlyActivation(
      tenantId: string,
      body: Schemas['BatchMonthlyCountExceptionActivationPreviewRequest'],
    ) {
      return (
        await unwrap(
          client.POST(`${monthlyBase}/activation/preview`, {
            params: { header: read(tenantId) },
            body,
          }),
        )
      ).data;
    },
    async activateMonthly(
      tenantId: string,
      body: Schemas['BatchMonthlyCountExceptionActivateRequest'],
      etag: string,
      key: string,
    ) {
      return (
        await unwrap(
          client.POST(`${monthlyBase}/activation`, {
            params: { header: command(tenantId, etag, key) },
            body,
          }),
        )
      ).data;
    },
    async previewMonthlyBatch(
      tenantId: string,
      body: Schemas['BatchMonthlyCountExceptionPreviewRequest'],
    ) {
      return (
        await unwrap(
          client.POST(`${monthlyBase}/preview`, { params: { header: read(tenantId) }, body }),
        )
      ).data;
    },
  };
}
