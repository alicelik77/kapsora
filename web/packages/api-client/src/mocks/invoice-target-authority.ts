import type { StoredInvoice } from './data';
import { documentAuthority, documentOwnerAllowed } from './document-authority';
import type { MockApi, MockSession } from './handlers';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** Resolve the persisted target through invoice.manage's own current, app-eligible grants. */
export function invoiceAttachmentTarget(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  invoiceId: string,
): StoredInvoice | undefined {
  if (
    (session.app !== 'provider' && session.app !== 'backoffice') ||
    !UUID.test(session.account.actorId) ||
    session.account.actorId === '00000000-0000-0000-0000-000000000000'
  )
    return undefined;
  const invoice = api.world.invoices.find(
    (row) => row.tenantId === tenantId && row.id === invoiceId,
  );
  if (
    !invoice ||
    !UUID.test(invoice.providerOrganizationId) ||
    invoice.providerOrganizationId === '00000000-0000-0000-0000-000000000000'
  )
    return undefined;
  const grant = documentAuthority(api, session, tenantId, 'invoice.manage', true);
  return documentOwnerAllowed(grant, invoice.providerOrganizationId) ? invoice : undefined;
}
