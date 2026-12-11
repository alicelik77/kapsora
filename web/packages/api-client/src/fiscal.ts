import { randomId, type KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type FiscalInboxItem = components['schemas']['FiscalInboxItem'];
export type FiscalInboxPage = components['schemas']['FiscalInboxPage'];
export type FiscalInboxDetail = components['schemas']['FiscalInboxDetail'];
export type FiscalInboxImport = components['schemas']['FiscalInboxImport'];
export type FiscalInboxLink = components['schemas']['FiscalInboxLink'];
export type FiscalReviewStatus = components['schemas']['FiscalReviewStatus'];
export type FiscalReviewEvent = components['schemas']['FiscalReviewEvent'];
export type FiscalInvoiceCandidate = components['schemas']['FiscalInvoiceCandidate'];
export type FiscalInvoiceCandidatePage = components['schemas']['FiscalInvoiceCandidatePage'];
export type FiscalXMLValidationView = components['schemas']['FiscalXMLValidationView'];
export type FiscalXMLEvidence = components['schemas']['FiscalXMLEvidence'];
export type FiscalXMLAttempt = components['schemas']['FiscalXMLAttempt'];
export type FiscalSignatureCapability = components['schemas']['FiscalSignatureCapability'];
export type FiscalSignatureVerificationView =
  components['schemas']['FiscalSignatureVerificationView'];
export type FiscalSignatureEvidence = components['schemas']['FiscalSignatureEvidence'];
export type FiscalSignatureAttempt = components['schemas']['FiscalSignatureAttempt'];
export type FiscalRevocationEvidence = components['schemas']['FiscalRevocationEvidence'];
export type FiscalRevocationEvidenceView = components['schemas']['FiscalRevocationEvidenceView'];
export type FiscalRevocationCheckView = components['schemas']['FiscalRevocationCheckView'];

export interface FiscalInboxQuery {
  cursor?: string;
  limit?: number;
  providerOrganizationId?: string;
  reviewStatus?: FiscalReviewStatus;
}

export function fiscalOperations(client: KapsoraClient) {
  const read = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const match = (tenantId: string, etag: string) => ({ 'X-Tenant-ID': tenantId, 'If-Match': etag });
  return {
    async list(tenantId: string, query: FiscalInboxQuery = {}): Promise<FiscalInboxPage> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox', { params: { header: read(tenantId), query } }),
      );
      return result.data;
    },
    async importItem(
      tenantId: string,
      body: FiscalInboxImport,
      idempotencyKey = randomId(),
    ): Promise<FiscalInboxItem> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/inbox', {
          params: { header: { ...read(tenantId), 'Idempotency-Key': idempotencyKey } },
          body,
        }),
      );
      return result.data;
    },
    async get(tenantId: string, inboxId: string): Promise<Versioned<FiscalInboxDetail>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}', {
          params: { header: read(tenantId), path: { inboxId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async invoiceCandidates(
      tenantId: string,
      inboxId: string,
      query: { cursor?: string; limit?: number } = {},
    ): Promise<FiscalInvoiceCandidatePage> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/invoice-candidates', {
          params: { header: read(tenantId), path: { inboxId }, query },
        }),
      );
      return result.data;
    },
    async getXMLValidation(tenantId: string, inboxId: string): Promise<FiscalXMLValidationView> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/xml-validation', {
          params: { header: read(tenantId), path: { inboxId } },
        }),
      );
      return result.data;
    },
    async checkXMLValidation(
      tenantId: string,
      inboxId: string,
      idempotencyKey: string,
    ): Promise<FiscalXMLValidationView> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/inbox/{inboxId}/xml-validation', {
          params: {
            header: { ...read(tenantId), 'Idempotency-Key': idempotencyKey },
            path: { inboxId },
          },
          body: {},
        }),
      );
      return result.data;
    },
    async signatureCapability(tenantId: string): Promise<FiscalSignatureCapability> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/signature-capability', {
          params: { header: read(tenantId) },
        }),
      );
      return result.data;
    },
    async signedFixture(tenantId: string): Promise<string> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/signature-fixtures/signed-invoice-v1', {
          params: { header: read(tenantId) },
          parseAs: 'text',
        }),
      );
      return result.data;
    },
    async signedFixtureV2(tenantId: string): Promise<ArrayBuffer> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/signature-fixtures/signed-invoice-v2', {
          params: { header: read(tenantId) },
          parseAs: 'arrayBuffer',
        }),
      );
      return result.data as unknown as ArrayBuffer;
    },
    async goodCRLFixture(tenantId: string): Promise<ArrayBuffer> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/signature-fixtures/good-crl-v2', {
          params: { header: read(tenantId) },
          parseAs: 'arrayBuffer',
        }),
      );
      return result.data as unknown as ArrayBuffer;
    },
    async revokedCRLFixture(tenantId: string): Promise<ArrayBuffer> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/signature-fixtures/revoked-crl-v2', {
          params: { header: read(tenantId) },
          parseAs: 'arrayBuffer',
        }),
      );
      return result.data as unknown as ArrayBuffer;
    },
    async getRevocationVerification(
      tenantId: string,
      inboxId: string,
      cursor?: string,
    ): Promise<FiscalRevocationEvidenceView> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/revocation-verification', {
          params: { header: read(tenantId), path: { inboxId }, query: cursor ? { cursor } : {} },
        }),
      );
      return result.data;
    },
    async checkRevocationVerification(
      tenantId: string,
      inboxId: string,
      etag: string,
      idempotencyKey: string,
      signatureEvidenceId: string,
      crlDerBase64: string,
    ): Promise<FiscalRevocationCheckView> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/inbox/{inboxId}/revocation-verification', {
          params: {
            header: { ...match(tenantId, etag), 'Idempotency-Key': idempotencyKey },
            path: { inboxId },
          },
          body: { signatureEvidenceId, crlDerBase64 },
        }),
      );
      return result.data;
    },
    async getSignatureVerification(
      tenantId: string,
      inboxId: string,
    ): Promise<FiscalSignatureVerificationView> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/signature-verification', {
          params: { header: read(tenantId), path: { inboxId } },
        }),
      );
      return result.data;
    },
    async checkSignatureVerification(
      tenantId: string,
      inboxId: string,
      etag: string,
      idempotencyKey: string,
    ): Promise<FiscalSignatureVerificationView> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/inbox/{inboxId}/signature-verification', {
          params: {
            header: { ...match(tenantId, etag), 'Idempotency-Key': idempotencyKey },
            path: { inboxId },
          },
          body: {},
        }),
      );
      return result.data;
    },
    async linkInvoice(
      tenantId: string,
      inboxId: string,
      etag: string,
      body: FiscalInboxLink,
    ): Promise<Versioned<FiscalInboxDetail>> {
      const result = await unwrap(
        client.PUT('/api/v1/fiscal/inbox/{inboxId}/invoice', {
          params: { header: match(tenantId, etag), path: { inboxId } },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async unlinkInvoice(
      tenantId: string,
      inboxId: string,
      etag: string,
      invoiceVersion: number,
    ): Promise<Versioned<FiscalInboxDetail>> {
      const result = await unwrap(
        client.DELETE('/api/v1/fiscal/inbox/{inboxId}/invoice', {
          params: { header: match(tenantId, etag), path: { inboxId }, query: { invoiceVersion } },
        }),
      );
      return versioned(result.data, result.response);
    },
  };
}
