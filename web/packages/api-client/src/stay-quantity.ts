import { randomId, type KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';

export type StayQuantityProfile = components['schemas']['StayQuantityProfile'];
export type StayQuantityProfilePage = components['schemas']['StayQuantityProfilePage'];
export type CreateStayQuantityProfile = components['schemas']['CreateStayQuantityProfile'];

export function stayQuantityOperations(client: KapsoraClient) {
  const tenant = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  return {
    async list(
      tenantId: string,
      query: { programId?: string; serviceDefinitionId?: string } = {},
    ): Promise<StayQuantityProfilePage> {
      return (
        await unwrap(
          client.GET('/api/v1/stay-quantity-profiles', {
            params: { header: tenant(tenantId), query },
          }),
        )
      ).data;
    },
    async get(tenantId: string, id: string): Promise<StayQuantityProfile> {
      return (
        await unwrap(
          client.GET('/api/v1/stay-quantity-profiles/{id}', {
            params: { header: tenant(tenantId), path: { id } },
          }),
        )
      ).data;
    },
    async create(
      tenantId: string,
      body: CreateStayQuantityProfile,
      idempotencyKey: string = randomId(),
    ): Promise<StayQuantityProfile> {
      return (
        await unwrap(
          client.POST('/api/v1/stay-quantity-profiles', {
            params: { header: { ...tenant(tenantId), 'Idempotency-Key': idempotencyKey } },
            body,
          }),
        )
      ).data;
    },
    async publish(
      tenantId: string,
      id: string,
      rowVersion: number,
      idempotencyKey: string = randomId(),
    ): Promise<StayQuantityProfile> {
      return (
        await unwrap(
          client.POST('/api/v1/stay-quantity-profiles/{id}/publish', {
            params: {
              header: {
                ...tenant(tenantId),
                'If-Match': `"${rowVersion}"`,
                'Idempotency-Key': idempotencyKey,
              },
              path: { id },
            },
          }),
        )
      ).data;
    },
  };
}
