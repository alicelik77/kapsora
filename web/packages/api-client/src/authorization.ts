import type { KapsoraClient } from './client';
import type { components, operations } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned } from './versioned';

export type Authorization = components['schemas']['Authorization'];
export type CreateAuthorization = components['schemas']['CreateAuthorization'];
export type ProvisionArtifact = components['schemas']['ProvisionArtifact'];
export type RecordProvisionSignature = components['schemas']['RecordProvisionSignature'];
export type AuthorizationListQuery = NonNullable<
  operations['listAuthorizations']['parameters']['query']
>;

export function authorizationOperations(client: KapsoraClient) {
  return {
    async list(tenantId: string, query: AuthorizationListQuery = {}) {
      return (
        await unwrap(
          client.GET('/api/v1/authorizations', {
            params: { header: { 'X-Tenant-ID': tenantId }, query },
          }),
        )
      ).data;
    },
    // The caller keeps the same key and body while retrying an uncertain outcome.
    async create(tenantId: string, body: CreateAuthorization, idempotencyKey: string) {
      const result = await unwrap(
        client.POST('/api/v1/authorizations', {
          params: { header: { 'X-Tenant-ID': tenantId, 'Idempotency-Key': idempotencyKey } },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async listProvisions(tenantId: string, authorizationId: string) {
      return (
        await unwrap(
          client.GET('/api/v1/authorizations/{authorizationId}/provisions', {
            params: { header: { 'X-Tenant-ID': tenantId }, path: { authorizationId } },
          }),
        )
      ).data;
    },
    async generateProvision(
      tenantId: string,
      authorizationId: string,
      rowVersion: number,
      idempotencyKey: string,
    ) {
      return (
        await unwrap(
          client.POST('/api/v1/authorizations/{authorizationId}/provisions', {
            params: {
              header: {
                'X-Tenant-ID': tenantId,
                'If-Match': `"${rowVersion}"`,
                'Idempotency-Key': idempotencyKey,
              },
              path: { authorizationId },
            },
          }),
        )
      ).data;
    },
    async downloadProvision(tenantId: string, authorizationId: string, revision: number) {
      const result = await unwrap(
        client.GET('/api/v1/authorizations/{authorizationId}/provisions/{revision}/download', {
          params: { header: { 'X-Tenant-ID': tenantId }, path: { authorizationId, revision } },
          parseAs: 'blob',
        }),
      );
      return result.data as Blob;
    },
    async recordProvisionSignature(
      tenantId: string,
      authorizationId: string,
      revision: number,
      body: RecordProvisionSignature,
      idempotencyKey: string,
    ) {
      return (
        await unwrap(
          client.POST('/api/v1/authorizations/{authorizationId}/provisions/{revision}/signatures', {
            params: {
              header: { 'X-Tenant-ID': tenantId, 'Idempotency-Key': idempotencyKey },
              path: { authorizationId, revision },
            },
            body,
          }),
        )
      ).data;
    },
  };
}
