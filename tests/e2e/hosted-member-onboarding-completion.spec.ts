import { randomUUID } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, request, test, type Page } from '@playwright/test';
import { HostedActor, origin, recordEvidence, signIn } from './hosted-acceptance-support';

const enabled =
  process.env['KAPSORA_HOSTED_WRITE'] === '1' &&
  process.env['KAPSORA_HOSTED_ONBOARDING'] === '1' &&
  process.env['E2E_REAL_API'] === '1' &&
  process.env['E2E_EXISTING_UI_URL'] === origin &&
  Boolean(process.env['KAPSORA_CHECK_DEMO_PASSWORD']) &&
  Boolean(process.env['KAPSORA_HOSTED_REVIEWERS']) &&
  Boolean(process.env['KAPSORA_COHORT_PLAN']) &&
  Boolean(process.env['KAPSORA_HOSTED_COHORT']) &&
  Boolean(process.env['KAPSORA_ACCEPTANCE_OUTPUT']);
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(!enabled, 'explicit hosted onboarding write opt-in and fixture required');

type Manifest = { origin: string; tenantId: string; maker: string; checker: string };
type Plan = {
  tenantId: string;
  sponsorOrganizationId: string;
  foreignPersonId?: string;
  health?: { personId: string };
  reimbursement: { programId: string; planId: string; providerOrganizationId: string };
};

async function loginStatus(username: string, password: string) {
  const context = await request.newContext();
  try {
    const response = await context.post(origin + '/api/v1/session/login', {
      data: { username, password },
      maxRedirects: 0,
      headers: { Origin: origin, Referer: origin + '/', 'X-Kapsora-App': 'member' },
    });
    return response.status();
  } finally {
    await context.dispose();
  }
}

async function changePassword(page: Page, current: string, next: string) {
  await page.goto(origin + '/uye/auth/password');
  await page.getByLabel('Mevcut parola').fill(current);
  await page.getByLabel('Yeni parola', { exact: true }).fill(next);
  await page.getByLabel(/Yeni parolay/).fill(next);
  const changed = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/v1/session/password' &&
      response.request().method() === 'POST',
  );
  await page.getByRole('button', { name: /Parolay.*de.*tir/ }).click();
  expect((await changed).status()).toBe(204);
  await expect(page).not.toHaveURL(/\/auth\/password/);
}

async function stepUp(page: Page) {
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  await dialog.getByLabel(/^Parola/).fill(process.env['KAPSORA_CHECK_DEMO_PASSWORD']!);
  await dialog.getByRole('button', { name: /Doğrula/ }).click();
  await expect(dialog).toBeHidden();
}

test('hosted reviewer handoff creates a new member and a fresh reimbursement enrollment', async ({
  browser,
}) => {
  test.setTimeout(240_000);
  const manifest = JSON.parse(
    readFileSync(process.env['KAPSORA_HOSTED_REVIEWERS']!, 'utf8'),
  ) as Manifest;
  const plan = JSON.parse(readFileSync(process.env['KAPSORA_COHORT_PLAN']!, 'utf8')) as Plan;
  expect(manifest.origin).toBe(origin);
  expect(manifest.tenantId).toBe(plan.tenantId);
  expect(manifest.maker).not.toBe(manifest.checker);
  expect(manifest.maker).toMatch(/^accept\.onboard\.[a-f0-9]{8}\.maker$/);
  expect(manifest.checker).toMatch(/^accept\.onboard\.[a-f0-9]{8}\.checker$/);
  const foreignPersonId =
    process.env['KAPSORA_HOSTED_FOREIGN_PERSON_ID'] ??
    plan.foreignPersonId ??
    plan.health?.personId;
  expect(foreignPersonId, 'a known owned foreign person is required before writes').toMatch(
    /^[0-9a-f-]{36}$/i,
  );
  expect(resolve(process.env['KAPSORA_HOSTED_COHORT']!)).toBe(
    resolve(process.env['KAPSORA_ACCEPTANCE_OUTPUT']!, 'hosted-member-onboarding-cohort.json'),
  );
  if (existsSync(process.env['KAPSORA_HOSTED_COHORT']!))
    throw new Error('Fresh onboarding cohort path required');
  const makerPage = await browser.newPage();
  const checkerPage = await browser.newPage();
  const memberPage = await browser.newPage({ viewport: { width: 390, height: 844 } });
  const admin = new HostedActor(await request.newContext(), 'backoffice');
  const checkerApi = new HostedActor(await request.newContext(), 'backoffice');
  const member = new HostedActor(await request.newContext(), 'member');
  const suffix = process.env['KAPSORA_ONBOARDING_RESUME_SUFFIX'] ?? randomUUID().slice(0, 8);
  const today = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Istanbul' }).format(
    new Date(),
  );
  const runId = `ACCEPT_ONBOARD_${suffix.toUpperCase()}`;
  const ids: Record<string, string> = {};
  let stage = 'start';
  let recipientCreatedByPublicInvitation = false;
  let memberPassword = process.env['KAPSORA_CHECK_DEMO_PASSWORD']!;
  const evidence = () =>
    recordEvidence('hosted-member-onboarding-completion', {
      origin,
      stage,
      ids,
      runId,
      recipientCreatedByPublicInvitation,
    });
  try {
    await checkerApi.login(manifest.checker);
    const capability = await checkerApi.call<{ manualEnabled: boolean }>(
      'GET',
      '/api/v1/admin/member-invitation-options',
    );
    expect(capability.data.manualEnabled, 'active RC6 manual capability').toBe(true);
    await admin.login('admin.a');
    const resumePerson = process.env['KAPSORA_ONBOARDING_RESUME_PERSON_ID'];
    const person = resumePerson
      ? await admin.call<{ id: string; displayName: string }>(
          'GET',
          `/api/v1/people/${resumePerson}`,
        )
      : await admin.call<{ id: string; displayName: string }>(
          'POST',
          '/api/v1/people',
          {
            firstName: 'Sentetik',
            lastName: `Davet${suffix}`,
            birthDate: '1991-06-15',
            sexAtBirth: 'UNKNOWN',
          },
          { expected: 201 },
        );
    if (resumePerson) expect(person.data.id).toBe(resumePerson);
    ids['personId'] = person.data.id;
    stage = resumePerson ? 'owned person resumed' : 'person created';
    evidence();
    await signIn(makerPage, manifest.maker, 'backoffice');
    const resumeInvitation = process.env['KAPSORA_ONBOARDING_RESUME_INVITATION_ID'];
    let resumeStatus = '';
    if (resumeInvitation) {
      expect(resumePerson, 'resuming an invitation requires the same person').toBeTruthy();
      const existing = await checkerApi.call<{
        personId: string;
        status: string;
        recipientEmail: string;
      }>('GET', `/api/v1/admin/member-invitations/${resumeInvitation}`);
      expect(existing.data.personId).toBe(person.data.id);
      expect(['AWAITING_APPROVAL', 'PENDING']).toContain(existing.data.status);
      resumeStatus = existing.data.status;
      expect(existing.data.recipientEmail).toBe(`onboard-${suffix}@example.invalid`);
      ids['invitationId'] = resumeInvitation;
      await makerPage.goto(origin + `/admin/member-invitations/${resumeInvitation}`);
    } else {
      await makerPage.goto(origin + '/admin/member-invitations');
      await expect(
        makerPage.getByRole('button', { name: 'Onaya gönder', exact: true }),
      ).toBeDisabled();
      await makerPage.getByLabel('Kişi ara', { exact: true }).fill(`Davet${suffix}`);
      const selection = makerPage.getByLabel(/^Seçilen kişi/);
      await expect(selection.locator(`option[value="${person.data.id}"]`)).toBeAttached();
      await selection.selectOption(person.data.id);
      const email = makerPage.getByLabel('Alıcının e-posta adresi', { exact: true });
      await email.fill('invalid-address');
      expect(
        await email.evaluate((element: HTMLInputElement) => element.validity.typeMismatch),
      ).toBe(true);
      await email.fill(`onboard-${suffix}@example.invalid`);
      await makerPage
        .getByLabel('Kurum referansı (kimlik belgesi değil)', { exact: true })
        .fill(`ACCEPT-MAKER-${suffix}`);
      await makerPage.getByRole('checkbox').check();
      const created = makerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === '/api/v1/admin/member-invitations' &&
          r.request().method() === 'POST' &&
          r.status() === 200,
      );
      const firstCreate = makerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname === '/api/v1/admin/member-invitations' &&
          r.request().method() === 'POST',
      );
      await makerPage.getByRole('button', { name: 'Onaya gönder', exact: true }).click();
      await stepUp(makerPage);
      const challenge = await firstCreate;
      if (challenge.status() !== 200) {
        const problem = (await challenge.json()) as { code?: string };
        recordEvidence('hosted-member-onboarding-create-challenge', {
          status: challenge.status(),
          code: problem.code,
        });
      }
      const createResponse = await created;
      ids['invitationId'] = (
        (await createResponse.json()) as { invitationId: string }
      ).invitationId;
    }
    stage = 'review requested';
    evidence();
    await expect(makerPage.getByRole('button', { name: 'Daveti onayla', exact: true })).toHaveCount(
      0,
    );
    await signIn(checkerPage, manifest.checker, 'backoffice');
    if (resumeInvitation) {
      await checkerPage.goto(origin + `/admin/member-invitations/${resumeInvitation}`);
    } else {
      await checkerPage.goto(origin + '/admin/member-invitations');
      await checkerPage.getByRole('link', { name: person.data.displayName, exact: true }).click();
    }
    await expect(checkerPage.getByText(`onboard-${suffix}@example.invalid`)).toBeVisible();
    if (resumeStatus !== 'PENDING') {
      await checkerPage
        .getByLabel('Kurum referansı (kimlik belgesi değil)', { exact: true })
        .fill(`ACCEPT-CHECKER-${suffix}`);
      await checkerPage.getByRole('checkbox').check();
      const approved = checkerPage.waitForResponse(
        (r) =>
          new URL(r.url()).pathname.endsWith('/approve') &&
          r.request().method() === 'POST' &&
          r.status() === 200,
      );
      await checkerPage.getByRole('button', { name: 'Daveti onayla', exact: true }).click();
      await stepUp(checkerPage);
      expect((await approved).status()).toBe(200);
    }
    const handedOff = checkerPage.waitForResponse(
      (r) =>
        new URL(r.url()).pathname.endsWith('/handoff') &&
        r.request().method() === 'POST' &&
        r.status() === 200,
    );
    await checkerPage.getByRole('button', { name: /Yeni.*göster/ }).click();
    if (resumeStatus === 'PENDING') await stepUp(checkerPage);
    expect((await handedOff).status()).toBe(200);
    const proof = await checkerPage.getByTestId('member-invitation-proof').textContent();
    expect(proof).toBeTruthy();
    await checkerPage.reload();
    const secretFreeDetail = await checkerApi.call(
      'GET',
      `/api/v1/admin/member-invitations/${ids['invitationId']}`,
    );
    expect(JSON.stringify(secretFreeDetail.data)).not.toContain(proof);
    await expect(checkerPage.getByTestId('member-invitation-proof')).toHaveCount(0);
    await checkerPage.goto(origin + '/admin/member-invitations');
    const secretFreeList = await checkerApi.call('GET', '/api/v1/admin/member-invitations');
    expect(JSON.stringify(secretFreeList.data)).not.toContain(proof);
    await expect(checkerPage.getByTestId('member-invitation-proof')).toHaveCount(0);
    stage = 'manual handoff';
    evidence();
    await memberPage.goto(origin + '/invitation');
    await memberPage.getByLabel('Davet kodu', { exact: true }).fill(proof!);
    await memberPage.getByRole('button', { name: 'Daveti görüntüle', exact: true }).click();
    const consent = memberPage.getByTestId('invitation-new-consent');
    await expect(consent.getByTestId('member-confirmation')).toBeVisible();
    await consent.getByLabel('Adınız', { exact: true }).fill('Synthetic invited member');
    await consent
      .getByLabel('Parola belirleyin', { exact: true })
      .fill(process.env['KAPSORA_CHECK_DEMO_PASSWORD']!);
    await consent.getByRole('checkbox').check();
    const accepted = memberPage.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/invitations/accept-new',
    );
    await consent.getByRole('button', { name: 'Hesap oluştur ve katıl', exact: true }).click();
    const acceptance = await accepted;
    expect(acceptance.status()).toBe(200);
    const result = (await acceptance.json()) as {
      loginHandle: string;
      accessPending: boolean;
      membershipId: string;
    };
    expect(result.accessPending).toBe(false);
    recipientCreatedByPublicInvitation = true;
    ids['loginHandle'] = result.loginHandle;
    ids['memberMembershipId'] = result.membershipId;
    await signIn(memberPage, result.loginHandle, 'member');
    await memberPage.reload();
    await member.login(result.loginHandle);
    const self = await member.call<{ person: { id: string } }>('GET', '/api/v1/me/person');
    expect(self.data.person.id).toBe(person.data.id);
    expect(foreignPersonId).not.toBe(person.data.id);
    await member.call('GET', `/api/v1/people/${foreignPersonId}`, undefined, {
      expected: [403, 404],
    });
    await member.call('GET', '/api/v1/admin/member-invitations', undefined, { expected: 403 });
    stage = 'member own and foreign authority verified';
    evidence();
    const temporaryPassword = `${memberPassword}-${randomUUID()}`;
    await changePassword(memberPage, memberPassword, temporaryPassword);
    memberPassword = temporaryPassword;
    expect(await loginStatus(result.loginHandle, process.env['KAPSORA_CHECK_DEMO_PASSWORD']!)).toBe(
      401,
    );
    expect(await loginStatus(result.loginHandle, temporaryPassword)).toBe(200);
    await memberPage.reload();
    await expect(memberPage.getByTestId('member-tabs')).toBeVisible();
    const loggedOut = memberPage.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === '/api/v1/session/logout' &&
        response.request().method() === 'POST',
    );
    await memberPage.getByRole('button', { name: /Çıkış yap/ }).click();
    expect((await loggedOut).status()).toBe(204);
    await expect(memberPage).toHaveURL(/\/auth\/login/);
    await signIn(memberPage, result.loginHandle, 'member', temporaryPassword);
    await changePassword(
      memberPage,
      temporaryPassword,
      process.env['KAPSORA_CHECK_DEMO_PASSWORD']!,
    );
    memberPassword = process.env['KAPSORA_CHECK_DEMO_PASSWORD']!;
    await memberPage.reload();
    await expect(memberPage.getByTestId('member-tabs')).toBeVisible();
    stage = 'password changed, old password denied, logout and restored login';
    evidence();
    const membership = await admin.call<{ id: string }>(
      'POST',
      `/api/v1/people/${person.data.id}/memberships`,
      {
        sponsorOrganizationId: plan.sponsorOrganizationId,
        membershipType: 'EMPLOYEE',
        validFrom: today,
      },
      { expected: 201 },
    );
    ids['sponsorMembershipId'] = membership.data.id;
    const enrollment = await admin.call<{ id: string }>(
      'POST',
      `/api/v1/people/${person.data.id}/enrollments`,
      {
        sponsorMembershipId: membership.data.id,
        planId: plan.reimbursement.planId,
        validFrom: today,
        enrollmentReason: runId,
      },
      { expected: 201 },
    );
    ids['enrollmentId'] = enrollment.data.id;
    await expect
      .poll(
        async () =>
          (
            await admin.call<{ items: { enrollmentId: string; definition: { code: string } }[] }>(
              'GET',
              `/api/v1/people/${person.data.id}/entitlements?asOf=${today}`,
            )
          ).data.items.some(
            (row) =>
              row.enrollmentId === enrollment.data.id && row.definition.code === 'HEALTH_MONEY',
          ),
        { timeout: 60_000 },
      )
      .toBe(true);
    const cohort = {
      runId,
      today,
      tenantId: plan.tenantId,
      sponsorOrganizationId: plan.sponsorOrganizationId,
      reimbursement: {
        ...plan.reimbursement,
        personId: person.data.id,
        enrollmentId: enrollment.data.id,
        memberUsername: result.loginHandle,
      },
    };
    // This output contains only IDs and the login handle. The invitation proof stays in memory.
    recordEvidence('hosted-member-onboarding-cohort', cohort);
    stage = 'fresh enrollment ready for reimbursement';
    evidence();
  } finally {
    if (ids['loginHandle'] && memberPassword !== process.env['KAPSORA_CHECK_DEMO_PASSWORD']) {
      try {
        await signIn(memberPage, ids['loginHandle'], 'member', memberPassword);
        await changePassword(
          memberPage,
          memberPassword,
          process.env['KAPSORA_CHECK_DEMO_PASSWORD']!,
        );
        stage = 'password restored after failure';
      } catch {
        stage = 'password restoration requires recovery';
      }
    }
    evidence();
    await Promise.allSettled([
      admin.close(),
      checkerApi.close(),
      member.close(),
      makerPage.close(),
      checkerPage.close(),
      memberPage.close(),
    ]);
  }
});
