import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { HttpResponse, http } from 'msw';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => api.reset());
afterAll(() => server.close());

async function mountAndLogin(username: string, path: string) {
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={createServices({ baseUrl: 'http://mock.test' })} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return { user, history };
}

describe('worklist inspection', () => {
  it.each([
    ['2000-01-01T00:00:00Z', false, 'OPEN', false],
    ['2099-01-01T00:00:00Z', true, 'OPEN', true],
    ['2000-01-01T00:00:00Z', true, 'COMPLETED', false],
  ] as const)(
    'uses the simulator overdue result for %s, %s, %s',
    async (dueAt, syntheticOverdue, status, late) => {
      const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
      Object.assign(item, {
        aggregateType: 'FISCAL_MOCK_RESPONSE',
        dueAt,
        syntheticOverdue,
        clockKind: 'SYNTHETIC_MAILBOX',
        status,
      });
      const membership = api.world.accounts
        .find((account) => account.username === 'admin.a')!
        .memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
      membership.permissions.push('fiscal.edocument.read', 'fiscal.mock.manage');
      await mountAndLogin('admin.a', '/worklist?view=all');
      const row = (await screen.findByText(item.title)).closest('tr')!;
      expect(row.hasAttribute('data-late')).toBe(late);
      expect(within(row).getByText(/Simülasyon saati/)).toBeInTheDocument();
      expect(within(row).getByTestId('work-item-open')).toHaveAttribute(
        'href',
        `/fiscal/inbox/${item.aggregateId}`,
      );
    },
  );

  it.each(['fiscal.edocument.read', 'fiscal.mock.manage'])(
    'hides synthetic response inspection without %s',
    async (missing) => {
      const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
      item.aggregateType = 'FISCAL_MOCK_RESPONSE';
      const membership = api.world.accounts
        .find((account) => account.username === 'admin.a')!
        .memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
      membership.permissions = [
        ...membership.permissions,
        'fiscal.edocument.read',
        'fiscal.mock.manage',
      ].filter((permission) => permission !== missing);
      await mountAndLogin('admin.a', '/worklist?view=all');
      const row = (await screen.findByText(item.title)).closest('tr')!;
      expect(within(row).queryByTestId('work-item-open')).toBeNull();
    },
  );

  it('offers no claim or reassign action for escalated work while open work remains actionable', async () => {
    const escalated = api.world.workItems.find((item) => item.status === 'OPEN')!;
    escalated.status = 'ESCALATED';
    escalated.aggregateType = 'RECONCILIATION_RUN';

    await mountAndLogin('admin.a', '/worklist?view=all');
    const table = await screen.findByTestId('worklist-table');
    const row = (await within(table).findByText(escalated.title)).closest('tr')!;

    expect(
      within(row).getByText('Bu durumdaki i\u015f \u00fcstlenilemez veya yeniden atanamaz.'),
    ).toBeInTheDocument();
    expect(within(row).getByTestId('work-item-open')).toHaveAttribute(
      'href',
      `/billing/reconciliation/${escalated.aggregateId}`,
    );
    expect(within(row).getByText(escalated.title)).toBeInTheDocument();
    expect(within(row).queryByRole('button', { name: 'Üstlen' })).toBeNull();
    expect(within(row).queryByRole('button', { name: 'Başkasına ata' })).toBeNull();
    expect(within(table).getAllByRole('button', { name: 'Üstlen' }).length).toBeGreaterThan(0);
  });

  it('refreshes a stale OPEN row after the server escalates it before claim', async () => {
    const { user } = await mountAndLogin('admin.a', '/worklist?view=all');
    const table = await screen.findByTestId('worklist-table');
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    const row = (await within(table).findByText(item.title)).closest('tr')!;
    const claim = within(row).getByRole('button', { name: 'Üstlen' });
    const originalVersion = item.rowVersion;

    item.status = 'ESCALATED';
    await user.click(claim);

    await waitFor(() => expect(within(row).queryByRole('button', { name: 'Üstlen' })).toBeNull());
    expect(await screen.findByRole('alert')).toHaveTextContent('İş kalemi bu duruma geçemez.');
    expect(item.status).toBe('ESCALATED');
    expect(item.rowVersion).toBe(originalVersion);
    expect(
      within(row).getByText('Bu durumdaki i\u015f \u00fcstlenilemez veya yeniden atanamaz.'),
    ).toBeInTheDocument();
  });

  it('opens the supported record without claiming or changing its work item', async () => {
    const { user, history } = await mountAndLogin('admin.a', '/worklist?view=unassigned');
    const table = await screen.findByTestId('worklist-table');
    const row = await within(table).findByText('Geciken inceleme');
    const workRow = row.closest('tr')!;
    const item = api.world.workItems.find((entry) => entry.id === workRow.dataset.workId)!;
    const originalVersion = item.rowVersion;
    const inspect = within(workRow).getByRole('link', { name: 'Kaydı incele' });
    expect(inspect).toHaveAttribute('href', `/requests/${item.aggregateId}`);

    await user.click(inspect);
    await waitFor(() => expect(history.location.pathname).toBe(`/requests/${item.aggregateId}`));
    expect(item.status).toBe('OPEN');
    expect(item.rowVersion).toBe(originalVersion);
  });

  it('hides record links when the operator lacks that aggregate read permission', async () => {
    const reviewer = api.world.accounts.find((account) => account.username === 'reviewer.a')!;
    const membership = reviewer.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
    membership.permissions = membership.permissions.filter(
      (permission) => permission !== 'service_request.read',
    );

    await mountAndLogin('reviewer.a', '/worklist?view=unassigned');
    const table = await screen.findByTestId('worklist-table');
    await within(table).findByText('Geciken inceleme');
    expect(within(table).queryByTestId('work-item-open')).toBeNull();
    expect(within(table).getAllByRole('button', { name: 'Üstlen' }).length).toBeGreaterThan(0);
  });

  it.each([
    ['BATCH', 'invoice.read', '/billing/batches/'],
    ['REIMBURSEMENT', 'claim.financial.review', '/billing/reimbursements/'],
    ['RECONCILIATION_RUN', 'report.read', '/billing/reconciliation/'],
  ] as const)(
    'shows %s inspection only with %s authority',
    async (aggregateType, permission, prefix) => {
      const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
      item.aggregateType = aggregateType;
      const reviewer = api.world.accounts.find((account) => account.username === 'admin.a')!;
      const membership = reviewer.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
      if (!membership.permissions.includes(permission)) membership.permissions.push(permission);

      await mountAndLogin('admin.a', '/worklist?view=all');
      const row = (await screen.findByText(item.title)).closest('tr')!;
      expect(within(row).getByTestId('work-item-open')).toHaveAttribute(
        'href',
        `${prefix}${item.aggregateId}`,
      );
    },
  );

  it.each([
    ['BATCH', 'invoice.read'],
    ['REIMBURSEMENT', 'claim.financial.review'],
    ['RECONCILIATION_RUN', 'report.read'],
  ] as const)('hides %s inspection without %s authority', async (aggregateType, permission) => {
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    item.aggregateType = aggregateType;
    const reviewer = api.world.accounts.find((account) => account.username === 'admin.a')!;
    const membership = reviewer.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
    membership.permissions = membership.permissions.filter((value) => value !== permission);

    await mountAndLogin('admin.a', '/worklist?view=all');
    const row = (await screen.findByText(item.title)).closest('tr')!;
    expect(within(row).queryByTestId('work-item-open')).toBeNull();
  });

  it('recovers escalated work with an assignee and reason while preserving its deadline', async () => {
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    item.status = 'ESCALATED';
    const dueAt = item.dueAt;
    const { user } = await mountAndLogin('admin.a', '/worklist?view=all');
    const row = (await screen.findByText(item.title)).closest('tr')!;
    await user.click(within(row).getByRole('button', { name: 'Kurtar ve ata' }));
    const dialog = screen.getByRole('dialog');
    await user.type(
      within(dialog).getByRole('textbox', { name: /Gerekçe kodu/ }),
      'SUPERVISOR_REVIEW',
    );
    await user.click(within(dialog).getByRole('button', { name: 'Kurtar ve ata' }));
    await waitFor(() => expect(item.status).toBe('CLAIMED'));
    expect(item.dueAt).toBe(dueAt);
    expect(item.assigneeActorId).toBe(
      api.world.accounts.find((entry) => entry.username === 'admin.a')!.actorId,
    );
  });

  it.each(['BATCH', 'REIMBURSEMENT', 'MEDICAL_REPORT', 'RECONCILIATION_RUN'] as const)(
    'keeps source-owned %s decisions out of generic completion',
    async (aggregateType) => {
      const item = api.world.workItems.find((entry) => entry.status === 'CLAIMED')!;
      item.aggregateType = aggregateType;
      item.assigneeActorId = api.world.accounts.find(
        (entry) => entry.username === 'admin.a',
      )!.actorId;
      await mountAndLogin('admin.a', '/worklist?view=mine');
      const row = (await screen.findByText(item.title)).closest('tr')!;
      expect(within(row).queryByRole('button', { name: 'Tamamla' })).toBeNull();
    },
  );

  it('records reconciliation investigation without changing the immutable run', async () => {
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    item.aggregateType = 'RECONCILIATION_RUN';
    item.aggregateId = api.world.reconciliationRuns.find(
      (run) => run.tenantId === item.tenantId,
    )!.id;
    const admin = api.world.accounts.find((entry) => entry.username === 'admin.a')!;
    const membership = admin.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
    for (const permission of ['report.read', 'settlement.read']) {
      if (!membership.permissions.includes(permission)) membership.permissions.push(permission);
    }
    const { user } = await mountAndLogin('admin.a', '/worklist?view=all');
    const row = (await screen.findByText(item.title)).closest('tr')!;
    await user.click(within(row).getByRole('button', { name: 'İncelendi olarak kaydet' }));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('Geçmiş fark raporda kalır');
    await user.type(within(dialog).getByRole('textbox', { name: /Gerekçe kodu/ }), 'INVESTIGATED');
    await user.type(
      within(dialog).getByRole('textbox', { name: /İnceleme notu/ }),
      'Fark incelendi.',
    );
    await user.click(within(dialog).getByRole('button', { name: 'İncelendi olarak kaydet' }));
    await waitFor(() => expect(item.status).toBe('COMPLETED'));
    expect(item.outcomeCode).toBe('RECONCILIATION_ACKNOWLEDGED');
    expect(
      api.world.workItemComments.some(
        (entry) => entry.workItemId === item.id && entry.body.includes('Fark incelendi.'),
      ),
    ).toBe(true);
  });

  it('keeps reconciliation evidence visible after a stale acknowledgement', async () => {
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    item.aggregateType = 'RECONCILIATION_RUN';
    item.aggregateId = api.world.reconciliationRuns.find(
      (run) => run.tenantId === item.tenantId,
    )!.id;
    const admin = api.world.accounts.find((entry) => entry.username === 'admin.a')!;
    const membership = admin.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
    for (const permission of ['report.read', 'settlement.read']) {
      if (!membership.permissions.includes(permission)) membership.permissions.push(permission);
    }
    const { user } = await mountAndLogin('admin.a', '/worklist?view=all');
    const row = (await screen.findByText(item.title)).closest('tr')!;
    await user.click(within(row).getByRole('button', { name: 'İncelendi olarak kaydet' }));
    const dialog = screen.getByRole('dialog');
    await user.type(within(dialog).getByRole('textbox', { name: /Gerekçe kodu/ }), 'INVESTIGATED');
    await user.type(
      within(dialog).getByRole('textbox', { name: /İnceleme notu/ }),
      'Fark incelendi.',
    );
    item.rowVersion += 1;
    await user.click(within(dialog).getByRole('button', { name: 'İncelendi olarak kaydet' }));
    expect(await within(dialog).findByRole('alert')).toBeInTheDocument();
    expect(within(dialog).getByRole('textbox', { name: /İnceleme notu/ })).toHaveValue(
      'Fark incelendi.',
    );
    expect(item.status).toBe('OPEN');
  });

  it('does not offer reconciliation acknowledgement without settlement authority', async () => {
    const item = api.world.workItems.find((entry) => entry.status === 'OPEN')!;
    item.aggregateType = 'RECONCILIATION_RUN';
    item.aggregateId = api.world.reconciliationRuns.find(
      (run) => run.tenantId === item.tenantId,
    )!.id;
    const admin = api.world.accounts.find((entry) => entry.username === 'admin.a')!;
    const membership = admin.memberships.find((entry) => entry.tenantCode === 'DEMO_A')!;
    membership.permissions = membership.permissions.filter(
      (permission) => permission !== 'settlement.read',
    );

    await mountAndLogin('admin.a', '/worklist?view=all');
    const row = (await screen.findByText(item.title)).closest('tr')!;
    expect(within(row).queryByRole('button', { name: 'İncelendi olarak kaydet' })).toBeNull();
  });

  it('clears the queue filter from an empty view', async () => {
    const escalation = api.world.workQueues.find((queue) => queue.code === 'HEALTH_ESCALATION')!;
    const { user, history } = await mountAndLogin(
      'admin.a',
      `/worklist?view=mine&queueId=${escalation.id}`,
    );
    const clear = await screen.findByRole('button', { name: 'Kuyruk filtresini temizle' });
    await user.click(clear);
    await waitFor(() => expect(history.location.search).not.toContain('queueId='));
    expect(history.location.search).not.toContain('cursor=');
    await screen.findByText('Üstlendiğim inceleme');
  });

  it('shows a release failure and leaves the claimed item available', async () => {
    server.use(
      http.post('http://mock.test/api/v1/work-items/:workItemId/release', () =>
        HttpResponse.json(
          {
            type: 'about:blank',
            title: 'Release rejected',
            status: 409,
            detail: 'Release failed for this item.',
          },
          { status: 409 },
        ),
      ),
    );
    const { user } = await mountAndLogin('admin.a', '/worklist?view=mine');
    const table = await screen.findByTestId('worklist-table');
    const itemRow = await within(table).findByRole('button', { name: 'Bırak' });
    const row = itemRow.closest('tr')!;
    const item = api.world.workItems.find((entry) => entry.id === row.dataset.workId)!;

    await user.click(itemRow);

    expect(await screen.findByRole('alert')).toHaveTextContent(/Conflict/);
    expect(item.status).toBe('CLAIMED');
    expect(within(row).getByRole('button', { name: 'Bırak' })).toBeInTheDocument();
  });
});
