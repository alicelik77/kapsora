import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 4 });
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  api.reset();
  vi.unstubAllGlobals();
});
afterAll(() => server.close());

async function mount(path: string) {
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={createServices({ baseUrl: 'http://mock.test' })} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'admin.a');
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return { history, user };
}

function reviewRequest() {
  const tenant = api.world.tenants.find((t) => t.code === 'DEMO_A')!;
  const request = api.world.serviceRequests.find(
    (r) => r.tenantId === tenant.id && r.status === 'PENDING_REVIEW',
  );
  expect(request).toBeDefined();
  return request!;
}

describe('request review navigation', () => {
  it('preserves channel while a status preset changes the URL and clears the cursor', async () => {
    const { history, user } = await mount('/requests?channel=BACKOFFICE&cursor=stale');
    await screen.findByTestId('request-status-presets');
    const presets = screen.getByRole('group', { name: 'Hızlı durum filtreleri' });
    expect(screen.getByLabelText('Durum')).toBeInTheDocument();
    await user.click(within(presets).getByRole('button', { name: 'İnceleme bekleyen' }));
    await waitFor(() => expect(history.location.search).toContain('status=PENDING_REVIEW'));
    expect(history.location.search).toContain('channel=BACKOFFICE');
    expect(history.location.search).not.toContain('cursor=');
    expect(within(presets).getByRole('button', { name: 'İnceleme bekleyen' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await user.click(within(presets).getByRole('button', { name: 'Tümü' }));
    await waitFor(() => expect(history.location.search).not.toContain('status='));
    expect(history.location.search).toContain('channel=BACKOFFICE');
  });

  it('links each next step to real evidence and puts the sole command region after documents', async () => {
    const { user } = await mount(`/requests/${reviewRequest().id}`);
    const next = await screen.findByTestId('request-next-step');
    for (const id of ['items', 'system', 'documents', 'review']) {
      const section = screen.getByTestId(`request-${id}-section`);
      expect(
        within(next).getByRole('link', {
          name:
            id === 'items'
              ? 'Talep kalemleri'
              : id === 'system'
                ? 'Sistem sonuçları'
                : id === 'documents'
                  ? 'Belgeler'
                  : 'Karar',
        }),
      ).toHaveAttribute('href', `#request-${id}-section`);
      expect(section).toBeInTheDocument();
    }
    const documents = screen.getByTestId('request-documents-section');
    const commands = screen.getByTestId('request-commands');
    expect(screen.getAllByTestId('request-commands')).toHaveLength(1);
    expect(
      documents.compareDocumentPosition(commands) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    await user.click(within(commands).getByRole('button', { name: 'Onayla' }));
    expect(await screen.findByRole('dialog', { name: 'Onayla' })).toBeInTheDocument();
    await user.click(
      within(screen.getByRole('dialog', { name: 'Onayla' })).getByRole('button', {
        name: 'Vazgeç',
      }),
    );
    expect(api.world.serviceRequests.find((r) => r.id === reviewRequest().id)?.status).toBe(
      'PENDING_REVIEW',
    );
  });

  it('shows one phone card and one explicit request link for each result', async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }));
    await mount('/requests?status=PENDING_REVIEW');
    const cards = await screen.findByTestId('request-cards');
    expect(screen.queryByTestId('request-table')).toBeNull();
    const items = within(cards).getAllByRole('listitem');
    expect(items.length).toBeGreaterThan(0);
    for (const item of items) {
      expect(within(item).getByTestId('request-open')).toHaveTextContent('Talebi görüntüle');
    }
  });

  it('points draft correction to editable items and decided requests to their outcome', async () => {
    const tenant = api.world.tenants.find((t) => t.code === 'DEMO_A')!;
    const draft = api.world.serviceRequests.find(
      (r) => r.tenantId === tenant.id && r.status === 'DRAFT',
    )!;
    const approved = api.world.serviceRequests.find(
      (r) => r.tenantId === tenant.id && r.status === 'APPROVED',
    )!;
    expect(draft).toBeDefined();
    expect(approved).toBeDefined();
    const { history } = await mount(`/requests/${draft.id}`);
    const draftNext = await screen.findByTestId('request-next-step');
    expect(within(draftNext).getByRole('link', { name: 'Talep kalemleri' })).toHaveAttribute(
      'href',
      '#request-items-section',
    );
    expect(await screen.findByTestId('request-items-editor')).toBeInTheDocument();
    await history.push(`/requests/${approved.id}`);
    await screen.findByRole('heading', { name: approved.reference });
    const outcome = await screen.findByTestId('request-outcome-section');
    expect(
      within(screen.getByTestId('request-next-step')).getByRole('link', { name: 'Sonuç' }),
    ).toHaveAttribute('href', '#request-outcome-section');
    expect(outcome).toBeInTheDocument();
    expect(screen.queryByTestId('request-items-editor')).toBeNull();
  });
});

describe('a request read by a role without catalogue or evaluation grants', () => {
  async function mountAs(username: string, path: string) {
    const history = createMemoryHistory({ initialEntries: [path] });
    render(<App services={createServices({ baseUrl: 'http://mock.test' })} history={history} />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
    await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
    await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
    return { history, user };
  }

  it('shows words for the service and the reason, never an id, and no unreadable evaluation', async () => {
    const tenant = api.world.tenants.find((t) => t.code === 'DEMO_A')!;
    const version = api.world.serviceRequestVersions.find(
      (v) =>
        v.tenantId === tenant.id && v.items.some((i) => i.decisionReasonCode === 'WITHIN_PLAN'),
    )!;
    expect(version).toBeDefined();
    const request = api.world.serviceRequests.find((r) => r.id === version.serviceRequestId)!;
    const definitionId = version.items[0]!.serviceDefinitionId;

    const definition = api.world.serviceDefinitions.find((d) => d.id === definitionId)!;

    await mountAs('financial.reviewer', `/requests/${request.id}`);
    const items = await screen.findByTestId('request-items');
    // financial.reviewer has no catalog.read, and the line carries the catalogue name and code
    // anyway: the server reads them with the request, so the reviewer sees which service it was.
    expect(within(items).getAllByText(definition.name).length).toBeGreaterThan(0);
    expect(within(items).getAllByText(definition.code).length).toBeGreaterThan(0);
    expect(within(items).queryByTestId('service-name-unavailable')).toBeNull();
    expect(items.textContent).not.toContain(definitionId);
    // The decision reason is a closed vocabulary and reads as words.
    expect(within(items).getByText('Plan kapsamında')).toBeInTheDocument();
    expect(items.textContent).not.toContain('WITHIN_PLAN');
  });

  type StoredEvaluation = Parameters<typeof api.world.evaluations.set>[1];

  /** Stores the coverage check a submitted request carries, as the submit pipeline would. */
  function storeEvaluation(request: (typeof api.world.serviceRequests)[number]) {
    const id = request.eligibilityEvaluationId!;
    const evaluatedAt = new Date().toISOString();
    api.world.evaluations.set(id, {
      id,
      tenantId: request.tenantId,
      personId: request.personId,
      programId: null,
      planVersionId: null,
      enrollmentId: null,
      serviceDate: request.serviceDate,
      evaluatedAt,
      evaluatedBy: null,
      outcome: 'ELIGIBLE',
      request: { personId: request.personId, serviceDate: request.serviceDate, items: [] },
      result: {
        evaluationId: id,
        eligible: true,
        outcome: 'ELIGIBLE',
        evaluatedAt,
        explanations: [
          { code: 'WITHIN_PLAN', message: 'Hizmet planın kapsamında.', severity: 'INFO' },
        ],
      },
    } as unknown as StoredEvaluation);
  }

  function pendingWithEvaluation() {
    const request = reviewRequest();
    expect(
      request.eligibilityEvaluationId,
      'fixture: a submitted request carries a check',
    ).toBeTruthy();
    return request;
  }

  it('shows a request reader the coverage check the request carries, without the rule trace', async () => {
    // financial.reviewer holds service_request.read and neither eligibility.check nor rule.read.
    const request = pendingWithEvaluation();
    storeEvaluation(request);
    await mountAs('financial.reviewer', `/requests/${request.id}`);
    const section = await screen.findByTestId('request-system-section');
    expect(within(section).getByRole('heading', { name: 'Sistem ne dedi' })).toBeInTheDocument();
    expect(await within(section).findByText('Hizmet planın kapsamında.')).toBeInTheDocument();
    expect(within(section).getByText('Uygun')).toBeInTheDocument();
    // The rule half is rule.read's, and it is absent rather than "unreachable".
    expect(within(section).queryByText('Kural değerlendirmesine ulaşılamadı.')).toBeNull();
    // The next-step list now offers the section it points to.
    expect(
      within(screen.getByTestId('request-next-step')).getByRole('link', {
        name: 'Sistem sonuçları',
      }),
    ).toHaveAttribute('href', '#request-system-section');
  });

  it('says quietly that the check cannot be read when the server answers 404', async () => {
    // The seeded check id is not stored, so the server's answer is 404.
    const request = pendingWithEvaluation();
    api.world.evaluations.delete(request.eligibilityEvaluationId!);
    await mountAs('doctor.a', `/requests/${request.id}`);
    const section = await screen.findByTestId('request-system-section');
    expect(
      await within(section).findByText('Değerlendirme kaydına ulaşılamadı.'),
    ).toBeInTheDocument();
    expect(within(section).queryByRole('alert')).toBeNull();
    expect(within(section).queryByText(/^[0-9a-f]{32}$/)).toBeNull();
  });

  it('leaves the section out for a reader when the request carries no check', async () => {
    const tenant = api.world.tenants.find((t) => t.code === 'DEMO_A')!;
    const draft = api.world.serviceRequests.find(
      (r) => r.tenantId === tenant.id && r.status === 'DRAFT' && !r.eligibilityEvaluationId,
    )!;
    expect(draft).toBeDefined();
    await mountAs('financial.reviewer', `/requests/${draft.id}`);
    await screen.findByTestId('request-items-section');
    expect(screen.queryByTestId('request-system-section')).toBeNull();
  });
  it('says the name is not on this view when the line carries none, never the id', async () => {
    const tenant = api.world.tenants.find((t) => t.code === 'DEMO_A')!;
    const version = api.world.serviceRequestVersions.find(
      (v) =>
        v.tenantId === tenant.id && v.items.some((i) => i.decisionReasonCode === 'WITHIN_PLAN'),
    )!;
    const request = api.world.serviceRequests.find((r) => r.id === version.serviceRequestId)!;
    const definitionId = version.items[0]!.serviceDefinitionId;
    // A definition the request's tenant cannot read: the line arrives without name or code.
    api.world.serviceDefinitions.find((d) => d.id === definitionId)!.tenantId =
      '0199ffff-0000-7000-8000-0000000000ff';

    await mountAs('financial.reviewer', `/requests/${request.id}`);
    const items = await screen.findByTestId('request-items');
    // financial.reviewer has no catalog.read either: the line says the name is not on this view.
    expect(within(items).getAllByTestId('service-name-unavailable').length).toBeGreaterThan(0);
    expect(items.textContent).not.toContain(definitionId);
  });
});
