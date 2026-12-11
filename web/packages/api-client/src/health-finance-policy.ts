import type { KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type PolicyField = components['schemas']['PolicyField'];
export type PolicyContent = components['schemas']['PolicyContent'];
export type PolicySourceEvidence = components['schemas']['PolicySourceEvidence'];
export type PolicySourceCoverage = components['schemas']['PolicySourceCoverage'];
export type PolicyInterval = components['schemas']['PolicyInterval'];
export type PolicySchedule = components['schemas']['PolicySchedule'];
export type PolicyScheduleSummary = components['schemas']['PolicyScheduleSummary'];
export type PolicyPayer = components['schemas']['PolicyPayer'];
export type PolicyPreview = components['schemas']['PolicyPreview'];
export type PolicyHead = components['schemas']['PolicyHead'];
export type PolicyCommandResult = components['schemas']['PolicyCommandResult'];
export type PolicyCreateContentRequest = components['schemas']['PolicyCreateContentRequest'];
export type PolicySubmitRequest = components['schemas']['PolicySubmitRequest'];
export type PolicyPublishRequest = components['schemas']['PolicyPublishRequest'];
export type PolicyInvoiceActivationList = components['schemas']['PolicyInvoiceActivationList'];
export type PolicyInvoiceActivationPreviewRequest =
  components['schemas']['PolicyInvoiceActivationPreviewRequest'];
export type PolicyInvoiceActivationPreview =
  components['schemas']['PolicyInvoiceActivationPreview'];
export type PolicyActivateInvoiceFieldRequest =
  components['schemas']['PolicyActivateInvoiceFieldRequest'];
export type PolicyInvoiceActivationResult = components['schemas']['PolicyInvoiceActivationResult'];
export type PolicyAdmissionActivationState =
  components['schemas']['PolicyAdmissionActivationState'];
export type PolicyAdmissionActivationPreviewRequest =
  components['schemas']['PolicyAdmissionActivationPreviewRequest'];
export type PolicyAdmissionActivationPreview =
  components['schemas']['PolicyAdmissionActivationPreview'];
export type PolicyActivateAdmissionRequest =
  components['schemas']['PolicyActivateAdmissionRequest'];
export type PolicyAdmissionActivationResult =
  components['schemas']['PolicyAdmissionActivationResult'];
export type PolicyAdmissionPayerActivationState =
  components['schemas']['PolicyAdmissionPayerActivationState'];
export type PolicyAdmissionPayerActivationPreviewRequest =
  components['schemas']['PolicyAdmissionPayerActivationPreviewRequest'];
export type PolicyAdmissionPayerActivationPreview =
  components['schemas']['PolicyAdmissionPayerActivationPreview'];
export type PolicyActivateAdmissionPayerRequest =
  components['schemas']['PolicyActivateAdmissionPayerRequest'];
export type PolicyAdmissionPayerActivationResult =
  components['schemas']['PolicyAdmissionPayerActivationResult'];
export type PolicyBatchCountActivation = components['schemas']['PolicyBatchCountActivation'];
export type PolicyBatchCountActivationState =
  components['schemas']['PolicyBatchCountActivationState'];
export type PolicyBatchCountActivationPreviewRequest =
  components['schemas']['PolicyBatchCountActivationPreviewRequest'];
export type PolicyBatchCountActivationPreview =
  components['schemas']['PolicyBatchCountActivationPreview'];
export type PolicyBatchCountActivateRequest =
  components['schemas']['PolicyBatchCountActivateRequest'];
export type PolicyBatchCountActivationResult =
  components['schemas']['PolicyBatchCountActivationResult'];
export type PolicyFinanceActivationList = components['schemas']['PolicyFinanceActivationList'];
export type PolicyFinanceActivationPreviewRequest =
  components['schemas']['PolicyFinanceActivationPreviewRequest'];
export type PolicyFinanceActivationPreview =
  components['schemas']['PolicyFinanceActivationPreview'];
export type PolicyActivateFinanceFieldRequest =
  components['schemas']['PolicyActivateFinanceFieldRequest'];
export type PolicyFinanceActivationResult = components['schemas']['PolicyFinanceActivationResult'];
export type PolicyPageQuery = { cursor?: string; limit?: number };
export type PolicyPreviewQuery = { businessDate: string; currency: string; payerId?: string };

export function healthFinancePolicyOperations(client: KapsoraClient) {
  const ops = {
    async registry(tenantId: string): Promise<PolicyField[]> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/registry', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data.fields;
    },
    async head(tenantId: string): Promise<Versioned<PolicyHead>> {
      const result = await unwrap(
        client.GET('/api/v1/admin/health-finance-policy/head', {
          params: { header: { 'X-Tenant-ID': tenantId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async schedules(tenantId: string, query: PolicyPageQuery = {}) {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/schedules', {
            params: { header: { 'X-Tenant-ID': tenantId }, query },
          }),
        )
      ).data;
    },
    async schedule(tenantId: string, scheduleId: string): Promise<PolicySchedule> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/schedules/{scheduleId}', {
            params: { header: { 'X-Tenant-ID': tenantId }, path: { scheduleId } },
          }),
        )
      ).data;
    },
    async contents(tenantId: string, query: PolicyPageQuery = {}) {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/contents', {
            params: { header: { 'X-Tenant-ID': tenantId }, query },
          }),
        )
      ).data;
    },
    async content(tenantId: string, contentId: string): Promise<PolicyContent> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/contents/{contentId}', {
            params: { header: { 'X-Tenant-ID': tenantId }, path: { contentId } },
          }),
        )
      ).data;
    },
    async payers(tenantId: string, query: PolicyPageQuery = {}) {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/payers', {
            params: { header: { 'X-Tenant-ID': tenantId }, query },
          }),
        )
      ).data;
    },
    async getInvoiceActivations(tenantId: string): Promise<PolicyInvoiceActivationList> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/invoice-activations', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data;
    },
    async getAdmissionActivation(tenantId: string): Promise<PolicyAdmissionActivationState> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/admission-activation', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data;
    },
    async getAdmissionPayerActivation(
      tenantId: string,
    ): Promise<PolicyAdmissionPayerActivationState> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/admission-payer-activation', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data;
    },
    async previewAdmissionPayerActivation(
      tenantId: string,
      body: PolicyAdmissionPayerActivationPreviewRequest,
    ): Promise<PolicyAdmissionPayerActivationPreview> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/admission-payer-activation/preview', {
            params: { header: { 'X-Tenant-ID': tenantId } },
            body,
          }),
        )
      ).data;
    },
    async activateAdmissionPayer(
      tenantId: string,
      body: PolicyActivateAdmissionPayerRequest,
      etag: string,
      key: string,
    ): Promise<PolicyAdmissionPayerActivationResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/admission-payer-activation', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async getBatchCountActivation(tenantId: string): Promise<PolicyBatchCountActivationState> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/batch-count-activation', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data;
    },
    async getFinanceActivations(tenantId: string): Promise<PolicyFinanceActivationList> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/finance-activations', {
            params: { header: { 'X-Tenant-ID': tenantId } },
          }),
        )
      ).data;
    },
    async previewFinanceActivation(
      tenantId: string,
      body: PolicyFinanceActivationPreviewRequest,
    ): Promise<PolicyFinanceActivationPreview> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/finance-activations/preview', {
            params: { header: { 'X-Tenant-ID': tenantId } },
            body,
          }),
        )
      ).data;
    },
    async activateFinanceField(
      tenantId: string,
      body: PolicyActivateFinanceFieldRequest,
      etag: string,
      key: string,
    ): Promise<PolicyFinanceActivationResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/finance-activations', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async previewBatchCountActivation(
      tenantId: string,
      body: PolicyBatchCountActivationPreviewRequest,
    ): Promise<PolicyBatchCountActivationPreview> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/batch-count-activation/preview', {
            params: { header: { 'X-Tenant-ID': tenantId } },
            body,
          }),
        )
      ).data;
    },
    async activateBatchCounts(
      tenantId: string,
      body: PolicyBatchCountActivateRequest,
      etag: string,
      key: string,
    ): Promise<PolicyBatchCountActivationResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/batch-count-activation', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async previewAdmissionActivation(
      tenantId: string,
      body: PolicyAdmissionActivationPreviewRequest,
    ): Promise<PolicyAdmissionActivationPreview> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/admission-activation/preview', {
            params: { header: { 'X-Tenant-ID': tenantId } },
            body,
          }),
        )
      ).data;
    },
    async activateAdmission(
      tenantId: string,
      body: PolicyActivateAdmissionRequest,
      etag: string,
      key: string,
    ): Promise<PolicyAdmissionActivationResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/admission-activation', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async previewInvoiceActivation(
      tenantId: string,
      body: PolicyInvoiceActivationPreviewRequest,
    ): Promise<PolicyInvoiceActivationPreview> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/invoice-activations/preview', {
            params: { header: { 'X-Tenant-ID': tenantId } },
            body,
          }),
        )
      ).data;
    },
    async activateInvoiceField(
      tenantId: string,
      body: PolicyActivateInvoiceFieldRequest,
      etag: string,
      key: string,
    ): Promise<PolicyInvoiceActivationResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/invoice-activations', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async preview(
      tenantId: string,
      scheduleId: string,
      query: PolicyPreviewQuery,
    ): Promise<PolicyPreview> {
      return (
        await unwrap(
          client.GET('/api/v1/admin/health-finance-policy/schedules/{scheduleId}/preview', {
            params: { header: { 'X-Tenant-ID': tenantId }, path: { scheduleId }, query },
          }),
        )
      ).data;
    },
    async createContent(
      tenantId: string,
      body: PolicyCreateContentRequest,
      key: string,
    ): Promise<PolicyCommandResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/contents', {
            params: { header: { 'X-Tenant-ID': tenantId, 'Idempotency-Key': key } },
            body,
          }),
        )
      ).data;
    },
    async submitSchedule(
      tenantId: string,
      body: PolicySubmitRequest,
      etag: string,
      key: string,
    ): Promise<PolicyCommandResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/schedules', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
            },
            body,
          }),
        )
      ).data;
    },
    async publishSchedule(
      tenantId: string,
      scheduleId: string,
      body: PolicyPublishRequest,
      etag: string,
      key: string,
    ): Promise<PolicyCommandResult> {
      return (
        await unwrap(
          client.POST('/api/v1/admin/health-finance-policy/schedules/{scheduleId}/publish', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'If-Match': etag, 'Idempotency-Key': key },
              path: { scheduleId },
            },
            body,
          }),
        )
      ).data;
    },
  };
  return {
    ...ops,
    getHealthFinancePolicyRegistry: ops.registry,
    getHealthFinancePolicyHead: ops.head,
    listHealthFinancePolicySchedules: ops.schedules,
    getHealthFinancePolicySchedule: ops.schedule,
    listHealthFinancePolicyContents: ops.contents,
    getHealthFinancePolicyContent: ops.content,
    listHealthFinancePolicyPayers: ops.payers,
    previewHealthFinancePolicySchedule: ops.preview,
    createHealthFinancePolicyContent: ops.createContent,
    submitHealthFinancePolicySchedule: ops.submitSchedule,
    publishHealthFinancePolicySchedule: ops.publishSchedule,
  };
}
