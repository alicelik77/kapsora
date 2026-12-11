// @vitest-environment jsdom
import '@testing-library/jest-dom/vitest';
import type { InvoiceListQuery } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  window.scrollTo = vi.fn();
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  api.reset();
});
afterAll(() => server.close());

async function open(
  path = '/billing/invoices',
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

describe('provider invoice list navigation', () => {
  it('resolves a selected creator name after opening a filtered URL', async () => {
    const actorId = '11111111-1111-4111-8111-111111111111';
    const queries: string[] = [];
    await open(`/billing/invoices?creatorId=${actorId}`, (services) => {
      vi.spyOn(services.ops.billing, 'listInvoiceCreators').mockImplementation(
        async (_tenant, query) => {
          queries.push(query?.q ?? '');
          return query?.q === actorId
            ? { items: [{ actorId, displayName: 'Ayşe Demir' }] }
            : { items: [] };
        },
      );
    });
    await waitFor(() =>
      expect(screen.getByRole('combobox', { name: 'Oluşturan' })).toHaveValue(actorId),
    );
    expect(await screen.findByRole('option', { name: 'Ayşe Demir' })).toBeInTheDocument();
    expect(queries).toContain(actorId);
  });
  it('filters by tenant calendar day and a searched creator, then resets the page cursor', async () => {
    const seen: InvoiceListQuery[] = [];
    const { user, history } = await open(
      '/billing/invoices?status=DRAFT&cursor=cursor-one',
      (services) => {
        const original = services.ops.billing.listInvoices.bind(services.ops.billing);
        vi.spyOn(services.ops.billing, 'listInvoices').mockImplementation((tenant, query) => {
          seen.push(query ?? {});
          const firstPageQuery = { ...query };
          delete firstPageQuery.cursor;
          return original(tenant, firstPageQuery);
        });
        vi.spyOn(services.ops.billing, 'listInvoiceCreators').mockResolvedValue({
          items: [{ actorId: '11111111-1111-4111-8111-111111111111', displayName: 'Ayşe Demir' }],
        });
      },
    );
    fireEvent.change(screen.getByLabelText('Oluşturma tarihi başlangıcı'), {
      target: { value: '2026-11-10' },
    });
    await waitFor(() => expect(history.location.search).toContain('createdDateFrom=2026-11-10'));
    fireEvent.change(screen.getByLabelText('Oluşturma tarihi bitişi'), {
      target: { value: '2026-11-11' },
    });
    await waitFor(() => expect(history.location.search).toContain('createdDateTo=2026-11-11'));
    await screen.findByRole('option', { name: 'Ayşe Demir' });
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Oluşturan' }),
      '11111111-1111-4111-8111-111111111111',
    );
    await waitFor(() =>
      expect(
        seen.some(
          (query) =>
            query.createdDateFrom === '2026-11-10' &&
            query.createdDateTo === '2026-11-11' &&
            query.creatorId === '11111111-1111-4111-8111-111111111111' &&
            query.status === 'DRAFT' &&
            !query.cursor,
        ),
      ).toBe(true),
    );
    expect(history.location.search).toContain('creatorId=11111111-1111-4111-8111-111111111111');
  });
  it('opens the next page and returns to the first page', async () => {
    const seenCursors: Array<string | undefined> = [];
    const { user } = await open('/billing/invoices', (services) => {
      const original = services.ops.billing.listInvoices.bind(services.ops.billing);
      vi.spyOn(services.ops.billing, 'listInvoices').mockImplementation(async (tenant, query) => {
        seenCursors.push(query?.cursor);
        const firstPageQuery = { ...query };
        delete firstPageQuery.cursor;
        const page = await original(tenant, firstPageQuery);
        return {
          ...page,
          items: page.items.slice(0, 1),
          nextCursor: query?.cursor ? null : 'cursor-one',
        };
      });
    });
    await user.click(screen.getByTestId('invoice-next'));
    await waitFor(() => expect(seenCursors.includes('cursor-one')).toBe(true));
    expect(screen.getByTestId('invoice-previous')).toBeEnabled();
    await user.click(screen.getByTestId('invoice-previous'));
    await waitFor(() => expect(screen.getByTestId('invoice-previous')).toBeDisabled());
  });

  it('resets the cursor when changing status and restores the prior filter on browser back', async () => {
    const { history } = await open(
      '/billing/invoices?status=DRAFT&cursor=cursor-one',
      (services) => {
        const original = services.ops.billing.listInvoices.bind(services.ops.billing);
        vi.spyOn(services.ops.billing, 'listInvoices').mockImplementation((tenant, query) => {
          const firstPageQuery = { ...query };
          delete firstPageQuery.cursor;
          return original(tenant, firstPageQuery);
        });
      },
    );
    const select = screen.getByRole('combobox', { name: /Durum/ });
    expect(select).toHaveValue('DRAFT');
    fireEvent.change(select, { target: { value: 'SUBMITTED' } });
    await waitFor(() => expect(select).toHaveValue('SUBMITTED'));
    expect(history.location.search).toBe('?status=SUBMITTED');
    await act(async () => {
      history.back();
    });
    await waitFor(() => expect(select).toHaveValue('DRAFT'));
    expect(history.location.search).toBe('?status=DRAFT&cursor=cursor-one');
  });

  it('drops invalid URL status and cursor values', async () => {
    let seenQuery: InvoiceListQuery | undefined;
    await open('/billing/invoices?status=OTHER&cursor=%25bad', (services) => {
      const original = services.ops.billing.listInvoices.bind(services.ops.billing);
      vi.spyOn(services.ops.billing, 'listInvoices').mockImplementation((tenant, query) => {
        seenQuery = query;
        return original(tenant, query);
      });
    });
    expect(screen.getByRole('combobox', { name: /Durum/ })).toHaveValue('');
    expect(seenQuery).toMatchObject({ limit: 100 });
    expect(seenQuery?.status).toBeUndefined();
    expect(seenQuery?.cursor).toBeUndefined();
  });

  it('offers retry when the list request fails', async () => {
    const services = createServices({ baseUrl: 'http://mock.test' });
    const original = services.ops.billing.listInvoices.bind(services.ops.billing);
    const list = vi
      .spyOn(services.ops.billing, 'listInvoices')
      .mockRejectedValueOnce(new Error('temporary failure'))
      .mockImplementation(original);
    const history = createMemoryHistory({ initialEntries: ['/billing/invoices'] });
    render(<App services={services} history={history} />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText(/Kullan.c. ad./), 'billing.a');
    await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
    await user.click(screen.getByRole('button', { name: /Giri.* yap/ }));
    await user.click(await screen.findByTestId('invoice-retry'));
    await screen.findByTestId('invoice-table');
    expect(list.mock.calls.length).toBeGreaterThanOrEqual(2);
  });

  it('clears a filter from the filtered empty state', async () => {
    const { history, user } = await open('/billing/invoices?status=CANCELLED', (services) => {
      const original = services.ops.billing.listInvoices.bind(services.ops.billing);
      vi.spyOn(services.ops.billing, 'listInvoices').mockImplementation(async (tenant, query) => {
        const status = query?.status;
        const unfilteredQuery = { ...query };
        delete unfilteredQuery.status;
        const page = await original(tenant, unfilteredQuery);
        return status ? { ...page, items: [], nextCursor: null } : page;
      });
    });
    await user.click(await screen.findByTestId('invoice-clear-filter'));
    await waitFor(() => expect(history.location.search).toBe(''));
    await screen.findByTestId('invoice-table');
  });
});
