import type { KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type FiscalMockResponse = components['schemas']['FiscalMockResponse'];
export type FiscalMockResponseAvailability =
  components['schemas']['FiscalMockResponseAvailability'];
export type FiscalMockResponseContent = components['schemas']['FiscalMockResponseContent'];
export type FiscalMockResponseHistory = components['schemas']['FiscalMockResponseHistory'];
export type FiscalMockResponseSLA = components['schemas']['FiscalMockResponseSLA'];

export function fiscalResponseOperations(client: KapsoraClient) {
  const read = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const command = (tenantId: string, etag: string, key: string) => ({
    ...read(tenantId),
    'If-Match': etag,
    'Idempotency-Key': key,
  });
  const path = (inboxId: string, responseId: string) => ({ inboxId, responseId });
  return {
    async timeline(tenantId: string, inboxId: string): Promise<Versioned<FiscalMockResponseSLA>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/mock-response-sla', {
          params: { header: read(tenantId), path: { inboxId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async inspect(
      tenantId: string,
      inboxId: string,
    ): Promise<Versioned<FiscalMockResponseAvailability>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/mock-response', {
          params: { header: read(tenantId), path: { inboxId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async create(
      tenantId: string,
      inboxId: string,
      etag: string,
      key: string,
      body: FiscalMockResponseContent,
    ): Promise<Versioned<FiscalMockResponse>> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response', {
          params: { header: command(tenantId, etag, key), path: { inboxId } },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async edit(
      tenantId: string,
      inboxId: string,
      responseId: string,
      etag: string,
      key: string,
      body: FiscalMockResponseContent,
    ): Promise<Versioned<FiscalMockResponse>> {
      const result = await unwrap(
        client.PUT('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}', {
          params: { header: command(tenantId, etag, key), path: path(inboxId, responseId) },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async act(
      tenantId: string,
      inboxId: string,
      responseId: string,
      etag: string,
      key: string,
      action: 'submit' | 'return' | 'cancel' | 'approve' | 'retry',
    ): Promise<Versioned<FiscalMockResponse>> {
      const params = { header: command(tenantId, etag, key), path: path(inboxId, responseId) };
      const result = await unwrap(
        action === 'submit'
          ? client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/submit', {
              params,
              body: {},
            })
          : action === 'return'
            ? client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/return', {
                params,
                body: {},
              })
            : action === 'cancel'
              ? client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/cancel', {
                  params,
                  body: {},
                })
              : action === 'approve'
                ? client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/approve', {
                    params,
                    body: {},
                  })
                : client.POST('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/retry', {
                    params,
                    body: {},
                  }),
      );
      return versioned(result.data, result.response);
    },
    async history(
      tenantId: string,
      inboxId: string,
      responseId: string,
    ): Promise<FiscalMockResponseHistory> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/inbox/{inboxId}/mock-response/{responseId}/history', {
          params: { header: read(tenantId), path: path(inboxId, responseId) },
        }),
      );
      return result.data;
    },
  };
}
