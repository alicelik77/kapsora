import { createMockServer } from '@kapsora/api-client/mocks/node';
import { initI18n } from '@kapsora/i18n';
import { createMemoryHistory } from '@tanstack/react-router';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { App } from '../App';
import { createServices } from '../api';

const { api, server } = createMockServer({ organizationsPerTenant: 6 });
const BASE = 'http://mock.test';
const PASSWORD = 'demo parola 2026 kapsora';

beforeAll(() => {
  initI18n('tr');
  server.listen({ onUnhandledRequest: 'error' });
});
afterEach(() => api.reset());
afterAll(() => server.close());

function mount(path: string) {
  const services = createServices({ baseUrl: BASE });
  const history = createMemoryHistory({ initialEntries: [path] });
  render(<App services={services} history={history} />);
  return { services, history };
}

async function login(username = 'admin.a') {
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText(/Kullanıcı adı/), username);
  await user.type(screen.getByLabelText(/^Parola/), PASSWORD);
  await user.click(screen.getByRole('button', { name: 'Giriş yap' }));
  return user;
}

/** The principal of the seeded family in DEMO_A. */
function principal() {
  const tenantId = api.world.tenants[0]!.id;
  const membership = api.world.memberships.find(
    (m) => m.tenantId === tenantId && m.principalMembershipId === null,
  );
  if (!membership) throw new Error('fixture: no principal membership');
  const person = api.world.people.find((p) => p.id === membership.personId);
  if (!person) throw new Error('fixture: principal has no person');
  return { person, membership };
}

describe('member list', () => {
  it('lists members, filters by name and opens one', async () => {
    const { history } = mount('/people');
    const user = await login();
    const table = await screen.findByTestId('person-table');
    await waitFor(() => expect(within(table).getAllByRole('row').length).toBeGreaterThan(1));

    const { person } = principal();
    await user.clear(screen.getByLabelText(/Ad veya soyad ara/));
    await user.type(screen.getByLabelText(/Ad veya soyad ara/), person.lastName);
    await user.click(screen.getByRole('button', { name: 'Ara' }));
    await waitFor(() =>
      expect(String(history.location.search)).toContain(encodeURIComponent(person.lastName)),
    );

    // Every filtered row shares the surname, so click the one with this person's full name.
    const fullName = `${person.firstName} ${person.lastName}`;
    await user.click(await screen.findByRole('link', { name: fullName }));
    await screen.findByRole('tab', { name: 'Kimlik' });
    expect(history.location.pathname).toBe(`/people/${person.id}`);
  });

  it('asks for the password before searching by identifier', async () => {
    mount('/people');
    const user = await login();
    await screen.findByTestId('person-table');
    const { person } = principal();
    const tckn = person.identifiers.find((i) => i.type === 'TCKN')?.value;
    if (!tckn) throw new Error('fixture: principal has no TCKN');

    await user.click(screen.getByRole('button', { name: 'Kimlik ile ara' }));
    const dialog = await screen.findByRole('dialog', { name: 'Kimlik numarasıyla ara' });
    await user.type(within(dialog).getByLabelText(/Numara/), tckn);
    await user.click(within(dialog).getByRole('button', { name: 'Ara' }));

    // The server refuses without a step-up, so the password dialog takes over.
    const stepUp = await screen.findByRole('dialog', { name: 'Parolanızı doğrulayın' });
    await user.type(within(stepUp).getByLabelText(/^Parola/), PASSWORD);
    await user.click(within(stepUp).getByRole('button', { name: 'Doğrula' }));

    // The retried search lands on the person.
    await screen.findByRole('tab', { name: 'Kimlik' });
    expect(screen.getByRole('heading', { level: 1 }).textContent).toContain(person.lastName);
  });

  it('shows an instant error for a bad identity number', async () => {
    mount('/people/new');
    const user = await login();
    await screen.findByRole('heading', { name: 'Yeni hak sahibi' });
    await user.type(screen.getByLabelText(/^Ad/), 'Ayşe');
    await user.type(screen.getByLabelText(/^Soyad/), 'Yılmaz');
    await user.type(screen.getByLabelText(/^Numara/), '12345678902');
    await user.click(screen.getByRole('button', { name: 'Kaydet' }));
    expect(
      await screen.findByText('TCKN 11 hane olmalı ve kontrol basamakları tutmalı'),
    ).toBeInTheDocument();
  });
});

describe('member detail', () => {
  it('shows masked identifiers and never the raw number', async () => {
    const { person } = principal();
    mount(`/people/${person.id}`);
    await login();
    await screen.findByRole('tab', { name: 'Kimlik' });
    const tckn = person.identifiers.find((i) => i.type === 'TCKN')?.value;
    if (!tckn) throw new Error('fixture: principal has no TCKN');
    expect(document.body.textContent).not.toContain(tckn);
    expect(screen.getAllByText(/\*{3,}/).length).toBeGreaterThan(0);
  });

  it('lists the family, the memberships and the entitlement balances', async () => {
    const { person } = principal();
    // The benefit period is end-exclusive on the wire; the tab prints the last covered day.
    for (const account of api.world.entitlementAccounts) {
      account.benefitPeriodFrom = '2026-01-01';
      account.benefitPeriodTo = '2027-01-01';
    }
    mount(`/people/${person.id}`);
    const user = await login();

    await user.click(await screen.findByRole('tab', { name: 'Aile' }));
    const family = await screen.findByTestId('relationship-table');
    expect(within(family).getAllByRole('row').length).toBeGreaterThan(1);

    await user.click(screen.getByRole('tab', { name: 'Üyelikler' }));
    const memberships = await screen.findByTestId('membership-table');
    expect(within(memberships).getAllByRole('row').length).toBeGreaterThan(1);

    await user.click(screen.getByRole('tab', { name: 'Haklar' }));
    const entitlements = await screen.findByTestId('entitlement-table');
    // Balances read as the member app reads them: money grouped with two decimals and its
    // code in every bucket, any other unit followed by its word.
    expect(within(entitlements).getAllByRole('row').length).toBeGreaterThan(1);
    const text = entitlements.textContent ?? '';
    expect(text).toMatch(/\d,\d{2} TRY/);
    expect(text).not.toMatch(/\d{4,}(?:\.\d+)? TRY/);
    expect(text).toMatch(/\d seans/);
    expect(text).toContain('01.01.2026 – 31.12.2026');
    expect(text).not.toContain('01.01.2027');
  });

  it('runs an eligibility check and explains the answer', async () => {
    const { person } = principal();
    mount(`/people/${person.id}`);
    const user = await login();
    await user.click(await screen.findByRole('tab', { name: 'Uygunluk' }));
    await screen.findByRole('heading', { name: 'Uygunluk sorgusu' });

    // Pick the first entitlement code the person can reach, then ask.
    const codeSelect = await screen.findByLabelText(/Hak kodu/);
    await waitFor(() =>
      expect(within(codeSelect).getAllByRole('option').length).toBeGreaterThan(1),
    );
    const option = within(codeSelect).getAllByRole('option')[1]!;
    await user.selectOptions(codeSelect, option);
    await user.click(screen.getByRole('button', { name: 'Sorgula' }));

    const items = await screen.findByTestId('eligibility-items');
    expect(within(items).getAllByRole('row').length).toBe(2);
    expect(screen.getByText(/Değerlendirme no/)).toBeInTheDocument();
  });

  it('keeps nothing in browser storage', async () => {
    const { person } = principal();
    mount(`/people/${person.id}`);
    await login();
    await screen.findByRole('tab', { name: 'Kimlik' });
    expect(Object.keys(localStorage)).toHaveLength(0);
    expect(Object.keys(sessionStorage)).toHaveLength(0);
  });
});

/** Every request path the mock server sees while `run` is out. */
async function pathsDuring(run: () => Promise<void>): Promise<string[]> {
  const seen: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    seen.push(new URL(request.url).pathname);
  };
  server.events.on('request:start', listener);
  try {
    await run();
  } finally {
    server.events.removeListener('request:start', listener);
  }
  return seen;
}

/** The decided total the claim carries, as the server sums it: the latest decision per line. */
function decidedTotalOf(claimId: string): string {
  const claim = api.world.claims.find((c) => c.id === claimId)!;
  const version = api.world.claimVersions.find(
    (v) => v.claimId === claimId && v.versionNo === claim.currentVersionNo,
  )!;
  let cents = 0n;
  for (const line of api.world.claimLines.filter((l) => l.versionId === version.id)) {
    const decisions = api.world.claimLineDecisions.filter((d) => d.lineId === line.id);
    const [whole, fraction = ''] = decisions[decisions.length - 1]!.approvedAmount.split('.');
    cents += BigInt(whole!) * 100n + BigInt((fraction + '00').slice(0, 2));
  }
  const lira = (cents / 100n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.');
  return `${lira},${(cents % 100n).toString().padStart(2, '0')} TRY`;
}

describe('the Sağlık tab total of a claim past its decision', () => {
  it('shows the decided total the claim carries, instead of "Karar bekliyor"', async () => {
    const tenantId = api.world.tenants[0]!.id;
    const claim = api.world.claims.find((c) => c.tenantId === tenantId && c.status === 'APPROVED');
    expect(claim, 'fixture: no approved claim').toBeDefined();
    // Invoiced is past the decision: the readiness read no longer answers it, and the claim
    // itself carries the total.
    claim!.status = 'INVOICED';
    mount(`/people/${claim!.personId}`);
    const user = await login('sponsor.hr');
    const paths = await pathsDuring(async () => {
      await user.click(await screen.findByRole('tab', { name: 'Sağlık' }));
      const table = await screen.findByTestId('person-claims');
      const row = await waitFor(() => {
        const found = within(table)
          .getAllByRole('row')
          .find((r) => r.textContent?.includes(claim!.reference));
        expect(found).toBeDefined();
        return found!;
      });
      expect(within(row).getByText(decidedTotalOf(claim!.id))).toBeInTheDocument();
      expect(within(row).queryByText('Karar bekliyor')).toBeNull();
      expect(within(row).queryByText('Karara bağlandı; tutar dosyada')).toBeNull();
    });
    // The figure came with the row: no readiness read was needed for it.
    expect(paths.some((p) => p.endsWith(`/claims/${claim!.id}/invoice-readiness`))).toBe(false);
  });
});

describe('the Sağlık tab of a role without the case grant', () => {
  it('lists the claims and never asks for the cases it may not read', async () => {
    const account = api.world.accounts.find((a) => a.username === 'sponsor.hr')!;
    account.memberships[0]!.permissions = account.memberships[0]!.permissions.filter(
      (p) => p !== 'health.case.read',
    );
    const tenantId = api.world.tenants[0]!.id;
    const claim = api.world.claims.find((c) => c.tenantId === tenantId)!;
    mount(`/people/${claim.personId}`);
    const user = await login('sponsor.hr');
    const paths = await pathsDuring(async () => {
      await user.click(await screen.findByRole('tab', { name: 'Sağlık' }));
      await screen.findByTestId('person-claims');
    });
    expect(screen.queryByTestId('person-cases')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(paths.some((p) => p.endsWith('/health-cases'))).toBe(false);
  });
});

describe('the reimbursements tab', () => {
  it('is absent for a role that cannot list reimbursements', async () => {
    const { person } = principal();
    mount(`/people/${person.id}`);
    await login('admin.a');
    await screen.findByRole('tab', { name: 'Kimlik' });
    expect(screen.queryByRole('tab', { name: 'Geri ödemeler' })).toBeNull();
  });

  it('is not read even when its address names it, for a role without the grant', async () => {
    const { person } = principal();
    mount(`/people/${person.id}?tab=reimbursements`);
    const paths = await pathsDuring(async () => {
      await login('admin.a');
      await screen.findByRole('tab', { name: 'Kimlik', selected: true });
      // Let the identity tab's own reads settle before looking at what was asked.
      await waitFor(() => expect(screen.queryByText('Yükleniyor')).toBeNull());
    });
    expect(screen.queryByTestId('reimbursements-tab')).toBeNull();
    expect(paths.some((p) => p.endsWith('/reimbursements'))).toBe(false);
  });

  it('names the service and the provider of each request it lists', async () => {
    const tenantId = api.world.tenants[0]!.id;
    const row = api.world.reimbursements.find((r) => r.tenantId === tenantId)!;
    const definition = api.world.serviceDefinitions.find((d) => d.id === row.serviceDefinitionId)!;
    mount(`/people/${row.personId}?tab=reimbursements`);
    await login('financial.reviewer');
    const tab = await screen.findByTestId('reimbursements-tab');
    await waitFor(() => expect(tab.textContent).toContain(row.reference));
    expect(within(tab).getAllByText(definition.name).length).toBeGreaterThan(0);
    expect(tab.textContent).not.toContain(row.serviceDefinitionId);
    expect(tab.textContent).not.toContain(row.providerOrganizationId);
  });

  it('is offered to the financial reviewer, whose grant the list is read under', async () => {
    const { person } = principal();
    mount(`/people/${person.id}`);
    await login('financial.reviewer');
    expect(await screen.findByRole('tab', { name: 'Geri ödemeler' })).toBeInTheDocument();
  });
});
