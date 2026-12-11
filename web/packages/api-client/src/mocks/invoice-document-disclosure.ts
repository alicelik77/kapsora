import type { MockWorld } from './data';
import { documentAuthority, documentOwnerAllowed } from './document-authority';
import type { MockApi, MockSession } from './handlers';

/** Retention belongs to a world, so MockApi.reset discards it with the old fixture. */
const retained = new WeakMap<MockWorld, Map<string, Set<string>>>();
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const validId = (id: string) => UUID.test(id) && id !== '00000000-0000-0000-0000-000000000000';

export function retainInvoiceDocument(
  world: MockWorld,
  tenantId: string,
  documentId: string,
  invoiceId: string,
): void {
  let pairs = retained.get(world);
  if (!pairs) {
    pairs = new Map();
    retained.set(world, pairs);
  }
  const key = JSON.stringify([tenantId, documentId]);
  let ids = pairs.get(key);
  if (!ids) {
    ids = new Set();
    pairs.set(key, ids);
  }
  ids.add(invoiceId);
}

export function invoiceDocumentRelations(
  world: MockWorld,
  tenantId: string,
  documentId: string,
): string[] {
  const ids = new Set(retained.get(world)?.get(JSON.stringify([tenantId, documentId])) ?? []);
  for (const link of world.documentLinks) {
    if (
      link.tenantId === tenantId &&
      link.documentId === documentId &&
      link.aggregateType === 'INVOICE'
    )
      ids.add(link.aggregateId);
  }
  for (const invoice of world.invoices) {
    if (invoice.tenantId === tenantId && invoice.documentId === documentId) ids.add(invoice.id);
  }
  return [...ids].sort();
}

/** Every exact relation must resolve under invoice.read's own current grant provenance. */
export function invoiceDocumentAllowed(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  documentId: string,
): boolean {
  const ids = invoiceDocumentRelations(api.world, tenantId, documentId);
  if (ids.length === 0) return true;
  if (session.app !== 'provider' && session.app !== 'backoffice') return false;
  if (!validId(session.account.actorId)) return false;
  const authority = documentAuthority(api, session, tenantId, 'invoice.read', true);
  return ids.every((id) => {
    const invoice = api.world.invoices.find((row) => row.tenantId === tenantId && row.id === id);
    return (
      !!invoice &&
      validId(invoice.providerOrganizationId) &&
      documentOwnerAllowed(authority, invoice.providerOrganizationId)
    );
  });
}
