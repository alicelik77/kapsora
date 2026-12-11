import { randomId, type KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type Document = components['schemas']['Document'];
export type DocumentPage = components['schemas']['DocumentPage'];
export type DocumentLink = components['schemas']['DocumentLink'];
export type DocumentUpload = components['schemas']['DocumentUpload'];
export type DocumentDownload = components['schemas']['DocumentDownload'];
export type DocumentClassification = components['schemas']['DocumentClassification'];
export type DocumentScanStatus = components['schemas']['DocumentScanStatus'];
export type CreateUpload = components['schemas']['CreateUpload'];
export type CompleteUpload = components['schemas']['CompleteUpload'];
export type LegalHold = components['schemas']['LegalHold'];

export interface DocumentAccessOptions {
  purposeCode?: components['parameters']['AccessPurposeHeader'];
  /** Sent as percent-encoded UTF-8 in X-Access-Reason on metadata requests. */
  reasonText?: string;
  projection?: components['parameters']['AccessProjectionHeader'];
}

export interface DocumentListQuery {
  cursor?: string;
  limit?: number;
  scanStatus?: DocumentScanStatus;
  classification?: DocumentClassification;
  aggregateType?: string;
  aggregateId?: string;
  access?: DocumentAccessOptions;
}

/**
 * Documents: where a file is, what it is, who may see it and what the scanner said.
 *
 * With local storage, `createUpload` and `download` return same-origin byte routes.
 * Those requests carry the active session, tenant, app, and access headers and are
 * authorized again when bytes move. S3 deployments continue to return presigned URLs.
 *
 * In the member app, the server binds each new logical object to the PERSON resolved from
 * the current grant. No request field sets that owner, and legacy unbound documents are not
 * inferred from uploader, links, or reimbursement history. Staff access keeps its existing
 * organization and tenant rules.
 *
 * `downloadable` on a Document is the one place the product decides whether a file can be
 * had: clean, in the secure bucket and not purged. A screen offers the download when that
 * is true and shows the scan state when it is not — never a disabled button, and never an
 * optimistic "uploaded" over a file that is still being scanned.
 */
export function documentOperations(client: KapsoraClient) {
  const header = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const command = (tenantId: string, idempotencyKey: string) => ({
    'X-Tenant-ID': tenantId,
    'Idempotency-Key': idempotencyKey,
  });
  const accessHeaders = (access?: DocumentAccessOptions) => ({
    ...(access?.purposeCode ? { 'X-Access-Purpose': access.purposeCode } : {}),
    ...(access?.reasonText ? { 'X-Access-Reason': encodeURIComponent(access.reasonText) } : {}),
    ...(access?.projection ? { 'X-Access-Projection': access.projection } : {}),
  });

  return {
    async list(tenantId: string, query: DocumentListQuery = {}): Promise<DocumentPage> {
      const q: DocumentListQuery = {};
      if (query.cursor) q.cursor = query.cursor;
      if (query.limit) q.limit = query.limit;
      if (query.scanStatus) q.scanStatus = query.scanStatus;
      if (query.classification) q.classification = query.classification;
      if (query.aggregateType) q.aggregateType = query.aggregateType;
      if (query.aggregateId) q.aggregateId = query.aggregateId;
      return (
        await unwrap(
          client.GET('/api/v1/documents', {
            params: { header: { ...header(tenantId), ...accessHeaders(query.access) }, query: q },
          }),
        )
      ).data;
    },

    async get(
      tenantId: string,
      documentId: string,
      access?: DocumentAccessOptions,
    ): Promise<Versioned<Document>> {
      const r = await unwrap(
        client.GET('/api/v1/documents/{documentId}', {
          params: {
            header: { ...header(tenantId), ...accessHeaders(access) },
            path: { documentId },
          },
        }),
      );
      return versioned(r.data, r.response);
    },

    /** Reserves an upload; access context also authorizes protected exact receipt replays. */
    async createUpload(
      tenantId: string,
      body: CreateUpload,
      idempotencyKey: string = randomId(),
      access?: DocumentAccessOptions,
    ): Promise<DocumentUpload> {
      return (
        await unwrap(
          client.POST('/api/v1/documents', {
            params: {
              header: { ...command(tenantId, idempotencyKey), ...accessHeaders(access) },
            },
            body,
          }),
        )
      ).data;
    },

    /** Completes the caller's authorized logical object and queues its scan. */
    async completeUpload(
      tenantId: string,
      documentId: string,
      body: CompleteUpload,
      idempotencyKey: string = randomId(),
      access?: DocumentAccessOptions,
    ): Promise<Versioned<Document>> {
      const r = await unwrap(
        client.POST('/api/v1/documents/{documentId}/complete', {
          params: {
            header: { ...command(tenantId, idempotencyKey), ...accessHeaders(access) },
            path: { documentId },
          },
          body,
        }),
      );
      return versioned(r.data, r.response);
    },

    /**
     * A short-lived URL into the secure bucket. Refused unless the scan came back clean,
     * and every call is audited with the document's classification, so it is asked for
     * when somebody actually wants the file — never prefetched to decide whether to show
     * a button.
     */
    async download(
      tenantId: string,
      documentId: string,
      body: { purposeCode?: string; reasonText?: string } = {},
    ): Promise<DocumentDownload> {
      return (
        await unwrap(
          client.POST('/api/v1/documents/{documentId}/download', {
            params: { header: header(tenantId), path: { documentId } },
            body,
          }),
        )
      ).data;
    },

    /** Member linking is limited to an own SERVICE_REQUEST / RECEIPT pair. */
    async link(
      tenantId: string,
      documentId: string,
      body: {
        aggregateType: string;
        aggregateId: string;
        documentTypeCode: string;
        requiredPermission?: string;
      },
      idempotencyKey: string = randomId(),
    ): Promise<DocumentLink> {
      return (
        await unwrap(
          client.POST('/api/v1/documents/{documentId}/links', {
            params: { header: command(tenantId, idempotencyKey), path: { documentId } },
            body,
          }),
        )
      ).data;
    },

    /** Members may remove only their own supported SERVICE_REQUEST / RECEIPT link. */
    async unlink(tenantId: string, documentId: string, linkId: string): Promise<void> {
      await unwrap(
        client.DELETE('/api/v1/documents/{documentId}/links/{linkId}', {
          params: { header: header(tenantId), path: { documentId, linkId } },
        }),
      );
    },

    /** A document under legal hold survives retention, whatever the retention job says. */
    async putLegalHold(
      tenantId: string,
      body: { documentId?: string; personId?: string; reason: string },
      idempotencyKey: string = randomId(),
    ): Promise<LegalHold> {
      return (
        await unwrap(
          client.POST('/api/v1/legal-holds', {
            params: { header: command(tenantId, idempotencyKey) },
            body,
          }),
        )
      ).data;
    },

    /** Releasing needs the hold's ETag: a hold lifted from a stale view is not a decision. */
    async releaseLegalHold(
      tenantId: string,
      legalHoldId: string,
      etag: string,
      idempotencyKey: string = randomId(),
    ): Promise<Versioned<LegalHold>> {
      const r = await unwrap(
        client.POST('/api/v1/legal-holds/{legalHoldId}/release', {
          params: {
            header: { ...command(tenantId, idempotencyKey), 'If-Match': etag },
            path: { legalHoldId },
          },
        }),
      );
      return versioned(r.data, r.response);
    },
  };
}
