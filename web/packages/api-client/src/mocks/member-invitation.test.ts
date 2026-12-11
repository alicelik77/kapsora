import { afterAll, afterEach, beforeAll, expect, it } from 'vitest';
import { createKapsoraClient } from '../client';
import { createOperations } from '../operations';
import { createMockServer } from './node';

const { api, server } = createMockServer();
const password = 'demo parola 2026 kapsora';
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function client() {
  return createOperations(
    createKapsoraClient({
      baseUrl: 'http://mock.test',
      app: 'backoffice',
      csrfToken: () => api.session?.csrfToken ?? null,
    }),
  );
}
async function signIn(username: string) {
  const ops = client();
  await ops.session.login(username, password);
  const session = await ops.session.get();
  if (session.activeTenantId !== api.world.tenants[0]!.id)
    await ops.session.switchTenant(api.world.tenants[0]!.id);
  await ops.session.stepUp(password);
  return { ops, tenantId: api.world.tenants[0]!.id };
}

it('keeps reviewed intent reads secret-free, separates maker/checker and rotates only in handoff', async () => {
  for (const username of ['admin.a', 'admin.b']) {
    const account = api.world.accounts.find((item) => item.username === username)!;
    const grant = account.memberships.find((item) =>
      item.permissions.includes('identity.user.manage'),
    )!;
    grant.permissions.push('member.read', 'member.manage');
    if (username === 'admin.b')
      account.memberships.push({
        tenantCode: 'DEMO_A',
        permissions: [...grant.permissions],
        scopes: [{ type: 'TENANT', id: null }],
      });
  }
  const person = api.world.people.find(
    (item) => item.tenantId === api.world.tenants[0]!.id && item.status === 'ACTIVE',
  )!;
  const maker = await signIn('admin.a');
  const options = await maker.ops.admin.memberInvitationOptions(maker.tenantId, person.firstName);
  expect(options.manualEnabled).toBe(true);
  expect(options.persons.some((item) => item.personId === person.id)).toBe(true);
  const created = await maker.ops.admin.createMemberInvitation(
    maker.tenantId,
    {
      personId: person.id,
      expectedPersonVersion: person.rowVersion,
      recipientEmail: 'member@example.test',
      deliveryChannel: 'MANUAL',
      verification: { method: 'IN_PERSON', reference: 'CASE-123', confirmed: true },
    },
    crypto.randomUUID(),
  );
  expect(JSON.stringify(created)).not.toContain('mock-');
  await expect(
    maker.ops.admin.approveMemberInvitation(
      maker.tenantId,
      created.data.invitationId,
      { verification: { method: 'KNOWN_CHANNEL', reference: 'CASE-456', confirmed: true } },
      created.etag,
      crypto.randomUUID(),
    ),
  ).rejects.toMatchObject({ status: 409 });
  const checker = await signIn('admin.b');
  const queue = await checker.ops.admin.listMemberInvitations(checker.tenantId, {
    status: 'AWAITING_APPROVAL',
  });
  expect(queue.items[0]?.actions?.approve).toBe(true);
  const approved = await checker.ops.admin.approveMemberInvitation(
    checker.tenantId,
    created.data.invitationId,
    { verification: { method: 'KNOWN_CHANNEL', reference: 'CASE-456', confirmed: true } },
    created.etag,
    crypto.randomUUID(),
  );
  expect(approved.data.status).toBe('PENDING');
  const handoff = await checker.ops.admin.handoffMemberInvitation(
    checker.tenantId,
    created.data.invitationId,
    approved.etag,
    crypto.randomUUID(),
  );
  expect(handoff.data.code).toMatch(/^mock-/);
  const detail = await checker.ops.admin.getMemberInvitation(
    checker.tenantId,
    created.data.invitationId,
  );
  expect(JSON.stringify(detail)).not.toContain(handoff.data.code);
  await expect(
    checker.ops.admin.handoffMemberInvitation(
      checker.tenantId,
      created.data.invitationId,
      approved.etag,
      crypto.randomUUID(),
    ),
  ).rejects.toMatchObject({ status: 412 });
});
