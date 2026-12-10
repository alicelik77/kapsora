// @vitest-environment jsdom
import { ApiError, type HealthAccessLogQuery } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { SessionProvider } from '@kapsora/auth';
import { initI18n } from '@kapsora/i18n';
import { QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { createServices, ServicesProvider } from '../api';
import { AccessLogTab } from './AccessLogTab';

const { api, server } = createMockServer();
const password = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('en');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

async function setup(
  personId: string,
  configure?: (services: ReturnType<typeof createServices>) => void,
) {
  const services = createServices({ baseUrl: 'http://mock.test' });
  await services.store.login('admin.a', password);
  configure?.(services);
  const tree = (id: string) => (
    <ServicesProvider services={services}>
      <QueryClientProvider client={services.queryClient}>
        <SessionProvider store={services.store}>
          <AccessLogTab personId={id} />
        </SessionProvider>
      </QueryClientProvider>
    </ServicesProvider>
  );
  const view = render(tree(personId));
  return { services, view, show: (id: string) => view.rerender(tree(id)), user: userEvent.setup() };
}

it('loads over 100 equal-time events, deduplicates a boundary row, and stops at a repeated cursor', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  const events = Array.from({ length: 101 }, (_, i) => ({
    ...seed,
    id: `00000000-0000-4000-8000-${String(i).padStart(12, '0')}`,
    occurredAt: seed.occurredAt,
  }));
  let read!: ReturnType<typeof vi.spyOn>;
  const { user } = await setup(personId, (services) => {
    read = vi
      .spyOn(services.ops.health, 'listAccessLog')
      .mockResolvedValueOnce({ items: events.slice(0, 100), nextCursor: 'older' })
      .mockResolvedValueOnce({ items: [events[99]!, events[100]!], nextCursor: 'older' });
  });
  await waitFor(() => expect(screen.getAllByTestId('access-log-row')).toHaveLength(100));
  await user.click(screen.getByTestId('access-log-load-older'));
  await waitFor(() => expect(screen.getAllByTestId('access-log-row')).toHaveLength(101));
  expect(screen.queryByTestId('access-log-end')).toBeNull();
  expect(
    screen.getByText('History could not continue. Retry to check for older events.'),
  ).toBeTruthy();
  expect(read.mock.calls.at(-1)?.[1]).toEqual({ personId, limit: 100, cursor: 'older' });
});

it('retains earlier rows on continuation error and retries the same cursor', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  let read!: ReturnType<typeof vi.spyOn>;
  let failed = false;
  const { user } = await setup(personId, (services) => {
    const original = services.ops.health.listAccessLog.bind(services.ops.health);
    read = vi.spyOn(services.ops.health, 'listAccessLog');
    read.mockImplementation((tenant: string, query: HealthAccessLogQuery) => {
      if (!query.cursor) return Promise.resolve({ items: [seed], nextCursor: 'older' });
      if (!failed) {
        failed = true;
        return Promise.reject(new Error('temporary'));
      }
      return original(tenant, { personId, limit: 100 });
    });
  });
  await screen.findByTestId('access-log-load-older');
  await user.click(screen.getByTestId('access-log-load-older'));
  await screen.findByTestId('access-log-retry');
  expect(screen.getAllByTestId('access-log-row')).toHaveLength(1);
  await user.click(screen.getByTestId('access-log-retry'));
  await waitFor(() => expect(screen.queryByTestId('access-log-retry')).toBeNull());
  expect(
    read.mock.calls.filter(([, query]: [string, HealthAccessLogQuery]) => query.cursor === 'older'),
  ).toHaveLength(2);
});

it('hides rows on permission loss and on a server refusal after a cached page', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  let read!: ReturnType<typeof vi.spyOn>;
  const { services, user } = await setup(personId, (services) => {
    read = vi
      .spyOn(services.ops.health, 'listAccessLog')
      .mockResolvedValueOnce({ items: [seed], nextCursor: 'older' })
      .mockRejectedValueOnce(
        new ApiError({
          type: 'about:blank',
          title: 'Denied',
          status: 403,
          code: 'PERMISSION_DENIED',
          traceId: 'test-trace',
        }),
      );
  });
  await screen.findByTestId('access-log-load-older');
  await user.click(screen.getByTestId('access-log-load-older'));
  await waitFor(() => expect(screen.queryAllByTestId('access-log-row')).toHaveLength(0));
  const count = read.mock.calls.length;
  act(() =>
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        permissions: state.activeTenant!.permissions.filter((p) => p !== 'audit.read'),
      },
    })),
  );
  expect(screen.queryAllByTestId('access-log-row')).toHaveLength(0);
  expect(read).toHaveBeenCalledTimes(count);
});

it('shows no old-person rows while a new person is pending and ignores the late old response', async () => {
  const oldPerson = api.world.healthAccessEvents[0]!.personId!;
  const newPerson = '00000000-0000-4000-8000-999999999999';
  const seed = api.world.healthAccessEvents[0]!;
  let resolveOld!: (value: { items: (typeof seed)[]; nextCursor: null }) => void;
  const { show } = await setup(oldPerson, (services) => {
    vi.spyOn(services.ops.health, 'listAccessLog').mockImplementation(
      (_tenant: string, query?: HealthAccessLogQuery) =>
        query?.personId === oldPerson
          ? new Promise((resolve) => {
              resolveOld = resolve;
            })
          : Promise.resolve({
              items: [{ ...seed, personId: newPerson, reasonText: 'new-person-only' }],
              nextCursor: null,
            }),
    );
  });
  await waitFor(() => expect(resolveOld).toBeTypeOf('function'));
  show(newPerson);
  expect(screen.queryAllByTestId('access-log-row')).toHaveLength(0);
  await screen.findByText('new-person-only');
  await act(async () =>
    resolveOld({ items: [{ ...seed, reasonText: 'old-person-only' }], nextCursor: null }),
  );
  expect(screen.queryByText('old-person-only')).toBeNull();
  expect(screen.getAllByTestId('access-log-row')).toHaveLength(1);
});

it('clears history and fetches from page one when the same actor scope changes away and back', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  let read!: ReturnType<typeof vi.spyOn>;
  const { services } = await setup(personId, (app) => {
    let version = 0;
    read = vi.spyOn(app.ops.health, 'listAccessLog').mockImplementation(async () => ({
      items: [{ ...seed, reasonText: `scope-${++version}` }],
      nextCursor: null,
    }));
  });
  await screen.findByText('scope-1');
  const originalScopes = services.store.getState().activeTenant!.scopes ?? [];
  act(() =>
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        scopes: [{ type: 'ORGANIZATION', id: '00000000-0000-4000-8000-999999999999' }],
      },
    })),
  );
  expect(screen.queryByText('scope-1')).toBeNull();
  await screen.findByText('scope-2');
  act(() =>
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        scopes: originalScopes,
      },
    })),
  );
  expect(screen.queryByText('scope-2')).toBeNull();
  await screen.findByText('scope-3');
  expect(read.mock.calls.map(([, query]: [string, HealthAccessLogQuery]) => query)).toEqual([
    { personId, limit: 100 },
    { personId, limit: 100 },
    { personId, limit: 100 },
  ]);
});

it('suppresses a late read from an earlier grant context', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  let resolveOld!: (value: { items: (typeof seed)[]; nextCursor: null }) => void;
  let calls = 0;
  const { services } = await setup(personId, (app) => {
    vi.spyOn(app.ops.health, 'listAccessLog').mockImplementation(() => {
      calls += 1;
      return calls === 1
        ? new Promise((resolve) => {
            resolveOld = resolve;
          })
        : Promise.resolve({ items: [{ ...seed, reasonText: 'new-context' }], nextCursor: null });
    });
  });
  await waitFor(() => expect(resolveOld).toBeTypeOf('function'));
  act(() =>
    services.store.setState((state) => ({
      activeTenant: {
        ...state.activeTenant!,
        scopes: [{ type: 'ORGANIZATION', id: '00000000-0000-4000-8000-999999999999' }],
      },
    })),
  );
  await screen.findByText('new-context');
  await act(async () =>
    resolveOld({ items: [{ ...seed, reasonText: 'old-context' }], nextCursor: null }),
  );
  expect(screen.queryByText('old-context')).toBeNull();
  expect(screen.getAllByTestId('access-log-row')).toHaveLength(1);
});

it('retries an initial failure and reports a later refresh failure without losing visible rows', async () => {
  const personId = api.world.healthAccessEvents[0]!.personId!;
  const seed = api.world.healthAccessEvents[0]!;
  let calls = 0;
  const { services, user } = await setup(personId, (app) => {
    vi.spyOn(app.ops.health, 'listAccessLog').mockImplementation(() => {
      calls += 1;
      return calls === 1 || calls === 3
        ? Promise.reject(new Error('temporary'))
        : Promise.resolve({ items: [seed], nextCursor: null });
    });
  });
  await user.click(await screen.findByRole('button', { name: 'Retry' }));
  await screen.findByTestId('access-log-row');
  await act(async () => {
    await services.queryClient.invalidateQueries({ queryKey: ['person-access-log'] });
  });
  expect(screen.getAllByTestId('access-log-row')).toHaveLength(1);
  await user.click(await screen.findByTestId('access-log-retry'));
  await waitFor(() => expect(screen.queryByTestId('access-log-retry')).toBeNull());
  expect(screen.getAllByTestId('access-log-row')).toHaveLength(1);
});
