// @vitest-environment jsdom
import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';

import { App } from './App';
import { createServices } from './services';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => {
  cleanup();
  api.reset();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

type Request = (typeof api.world.serviceRequests)[number];
type Case = (typeof api.world.healthCases)[number];

async function openApprovedRequest(arrange: (request: Request, template: Case) => void) {
  const account = api.world.accounts.find((candidate) => candidate.username === 'provider.a')!;
  const provider = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id;
  const request = api.world.serviceRequests.find(
    (row) => row.providerOrganizationId === provider && row.status === 'APPROVED',
  )!;
  for (const permission of [
    'service_request.read',
    'health.case.read',
    'health.case.manage',
    'member.read',
    'catalog.read',
    'eligibility.check',
  ]) {
    if (!account.memberships[0]!.permissions.includes(permission))
      account.memberships[0]!.permissions.push(permission);
  }
  const template = structuredClone(api.world.healthCases[0]!);
  // No case of this person is open unless the test opens one.
  api.world.healthCases = api.world.healthCases.filter((c) => c.personId !== request.personId);
  arrange(request, template);

  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/requests/${request.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return { request, next: await screen.findByTestId('request-next-action') };
}

function openCaseFor(
  request: Request,
  template: Case,
  serviceRequestId: string | null,
  id = '0199aaaa-0000-7000-8000-00000000c0de',
) {
  const row: Case = {
    ...template,
    id,
    tenantId: request.tenantId,
    personId: request.personId,
    enrollmentId: request.enrollmentId,
    programId: request.programId,
    providerOrganizationId: request.providerOrganizationId!,
    serviceRequestId,
    status: 'OPEN',
  };
  api.world.healthCases.push(row);
  return row;
}

it('offers to open a case for an approved request when the person has none open', async () => {
  const { request, next } = await openApprovedRequest(() => {});
  const open = await within(next).findByRole('link', { name: 'Vaka aç' });
  expect(open.getAttribute('href')).toContain(`/cases/new?requestId=${request.id}`);
  expect(
    within(next).getByText('Yetkiyi inceleyin veya bu hizmet için gerekiyorsa vaka açın.'),
  ).toBeTruthy();
  expect(within(next).queryByRole('link', { name: 'Açık vakaya git' })).toBeNull();
});

it('sends an approved request to the case already open for its person instead of a new one', async () => {
  let opened: { id: string } | undefined;
  const { next } = await openApprovedRequest((request, template) => {
    opened = openCaseFor(request, template, null);
  });
  const go = await within(next).findByRole('link', { name: 'Açık vakaya git' });
  expect(go).toHaveAttribute('href', `/cases/${opened!.id}`);
  expect(
    within(next).getByText(
      'Bu kişinin sağlayıcınızda açık bir vakası var. Hizmeti o vakada kaydedin; ayrı bir vaka yalnızca bu hizmet gerektiriyorsa açın.',
    ),
  ).toBeTruthy();
  expect(within(next).queryByRole('link', { name: 'Vaka aç' })).toBeNull();
  expect(within(next).getByRole('link', { name: 'Ayrı vaka aç' })).toBeTruthy();
});

it('names the case opened from this very request and offers no second one', async () => {
  let opened: { id: string } | undefined;
  const { next } = await openApprovedRequest((request, template) => {
    opened = openCaseFor(request, template, request.id);
  });
  const go = await within(next).findByRole('link', { name: 'Açık vakaya git' });
  expect(go).toHaveAttribute('href', `/cases/${opened!.id}`);
  expect(
    within(next).getByText(
      'Bu talep için açılmış bir vaka var. Hizmeti o vakada kaydedin veya yetkiyi inceleyin.',
    ),
  ).toBeTruthy();
  expect(within(next).queryByRole('link', { name: 'Ayrı vaka aç' })).toBeNull();
  expect(within(next).queryByRole('link', { name: 'Vaka aç' })).toBeNull();
});

it('prefers the case opened from this request over another open case of the person', async () => {
  let linked: { id: string } | undefined;
  const { next } = await openApprovedRequest((request, template) => {
    // An unrelated open case first, so a person-level match would find it before the linked one.
    openCaseFor(request, template, null, '0199aaaa-0000-7000-8000-00000000c0d1');
    linked = openCaseFor(request, template, request.id, '0199aaaa-0000-7000-8000-00000000c0d2');
  });
  const go = await within(next).findByRole('link', { name: 'Açık vakaya git' });
  expect(go).toHaveAttribute('href', `/cases/${linked!.id}`);
  expect(
    within(next).getByText(
      'Bu talep için açılmış bir vaka var. Hizmeti o vakada kaydedin veya yetkiyi inceleyin.',
    ),
  ).toBeTruthy();
  expect(within(next).queryByRole('link', { name: 'Vaka aç' })).toBeNull();
  expect(within(next).queryByRole('link', { name: 'Ayrı vaka aç' })).toBeNull();
});

it('names the requested services from the request itself', async () => {
  let names: string[] = [];
  await openApprovedRequest((request) => {
    const version = api.world.serviceRequestVersions.find(
      (v) => v.serviceRequestId === request.id && v.versionNo === request.currentVersionNo,
    )!;
    names = version.items.map(
      (item) => api.world.serviceDefinitions.find((d) => d.id === item.serviceDefinitionId)!.name,
    );
  });
  for (const name of names) expect((await screen.findAllByText(name)).length).toBeGreaterThan(0);
  expect(screen.queryByText('Hizmet adı görüntülenemiyor')).toBeNull();
});

it('gives read-only staff a draft inspection step without offering edit or submit', async () => {
  const account = api.world.accounts.find((candidate) => candidate.username === 'provider.a')!;
  const provider = account.memberships[0]!.scopes!.find(
    (scope) => scope.type === 'ORGANIZATION',
  )!.id;
  const draft = api.world.serviceRequests.find(
    (request) => request.providerOrganizationId === provider && request.status === 'DRAFT',
  )!;
  account.memberships[0]!.permissions = ['service_request.read', 'catalog.read'];

  const services = createServices({ baseUrl: 'http://mock.test' });
  const history = createMemoryHistory({ initialEntries: [`/requests/${draft.id}`] });
  render(<App services={services} history={history} />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), 'provider.a');
  await user.type(screen.getByLabelText(/^Parola/), 'demo parola 2026 kapsora');
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  const next = await screen.findByTestId('request-next-action');
  expect(within(next).getByText('Taslak ayrıntılarını ve belgeleri inceleyin.')).toBeTruthy();
  expect(
    within(next).getByRole('link', { name: 'Taslak ayrıntılarını görüntüle' }),
  ).toHaveAttribute('href', '#request-correction');
  expect(within(next).getByRole('link', { name: 'Belgelere git' })).toHaveAttribute(
    'href',
    '#request-documents',
  );
  const form = await screen.findByTestId('request-correction');
  await waitFor(() => expect(within(form).queryByRole('button', { name: /gönder/i })).toBeNull());
  expect(within(form).queryByRole('button', { name: /kaydet/i })).toBeNull();
});
