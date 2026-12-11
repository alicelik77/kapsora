// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { useLedger, useProgramTypes } from './queries';

const { listLedger, listProgramTypes, tenant } = vi.hoisted(() => ({
  listLedger: vi.fn(),
  listProgramTypes: vi.fn(),
  tenant: { value: 'tenant-a' },
}));

vi.mock('@kapsora/auth', () => ({ useTenantId: () => tenant.value }));
vi.mock('../api', () => ({
  useOps: () => ({ entitlements: { listLedger }, benefit: { listProgramTypes } }),
}));

describe('ledger query', () => {
  it('waits for an account and clears prior account movements during a switch', async () => {
    let finishSecond!: (value: unknown) => void;
    listLedger.mockImplementation((_tenant: string, account: string) =>
      account === 'account-a'
        ? Promise.resolve({ items: [{ id: 'movement-a' }] })
        : new Promise((resolve) => {
            finishSecond = resolve;
          }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result, rerender } = renderHook(
      ({ accountId }) => useLedger(accountId, { limit: 20 }),
      { initialProps: { accountId: '' }, wrapper },
    );
    expect(listLedger).not.toHaveBeenCalled();

    rerender({ accountId: 'account-a' });
    await waitFor(() => expect(result.current.data?.items[0]?.id).toBe('movement-a'));
    rerender({ accountId: 'account-b' });
    expect(result.current.isPending).toBe(true);
    expect(result.current.data).toBeUndefined();
    await waitFor(() =>
      expect(listLedger).toHaveBeenCalledWith('tenant-a', 'account-b', { limit: 20 }),
    );
    finishSecond({ items: [{ id: 'movement-b' }] });
    await waitFor(() => expect(result.current.data?.items[0]?.id).toBe('movement-b'));
    client.clear();
  });
});

describe('program type catalog query', () => {
  it('does not show the previous tenant catalog while the new tenant loads', async () => {
    tenant.value = 'tenant-a';
    let finishSecond!: (value: unknown) => void;
    listProgramTypes.mockImplementation((tenantId: string) =>
      tenantId === 'tenant-a'
        ? Promise.resolve([{ code: 'TYPE_A', displayName: 'Type A' }])
        : new Promise((resolve) => {
            finishSecond = resolve;
          }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result, rerender } = renderHook(() => useProgramTypes(), { wrapper });
    await waitFor(() => expect(result.current.data?.[0]?.code).toBe('TYPE_A'));

    tenant.value = 'tenant-b';
    rerender();
    expect(result.current.isPending).toBe(true);
    expect(result.current.data).toBeUndefined();
    await waitFor(() => expect(listProgramTypes).toHaveBeenCalledWith('tenant-b'));
    finishSecond([{ code: 'TYPE_B', displayName: 'Type B' }]);
    await waitFor(() => expect(result.current.data?.[0]?.code).toBe('TYPE_B'));
    client.clear();
    tenant.value = 'tenant-a';
  });
});
