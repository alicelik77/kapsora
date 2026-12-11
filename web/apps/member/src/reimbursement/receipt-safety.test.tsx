import { useTenantId } from '@kapsora/auth';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useOps } from '../services';
import { useDocument, useMyReimbursements } from './queries';
import { receiptReadyForSubmission } from './words';

vi.mock('@kapsora/auth', () => ({ useTenantId: vi.fn() }));
vi.mock('../services', () => ({ useOps: vi.fn() }));

const DOCUMENT_ID = '00000000-0000-4000-8000-000000000001';

afterEach(() => vi.clearAllMocks());

describe('draft receipt submission guard', () => {
  it('requires a document and a successful, settled clean read', () => {
    const base = {
      documentId: DOCUMENT_ID,
      scanStatus: 'CLEAN',
      isSuccess: true,
      isFetching: false,
    };
    expect(receiptReadyForSubmission(base)).toBe(true);
    expect(receiptReadyForSubmission({ ...base, documentId: null })).toBe(false);
    expect(receiptReadyForSubmission({ ...base, scanStatus: null })).toBe(false);
    expect(receiptReadyForSubmission({ ...base, scanStatus: 'PENDING' })).toBe(false);
    expect(receiptReadyForSubmission({ ...base, scanStatus: 'INFECTED' })).toBe(false);
    expect(receiptReadyForSubmission({ ...base, isSuccess: false })).toBe(false);
    expect(receiptReadyForSubmission({ ...base, isFetching: true })).toBe(false);
  });

  it('rejects cached CLEAN when a document refresh fails', async () => {
    vi.mocked(useTenantId).mockReturnValue('tenant-1');
    const get = vi
      .fn()
      .mockResolvedValueOnce({ data: { scanStatus: 'CLEAN' } })
      .mockRejectedValueOnce(new Error('read failed'));
    vi.mocked(useOps).mockReturnValue({ documents: { get } } as never);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(() => useDocument(DOCUMENT_ID), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.data.scanStatus).toBe('CLEAN');

    await act(async () => {
      await result.current.refetch();
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.data?.data.scanStatus).toBe('CLEAN');
    expect(
      receiptReadyForSubmission({
        documentId: DOCUMENT_ID,
        scanStatus: result.current.data?.data.scanStatus ?? null,
        isSuccess: result.current.isSuccess,
        isFetching: result.current.isFetching,
      }),
    ).toBe(false);
    client.clear();
  });
});

it('keeps the first reimbursement page while loading the next opaque cursor', async () => {
  vi.mocked(useTenantId).mockReturnValue('tenant-1');
  const list = vi
    .fn()
    .mockResolvedValueOnce({ items: [{ id: 'first' }], nextCursor: 'opaque-next' })
    .mockResolvedValueOnce({ items: [{ id: 'second' }], nextCursor: null });
  vi.mocked(useOps).mockReturnValue({ billing: { myReimbursements: list } } as never);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(() => useMyReimbursements(), { wrapper });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(1));
  expect(result.current.hasNextPage).toBe(true);
  await act(async () => {
    await result.current.fetchNextPage();
  });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(2));
  expect(result.current.data?.pages.flatMap((page) => page.items.map((item) => item.id))).toEqual([
    'first',
    'second',
  ]);
  expect(list).toHaveBeenNthCalledWith(1, 'tenant-1', undefined, undefined);
  expect(list).toHaveBeenNthCalledWith(2, 'tenant-1', undefined, 'opaque-next');
  client.clear();
});
