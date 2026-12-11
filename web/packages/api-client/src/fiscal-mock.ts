import type { KapsoraClient } from './client';
import type { components } from './generated/kapsora-v1';
import { unwrap } from './problem';
import { versioned, type Versioned } from './versioned';

export type FiscalMockCapability = components['schemas']['FiscalMockCapability'];
export type FiscalMockFixture = components['schemas']['FiscalMockFixture'];
export type FiscalMockMailbox = components['schemas']['FiscalMockMailbox'];
export type FiscalMockMailboxPage = components['schemas']['FiscalMockMailboxPage'];
export type FiscalMockMailboxDetail = components['schemas']['FiscalMockMailboxDetail'];
export type FiscalMockEntry = components['schemas']['FiscalMockEntry'];
export type FiscalMockEventPage = components['schemas']['FiscalMockEventPage'];
export type FiscalMockRun = components['schemas']['FiscalMockRun'];
export type FiscalMockMailboxClock = components['schemas']['FiscalMockMailboxClock'];

export function fiscalMockOperations(client: KapsoraClient) {
  const header = (tenantId: string) => ({ 'X-Tenant-ID': tenantId });
  const command = (tenantId: string, etag: string, key: string) => ({
    ...header(tenantId),
    'If-Match': etag,
    'Idempotency-Key': key,
  });
  return {
    async clock(tenantId: string, mailboxId: string): Promise<Versioned<FiscalMockMailboxClock>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/mock-mailboxes/{mailboxId}/clock', {
          params: { header: header(tenantId), path: { mailboxId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async advanceClock(
      tenantId: string,
      mailboxId: string,
      etag: string,
      key: string,
      toUtc: string,
    ): Promise<Versioned<FiscalMockMailboxClock>> {
      const result = await unwrap(
        client.POST('/api/v1/fiscal/mock-mailboxes/{mailboxId}/clock/advance', {
          params: { header: command(tenantId, etag, key), path: { mailboxId } },
          body: { toUtc },
        }),
      );
      return versioned(result.data, result.response);
    },
    async capability(tenantId: string): Promise<FiscalMockCapability> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-capability', { params: { header: header(tenantId) } }),
        )
      ).data;
    },
    async fixture(tenantId: string, fixtureKey: string): Promise<string> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-fixtures/{fixtureKey}', {
            params: { header: header(tenantId), path: { fixtureKey } },
            parseAs: 'text',
          }),
        )
      ).data;
    },
    async list(
      tenantId: string,
      query: { providerOrganizationId?: string; cursor?: string; limit?: number } = {},
    ): Promise<FiscalMockMailboxPage> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-mailboxes', {
            params: { header: header(tenantId), query },
          }),
        )
      ).data;
    },
    async create(
      tenantId: string,
      providerOrganizationId: string,
      key: string,
    ): Promise<FiscalMockMailbox> {
      return (
        await unwrap(
          client.POST('/api/v1/fiscal/mock-mailboxes', {
            params: { header: { ...header(tenantId), 'Idempotency-Key': key } },
            body: { providerOrganizationId },
          }),
        )
      ).data;
    },
    async get(tenantId: string, mailboxId: string): Promise<Versioned<FiscalMockMailboxDetail>> {
      const result = await unwrap(
        client.GET('/api/v1/fiscal/mock-mailboxes/{mailboxId}', {
          params: { header: header(tenantId), path: { mailboxId } },
        }),
      );
      return versioned(result.data, result.response);
    },
    async setEnabled(
      tenantId: string,
      mailboxId: string,
      etag: string,
      enabled: boolean,
    ): Promise<Versioned<FiscalMockMailbox>> {
      const result = await unwrap(
        client.PATCH('/api/v1/fiscal/mock-mailboxes/{mailboxId}', {
          params: { header: { ...header(tenantId), 'If-Match': etag }, path: { mailboxId } },
          body: { enabled },
        }),
      );
      return versioned(result.data, result.response);
    },
    async enroll(
      tenantId: string,
      mailboxId: string,
      etag: string,
      fixtureKey: string,
      documentId: string,
      key: string,
    ): Promise<FiscalMockEntry> {
      return (
        await unwrap(
          client.POST('/api/v1/fiscal/mock-mailboxes/{mailboxId}/entries', {
            params: { header: command(tenantId, etag, key), path: { mailboxId } },
            body: { fixtureKey, documentId },
          }),
        )
      ).data;
    },
    async poll(
      tenantId: string,
      mailboxId: string,
      etag: string,
      pageSize: number,
      key: string,
    ): Promise<FiscalMockRun> {
      return (
        await unwrap(
          client.POST('/api/v1/fiscal/mock-mailboxes/{mailboxId}/runs', {
            params: { header: command(tenantId, etag, key), path: { mailboxId } },
            body: { pageSize },
          }),
        )
      ).data;
    },
    async retry(
      tenantId: string,
      mailboxId: string,
      etag: string,
      pageSize: number,
      key: string,
    ): Promise<FiscalMockRun> {
      return (
        await unwrap(
          client.POST('/api/v1/fiscal/mock-mailboxes/{mailboxId}/retry', {
            params: { header: command(tenantId, etag, key), path: { mailboxId } },
            body: { pageSize },
          }),
        )
      ).data;
    },
    async history(
      tenantId: string,
      mailboxId: string,
      query: { cursor?: string; limit?: number } = {},
    ): Promise<FiscalMockEventPage> {
      return (
        await unwrap(
          client.GET('/api/v1/fiscal/mock-mailboxes/{mailboxId}/history', {
            params: { header: header(tenantId), path: { mailboxId }, query },
          }),
        )
      ).data;
    },
  };
}
