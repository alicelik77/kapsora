import type { InvitationHandoff, MemberInvitation } from '@kapsora/api-client';
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer();
const PASSWORD = 'demo parola 2026 kapsora';
beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => api.reset());
afterAll(() => server.close());

it('does not show a delayed handoff proof after navigating to another invitation', async () => {
  const services = createServices({ baseUrl: 'http://mock.test' });
  await services.store.login('admin.a', PASSWORD);
  const first = crypto.randomUUID();
  const second = crypto.randomUUID();
  const row = (invitationId: string): MemberInvitation => ({
    invitationId,
    personId: crypto.randomUUID(),
    personDisplayName: 'Test Person',
    maskedRecipient: 't***@example.test',
    status: 'PENDING',
    deliveryChannel: 'MANUAL',
    deliveryStatus: 'READY_FOR_HANDOFF',
    rowVersion: 1,
    createdAt: new Date().toISOString(),
    expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
    actions: { approve: false, handoff: true, cancel: true },
  });
  vi.spyOn(services.ops.admin, 'getMemberInvitation').mockImplementation(async (_tenant, id) => ({
    data: row(id),
    etag: '"1"',
  }));
  let resolveHandoff!: (value: { data: InvitationHandoff; etag: string }) => void;
  const pending = new Promise<{ data: InvitationHandoff; etag: string }>((resolve) => {
    resolveHandoff = resolve;
  });
  vi.spyOn(services.ops.admin, 'handoffMemberInvitation').mockReturnValue(pending);
  const history = createMemoryHistory({ initialEntries: [`/admin/member-invitations/${first}`] });
  render(<App services={services} history={history} />);
  await screen.findByTestId('member-invitation-detail');
  await userEvent.click(await screen.findByRole('button', { name: 'Yeni kod göster' }));
  await act(async () => {
    history.push(`/admin/member-invitations/${second}`);
  });
  await waitFor(() => expect(history.location.pathname).toContain(second));
  await act(async () =>
    resolveHandoff({
      data: {
        code: 'proof-that-must-stay-hidden',
        expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
        rowVersion: 2,
        deliveryChannel: 'MANUAL',
        deliveryStatus: 'MANUAL_HANDOFF',
      },
      etag: '"2"',
    }),
  );
  expect(screen.queryByTestId('member-invitation-proof')).not.toBeInTheDocument();
  expect(screen.queryByText('proof-that-must-stay-hidden')).not.toBeInTheDocument();
});
