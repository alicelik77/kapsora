import type { KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type FiscalSyntheticMatchCatalog = components['schemas']['FiscalSyntheticMatchCatalog'];
export type FiscalSyntheticMatchCohort = components['schemas']['FiscalSyntheticMatchCohort'];
export type FiscalSyntheticMatchCohortPage =
  components['schemas']['FiscalSyntheticMatchCohortPage'];
export type FiscalSyntheticMatchCreate = components['schemas']['FiscalSyntheticMatchCreate'];
export type FiscalSyntheticMatchEnroll = components['schemas']['FiscalSyntheticMatchEnroll'];
export type FiscalSyntheticMatchRun = components['schemas']['FiscalSyntheticMatchRun'];
export type FiscalSyntheticMatchTracePage = components['schemas']['FiscalSyntheticMatchTracePage'];
export type FiscalSyntheticMatchOutcome =
  components['schemas']['FiscalSyntheticMatchTrace']['outcome'];

export function fiscalMatchingOperations(client: KapsoraClient) {
  const header = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const command = (tenantId: string, etag: string, key: string) => ({
    ...header(tenantId),
    'If-Match': etag,
    'Idempotency-Key': key,
  });
  return {
    async catalog(tenantId: string): Promise<FiscalSyntheticMatchCatalog> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-match-catalog', { params: { header: header(tenantId) } }),
        )
      ).data;
    },
    async fixture(
      tenantId: string,
      scenarioKey: FiscalSyntheticMatchCreate['scenarioKey'],
      sequence: number,
    ): Promise<string> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-match-fixtures/{scenarioKey}/{sequence}', {
            params: { header: header(tenantId), path: { scenarioKey, sequence } },
            parseAs: 'text',
          }),
        )
      ).data;
    },
    async list(
      tenantId: string,
      providerOrganizationId: string,
      query: { cursor?: string; limit?: number } = {},
    ): Promise<FiscalSyntheticMatchCohortPage> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-match-cohorts', {
            params: { header: header(tenantId), query: { providerOrganizationId, ...query } },
          }),
        )
      ).data;
    },
    async create(
      tenantId: string,
      body: FiscalSyntheticMatchCreate,
      key: string,
    ): Promise<Versioned<FiscalSyntheticMatchCohort>> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/mock-match-cohorts', {
          params: { header: { ...header(tenantId), 'Idempotency-Key': key } },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async get(tenantId: string, cohortId: string): Promise<Versioned<FiscalSyntheticMatchCohort>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/mock-match-cohorts/{cohortId}', {
          params: { header: header(tenantId), path: { cohortId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async enroll(
      tenantId: string,
      cohortId: string,
      etag: string,
      key: string,
      body: FiscalSyntheticMatchEnroll,
    ): Promise<Versioned<FiscalSyntheticMatchCohort>> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/mock-match-cohorts/{cohortId}/sources', {
          params: { header: command(tenantId, etag, key), path: { cohortId } },
          body,
        }),
      );
      return versioned(result.data, result.response);
    },
    async seal(
      tenantId: string,
      cohortId: string,
      etag: string,
      key: string,
    ): Promise<Versioned<FiscalSyntheticMatchCohort>> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/mock-match-cohorts/{cohortId}/seal', {
          params: { header: command(tenantId, etag, key), path: { cohortId } },
          body: {},
        }),
      );
      return versioned(result.data, result.response);
    },
    async run(
      tenantId: string,
      cohortId: string,
      etag: string,
      key: string,
    ): Promise<FiscalSyntheticMatchRun> {
      return (
        await unwrap(
          client.POST('/api/v1/fiscal/mock-match-cohorts/{cohortId}/runs', {
            params: { header: command(tenantId, etag, key), path: { cohortId } },
            body: {},
          }),
        )
      ).data;
    },
    async getRun(tenantId: string, runId: string): Promise<FiscalSyntheticMatchRun> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-match-runs/{runId}', {
            params: { header: header(tenantId), path: { runId } },
          }),
        )
      ).data;
    },
    async traces(
      tenantId: string,
      runId: string,
      query: { cursor?: string; limit?: number; outcome?: FiscalSyntheticMatchOutcome } = {},
    ): Promise<FiscalSyntheticMatchTracePage> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-match-runs/{runId}/traces', {
            params: { header: header(tenantId), path: { runId }, query },
          }),
        )
      ).data;
    },
  };
}
