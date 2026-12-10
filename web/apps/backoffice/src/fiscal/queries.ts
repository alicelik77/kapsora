import type { FiscalInboxLink, FiscalReviewStatus } from '@kapsora/api-client';
import { useSession, useTenantId } from '@kapsora/auth';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { directoryContextKey, useOps } from '../api';

export function useFiscalInbox(reviewStatus?: FiscalReviewStatus, cursor?: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  return useQuery({
    queryKey: ['fiscal-inbox', tenantId, context, reviewStatus, cursor],
    queryFn: () =>
      ops.fiscal.list(tenantId, {
        ...(reviewStatus ? { reviewStatus } : {}),
        ...(cursor ? { cursor } : {}),
        limit: 50,
      }),
  });
}

export function useFiscalItem(inboxId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  return useQuery({
    queryKey: ['fiscal-inbox-item', tenantId, context, inboxId],
    queryFn: () => ops.fiscal.get(tenantId, inboxId),
  });
}

export function useFiscalInvoiceCandidates(
  inboxId: string,
  inboxVersion: number | undefined,
  cursor?: string,
  enabled = true,
) {
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  return useQuery({
    queryKey: ['fiscal-invoice-candidates', tenantId, context, inboxId, inboxVersion, cursor],
    queryFn: () =>
      ops.fiscal.invoiceCandidates(tenantId, inboxId, {
        limit: 20,
        ...(cursor ? { cursor } : {}),
      }),
    enabled: enabled && inboxVersion !== undefined,
    retry: false,
  });
}

export function useFiscalImport() {
  const ops = useOps();
  const tenantId = useTenantId();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: { documentId: string; providerOrganizationId: string }) =>
      ops.fiscal.importItem(tenantId, body),
    onSuccess: () => client.invalidateQueries({ queryKey: ['fiscal-inbox', tenantId] }),
  });
}

export function useFiscalAssociation(inboxId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const client = useQueryClient();
  const invalidate = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ['fiscal-inbox-item', tenantId] }),
      client.invalidateQueries({ queryKey: ['fiscal-inbox', tenantId] }),
      client.invalidateQueries({ queryKey: ['fiscal-invoice-candidates', tenantId] }),
    ]);
  };
  const link = useMutation({
    mutationFn: ({ etag, body }: { etag: string; body: FiscalInboxLink }) =>
      ops.fiscal.linkInvoice(tenantId, inboxId, etag, body),
    onSuccess: invalidate,
  });
  const unlink = useMutation({
    mutationFn: ({ etag, invoiceVersion }: { etag: string; invoiceVersion: number }) =>
      ops.fiscal.unlinkInvoice(tenantId, inboxId, etag, invoiceVersion),
    onSuccess: invalidate,
  });
  return { link, unlink };
}
