// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import type { Claim, ClaimPage } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const PASSWORD = 'demo parola 2026 kapsora';
const first = {
  id: '11111111-1111-4111-8111-111111111111',
  reference: 'CLM-FIRST',
  personId: '11111111-1111-4111-8111-111111111112',
  status: 'DRAFT',
  serviceDateFrom: '2026-11-01',
  serviceDateTo: '2026-11-01',
  currentVersionNo: 1,
  lines: [],
} as unknown as Claim;
const second = { ...first, id: '22222222-2222-4222-8222-222222222222', reference: 'CLM-SECOND' };
const page = (items: Claim[], nextCursor: string | null = null): ClaimPage => ({
  items,
  nextCursor,
});

beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
  vi.stubGlobal('matchMedia', undefined);
});
afterAll(() => server.close());

async function open(
  path = '/claims',
  setup?: (services: ReturnType<typeof createServices>) => void,
) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  setup?.(services);
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'billing.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
  await screen.findByRole('combobox', { name: /Durum/ });
  return { services, history, user };
}

describe('provider claim list', () => {
  it('navigates cursor pages and resets the cursor when status changes', async () => {
    const seen: Array<{ status?: string; cursor?: string; limit?: number }> = [];
    const { history, user } = await open('/claims', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
        seen.push(query ?? {});
        return query?.cursor ? page([second]) : page([first], 'cursor-one');
      });
    });
    expect(await screen.findByText('CLM-FIRST')).toBeInTheDocument();
    await user.click(screen.getByTestId('claim-next'));
    expect(await screen.findByText('CLM-SECOND')).toBeInTheDocument();
    expect(screen.queryByText('CLM-FIRST')).not.toBeInTheDocument();
    expect(seen).toContainEqual({ limit: 50, cursor: 'cursor-one' });
    await user.click(screen.getByTestId('claim-previous'));
    expect(await screen.findByText('CLM-FIRST')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('combobox', { name: /Durum/ }), {
      target: { value: 'APPROVED' },
    });
    await waitFor(() => expect(history.location.search).toBe('?status=APPROVED'));
    expect(seen.at(-1)).toMatchObject({ status: 'APPROVED', limit: 50 });
    expect(seen.at(-1)?.cursor).toBeUndefined();
  });

  it('keeps the last loaded page identified after a later-page failure, then retries', async () => {
    let secondAttempts = 0;
    const { user } = await open('/claims', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
        if (!query?.cursor) return page([first], 'cursor-one');
        secondAttempts++;
        if (secondAttempts === 1) throw new Error('temporary failure');
        return page([second]);
      });
    });
    expect(await screen.findByText('CLM-FIRST')).toBeInTheDocument();
    await user.click(screen.getByTestId('claim-next'));
    expect(await screen.findByTestId('claim-retained-notice')).toBeInTheDocument();
    expect(screen.getByText('CLM-FIRST')).toBeInTheDocument();
    expect(screen.getByTestId('claim-previous')).toBeEnabled();
    await user.click(screen.getByTestId('claim-retry'));
    expect(await screen.findByText('CLM-SECOND')).toBeInTheDocument();
    expect(screen.queryByTestId('claim-retained-notice')).not.toBeInTheDocument();
  });

  it('offers first-load retry and clear-filter recovery', async () => {
    let calls = 0;
    const { history, user } = await open('/claims?status=CANCELLED', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
        calls++;
        if (calls === 1) throw new Error('temporary failure');
        return query?.status ? page([]) : page([first]);
      });
    });
    await user.click(await screen.findByTestId('claim-retry'));
    await user.click(await screen.findByTestId('claim-clear-filter'));
    await waitFor(() => expect(history.location.search).toBe(''));
    expect(await screen.findByText('CLM-FIRST')).toBeInTheDocument();
  });

  it('does not reuse an unfiltered page after a filtered read fails', async () => {
    const { user } = await open('/claims', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
        if (query?.status === 'REJECTED') throw new Error('temporary failure');
        return page([first]);
      });
    });
    expect(await screen.findByText('CLM-FIRST')).toBeInTheDocument();
    await user.selectOptions(screen.getByRole('combobox', { name: /Durum/ }), 'REJECTED');
    expect(await screen.findByTestId('claim-retry')).toBeInTheDocument();
    expect(screen.queryByText('CLM-FIRST')).not.toBeInTheDocument();
    expect(screen.queryByTestId('claim-retained-notice')).not.toBeInTheDocument();
  });

  it('rejects invalid search values and renders cards at narrow width', async () => {
    vi.stubGlobal(
      'matchMedia',
      vi.fn().mockReturnValue({
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      }),
    );
    const seen: Array<{ status?: string; cursor?: string }> = [];
    await open('/claims?status=OTHER&cursor=%25bad', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockImplementation(async (_tenant, query) => {
        seen.push(query ?? {});
        return page([first]);
      });
    });
    expect(await screen.findByTestId('claim-cards')).toBeInTheDocument();
    expect(screen.queryByTestId('claim-table')).not.toBeInTheDocument();
    expect(seen[0]?.status).toBeUndefined();
    expect(seen[0]?.cursor).toBeUndefined();
    expect(screen.getByRole('link', { name: /CLM-FIRST/ })).toBeInTheDocument();
  });
});

describe('the decided total', () => {
  it('prints the total a decided claim carries and a dash for one still undecided', async () => {
    const decided = {
      ...first,
      status: 'APPROVED',
      approvedTotal: '2000',
      payerTotal: '1800',
      memberTotal: '200',
      currencyCode: 'TRY',
    } as unknown as Claim;
    await open('/claims', (services) => {
      vi.spyOn(services.ops.claims, 'list').mockResolvedValue(page([decided, second]));
    });
    const table = await screen.findByTestId('claim-table');
    const totals = await within(table).findAllByTestId('claim-approved-total');
    expect(totals.map((cell) => cell.textContent)).toEqual(['2.000,00 TRY', '—']);
  });
});
