import type { CreateExport } from '@kapsora/api-client';
import type {
  BatchListQuery,
  CreateBatch,
  CreateInvoice,
  EarningsQuery,
  InvoiceListQuery,
  PatchInvoiceDraft,
  PutBatchInvoices,
  PutInvoiceAllocations,
} from '@kapsora/api-client';
import { useTenantId } from '@kapsora/auth';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { useOps } from '../services';

/**
 * The provider's money: what it earned, the invoice it enters against that, the batch it
 * sends. Every read is scoped by the server to the provider's own organization; every
 * figure is the server's string and nothing here adds two of them.
 */

export function useEarnings(
  providerId: string | null,
  query: EarningsQuery,
  enabled = true,
  context = '',
) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'earnings', providerId, query, context],
    queryFn: () => ops.billing.earnings(tenantId, providerId!, query),
    enabled: enabled && providerId !== null,
    ...(context ? { staleTime: 0 } : {}),
  });
}

export function useInvoices(query: InvoiceListQuery) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'invoices', query],
    queryFn: () => ops.billing.listInvoices(tenantId, { limit: 100, ...query }),
  });
}

/** Complete provider-context invoice payer references, separate from directory reads. */
export function useInvoicePayerOptions(
  providerId: string | null,
  enabled: boolean,
  context: string,
) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'invoice-payer-options', providerId, context],
    enabled: enabled && providerId !== null,
    retry: false,
    staleTime: 0,
    queryFn: async () => {
      const choices = new Map<string, { id: string; displayName: string }>();
      const seenCursors = new Set<string>();
      let cursor: string | undefined;
      do {
        const page = await ops.billing.listInvoicePayerOptions(tenantId, providerId!, {
          limit: 100,
          ...(cursor ? { cursor } : {}),
        });
        for (const item of page.items) choices.set(item.id, item);
        cursor = page.nextCursor ?? undefined;
        if (cursor && seenCursors.has(cursor))
          throw new Error('Repeated invoice payer option cursor');
        if (cursor) seenCursors.add(cursor);
      } while (cursor);
      return [...choices.values()];
    },
  });
}

/** Cursor pages for the draft batch picker; the page size is only a transport bound. */
export function useBatchInvoiceCandidates(
  batchId: string,
  providerId: string | null,
  enabled: boolean,
) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useInfiniteQuery({
    queryKey: ['provider', tenantId, 'billing', 'batch-invoice-candidates', providerId, batchId],
    initialPageParam: '' as string,
    retry: false,
    enabled: enabled && providerId !== null,
    queryFn: ({ pageParam }) =>
      ops.billing.listBatchInvoiceCandidates(tenantId, batchId, {
        pageSize: 100,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
}

export function useInvoice(invoiceId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'invoice', invoiceId],
    queryFn: () => ops.billing.getInvoice(tenantId, invoiceId!),
    enabled: invoiceId !== null,
  });
}

export function useInvoiceChain(invoiceId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'invoice-chain', invoiceId],
    queryFn: () => ops.billing.invoiceChain(tenantId, invoiceId!),
    enabled: invoiceId !== null,
  });
}

function useInvalidateBilling() {
  const client = useQueryClient();
  const tenantId = useTenantId();
  return () => client.invalidateQueries({ queryKey: ['provider', tenantId, 'billing'] });
}

export function useCreateInvoice() {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: (body: CreateInvoice) => ops.billing.createInvoice(tenantId, body),
    onSuccess: () => invalidate(),
  });
}

export function usePatchInvoice(invoiceId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: ({ etag, body }: { etag: string; body: PatchInvoiceDraft }) =>
      ops.billing.patchInvoiceDraft(tenantId, invoiceId, etag, body),
    onSuccess: () => invalidate(),
  });
}

export function usePutAllocations(invoiceId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: ({ etag, body }: { etag: string; body: PutInvoiceAllocations }) =>
      ops.billing.putInvoiceAllocations(tenantId, invoiceId, etag, body),
    onSuccess: () => invalidate(),
  });
}

export function useSubmitInvoice(invoiceId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: (etag: string) => ops.billing.submitInvoice(tenantId, invoiceId, etag),
    onSuccess: () => invalidate(),
  });
}

export function useCancelInvoice(invoiceId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: (etag: string) => ops.billing.cancelInvoice(tenantId, invoiceId, etag),
    onSuccess: () => invalidate(),
  });
}

export function useBatches(query: BatchListQuery) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'batches', query],
    queryFn: () => ops.billing.listBatches(tenantId, { limit: 100, ...query }),
  });
}

/** A complete advisory set; each server page is bounded and duplicate matches collapse by id. */
export function useBatchPayerOptions(providerId: string | null, enabled: boolean, context: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'batch-payer-options', providerId, context],
    enabled: enabled && providerId !== null,
    retry: false,
    staleTime: 0,
    queryFn: async () => {
      const choices = new Map<string, { id: string; displayName: string }>();
      const seenCursors = new Set<string>();
      let cursor: string | undefined;
      do {
        const page = await ops.billing.listBatchPayerOptions(tenantId, providerId!, {
          limit: 100,
          ...(cursor ? { cursor } : {}),
        });
        for (const item of page.items) choices.set(item.id, item);
        cursor = page.nextCursor ?? undefined;
        if (cursor && seenCursors.has(cursor)) throw new Error('Repeated payer option cursor');
        if (cursor) seenCursors.add(cursor);
      } while (cursor);
      return [...choices.values()];
    },
  });
}

export function useBatch(batchId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'batch', batchId],
    queryFn: () => ops.billing.getBatch(tenantId, batchId!),
    enabled: batchId !== null,
  });
}

export function useBatchSummary(batchId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'batch-summary', batchId],
    queryFn: () => ops.billing.getBatchSummary(tenantId, batchId!),
    enabled: batchId !== null,
  });
}

export function useCreateBatch() {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: (body: CreateBatch) => ops.billing.createBatch(tenantId, body),
    onSuccess: () => invalidate(),
  });
}

export function usePutBatchInvoices(batchId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: ({ etag, body }: { etag: string; body: PutBatchInvoices }) =>
      ops.billing.putBatchInvoices(tenantId, batchId, etag, body),
    onSuccess: () => invalidate(),
  });
}

export function useSubmitBatch(batchId: string) {
  const ops = useOps();
  const tenantId = useTenantId();
  const invalidate = useInvalidateBilling();
  return useMutation({
    mutationFn: (etag: string) => ops.billing.submitBatch(tenantId, batchId, etag),
    onSuccess: () => invalidate(),
  });
}

/** Cari ekstre: the provider's own figures for a period, as the database keeps them. */
export function useStatement(
  providerId: string | null,
  query: { periodFrom: string; periodTo: string; currencyCode?: string },
) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'statement', providerId, query],
    queryFn: () => ops.report.statement(tenantId, providerId!, query),
    enabled: providerId !== null && query.periodFrom !== '' && query.periodTo !== '',
  });
}

const EXPORT_POLL_MS = 3_000;

export function useCreateStatementExport() {
  const ops = useOps();
  const tenantId = useTenantId();
  return useMutation({
    mutationFn: (body: CreateExport) => ops.report.createExport(tenantId, body),
  });
}

/** The export just asked for, re-read while the worker is still rendering it. */
export function useStatementExport(exportId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  return useQuery({
    queryKey: ['provider', tenantId, 'billing', 'export', exportId],
    queryFn: () => ops.report.getExport(tenantId, exportId!),
    enabled: exportId !== null,
    refetchInterval: (q) => {
      const status = q.state.data?.data.status;
      return status === 'QUEUED' || status === 'RUNNING' ? EXPORT_POLL_MS : false;
    },
  });
}

export function useDownloadStatementExport(exportId: string | null) {
  const ops = useOps();
  const tenantId = useTenantId();
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: { purposeCode?: string; reasonText?: string }) =>
      ops.report.downloadExport(tenantId, exportId!, body),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: ['provider', tenantId, 'billing', 'export', exportId] }),
  });
}
