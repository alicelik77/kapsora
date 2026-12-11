import { useTenantId } from '@kapsora/auth';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';

import { useClaimsOfCase } from '../claims/queries';
import { useOps } from '../services';
import { useCases } from './queries';

vi.mock('@kapsora/auth', () => ({ useTenantId: vi.fn() }));
vi.mock('../services', () => ({ useOps: vi.fn() }));

afterEach(() => vi.clearAllMocks());

function queryWrapper() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { client, wrapper };
}

it('keeps case pages separate by status and uses the opaque next cursor', async () => {
  vi.mocked(useTenantId).mockReturnValue('tenant-1');
  const listCases = vi
    .fn()
    .mockResolvedValueOnce({ items: [{ id: 'open-1' }], nextCursor: 'opaque-case-cursor' })
    .mockResolvedValueOnce({ items: [{ id: 'open-2' }], nextCursor: null })
    .mockResolvedValueOnce({ items: [{ id: 'closed-1' }], nextCursor: null });
  vi.mocked(useOps).mockReturnValue({ health: { listCases } } as never);
  const { client, wrapper } = queryWrapper();
  const { result, rerender } = renderHook(({ status }) => useCases(status), {
    initialProps: { status: 'OPEN' },
    wrapper,
  });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(1));
  await act(async () => {
    await result.current.fetchNextPage();
  });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(2));
  expect(result.current.data?.pages.flatMap((page) => page.items.map((item) => item.id))).toEqual([
    'open-1',
    'open-2',
  ]);
  rerender({ status: 'CLOSED' });
  await waitFor(() => expect(result.current.data?.pages[0]?.items[0]?.id).toBe('closed-1'));
  expect(listCases).toHaveBeenNthCalledWith(1, 'tenant-1', { limit: 50, status: 'OPEN' });
  expect(listCases).toHaveBeenNthCalledWith(2, 'tenant-1', {
    limit: 50,
    status: 'OPEN',
    cursor: 'opaque-case-cursor',
  });
  expect(listCases).toHaveBeenNthCalledWith(3, 'tenant-1', { limit: 50, status: 'CLOSED' });
  client.clear();
});

it('does not read restricted claims and paginates permitted case claims', async () => {
  vi.mocked(useTenantId).mockReturnValue('tenant-1');
  const list = vi
    .fn()
    .mockResolvedValueOnce({ items: [{ id: 'claim-1' }], nextCursor: 'opaque-claim-cursor' })
    .mockResolvedValueOnce({ items: [{ id: 'claim-2' }], nextCursor: null });
  vi.mocked(useOps).mockReturnValue({ claims: { list } } as never);
  const { client, wrapper } = queryWrapper();
  const { result, rerender } = renderHook(({ allowed }) => useClaimsOfCase('case-1', allowed), {
    initialProps: { allowed: false },
    wrapper,
  });
  expect(list).not.toHaveBeenCalled();
  rerender({ allowed: true });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(1));
  await act(async () => {
    await result.current.fetchNextPage();
  });
  await waitFor(() => expect(result.current.data?.pages).toHaveLength(2));
  expect(result.current.data?.pages.flatMap((page) => page.items.map((item) => item.id))).toEqual([
    'claim-1',
    'claim-2',
  ]);
  expect(list).toHaveBeenNthCalledWith(1, 'tenant-1', { caseId: 'case-1', limit: 50 });
  expect(list).toHaveBeenNthCalledWith(2, 'tenant-1', {
    caseId: 'case-1',
    limit: 50,
    cursor: 'opaque-claim-cursor',
  });
  client.clear();
});
