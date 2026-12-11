import { http, HttpResponse, type HttpHandler } from 'msw';
import type { components } from '../generated/kapsora-v1';
import {
  ANY,
  etagOf,
  guardTenant,
  hasStepUp,
  problem,
  readJson,
  requireIdempotencyKey,
  requireIfMatch,
  stepUpRequired,
  type MockApi,
} from './handlers';

type Summary = components['schemas']['MemberInvitation'];
type Verification = components['schemas']['MemberInvitationVerification'];
type Row = {
  tenantId: string;
  makerActorId: string;
  checkerActorId?: string;
  summary: Summary;
  proof?: string;
};
const rows = new WeakMap<MockApi, Map<string, Row>>();
function state(api: MockApi) {
  let found = rows.get(api);
  if (!found) {
    found = new Map();
    rows.set(api, found);
  }
  return found;
}
export function resetMemberInvitationMock(api: MockApi) {
  rows.delete(api);
}

function access(api: MockApi, request: Request, mutation: boolean) {
  const gate = guardTenant(
    api,
    request,
    mutation ? 'identity.user.manage' : 'identity.user.read',
    mutation,
  );
  if ('error' in gate) return gate;
  const tenant = api.world.tenants.find((item) => item.id === gate.tenantId);
  const paired = gate.session.account.memberships.some(
    (grant) =>
      grant.tenantCode === tenant?.code &&
      grant.permissions.includes('identity.user.manage') &&
      grant.permissions.includes('member.read') &&
      grant.permissions.includes('member.manage'),
  );
  if (!paired || request.headers.get('X-Kapsora-App') !== 'backoffice')
    return { error: problem(api, 403, 'PERMISSION_DENIED', 'Permission denied') };
  return gate;
}
function commandAccess(api: MockApi, request: Request) {
  const gate = access(api, request, true);
  if ('error' in gate) return gate;
  if (!hasStepUp(gate.session)) return { error: stepUpRequired(api) };
  const keyError = requireIdempotencyKey(api, request);
  if (keyError) return { error: keyError };
  return gate;
}
function summary(row: Row, actorId: string): Summary {
  return {
    ...row.summary,
    actions: {
      approve: row.summary.status === 'AWAITING_APPROVAL' && row.makerActorId !== actorId,
      handoff: row.summary.status === 'PENDING',
      cancel: row.summary.status === 'AWAITING_APPROVAL' || row.summary.status === 'PENDING',
    },
  };
}
function response(row: Row, actorId: string) {
  return HttpResponse.json(summary(row, actorId), {
    headers: { ETag: etagOf(row.summary.rowVersion), 'Cache-Control': 'no-store' },
  });
}
function validVerification(value: unknown): value is Verification {
  if (!value || typeof value !== 'object') return false;
  const v = value as Record<string, unknown>;
  return (
    v['confirmed'] === true &&
    ['IN_PERSON', 'KNOWN_CHANNEL', 'INSTITUTION_PROCESS'].includes(String(v['method'])) &&
    typeof v['reference'] === 'string' &&
    v['reference'].trim().length >= 3 &&
    v['reference'].length <= 120
  );
}
function version(api: MockApi, request: Request, row: Row) {
  const expected = requireIfMatch(api, request);
  if (expected instanceof Response) return expected;
  if (expected !== row.summary.rowVersion)
    return problem(api, 412, 'ETAG_MISMATCH', 'Version changed');
  return null;
}

/** UI demo handlers for the new routes only; backend security tests own scope/race guarantees. */
export function memberInvitationHandlers(api: MockApi): HttpHandler[] {
  return [
    http.get(`${ANY}/api/v1/admin/member-invitation-options`, ({ request }) => {
      const gate = access(api, request, false);
      if ('error' in gate) return gate.error;
      const q = new URL(request.url).searchParams.get('q')?.trim().toLowerCase() ?? '';
      const persons =
        q.length < 2
          ? []
          : api.world.people
              .filter(
                (p) =>
                  p.tenantId === gate.tenantId &&
                  p.status === 'ACTIVE' &&
                  `${p.firstName} ${p.middleName ?? ''} ${p.lastName}`.toLowerCase().includes(q),
              )
              .slice(0, 20)
              .map((p) => ({
                personId: p.id,
                displayName: `${p.firstName} ${p.lastName}`,
                rowVersion: p.rowVersion,
              }));
      return HttpResponse.json(
        { manualEnabled: true, emailEnabled: false, persons },
        { headers: { 'Cache-Control': 'no-store' } },
      );
    }),
    http.get(`${ANY}/api/v1/admin/member-invitations`, ({ request }) => {
      const gate = access(api, request, false);
      if ('error' in gate) return gate.error;
      const status = new URL(request.url).searchParams.get('status');
      const items = [...state(api).values()]
        .filter(
          (row) => row.tenantId === gate.tenantId && (!status || row.summary.status === status),
        )
        .map((row) => summary(row, gate.session.account.actorId));
      return HttpResponse.json(
        { items, nextCursor: null },
        { headers: { 'Cache-Control': 'no-store' } },
      );
    }),
    http.post(`${ANY}/api/v1/admin/member-invitations`, async ({ request }) => {
      const gate = commandAccess(api, request);
      if ('error' in gate) return gate.error;
      const body = await readJson<Record<string, unknown>>(request);
      const person = api.world.people.find(
        (p) => p.id === body?.['personId'] && p.tenantId === gate.tenantId && p.status === 'ACTIVE',
      );
      if (
        !person ||
        !validVerification(body?.['verification']) ||
        body?.['deliveryChannel'] !== 'MANUAL' ||
        typeof body?.['recipientEmail'] !== 'string'
      )
        return problem(api, 400, 'INVALID_REQUEST_BODY', 'Invalid request');
      if (
        [...state(api).values()].some(
          (row) =>
            row.summary.personId === person.id &&
            ['AWAITING_APPROVAL', 'PENDING'].includes(row.summary.status),
        )
      )
        return problem(api, 409, 'INVITATION_PENDING_EXISTS', 'Invitation exists');
      const email = body['recipientEmail'] as string;
      const at = email.indexOf('@');
      const now = new Date();
      const invitationId = crypto.randomUUID();
      const row: Row = {
        tenantId: gate.tenantId,
        makerActorId: gate.session.account.actorId,
        summary: {
          invitationId,
          personId: person.id,
          personDisplayName: `${person.firstName} ${person.lastName}`,
          maskedRecipient: at > 0 ? `${email[0]}***${email.slice(at)}` : '***',
          status: 'AWAITING_APPROVAL',
          deliveryChannel: 'MANUAL',
          deliveryStatus: 'AWAITING_APPROVAL',
          rowVersion: 1,
          createdAt: now.toISOString(),
          expiresAt: new Date(now.getTime() + 24 * 60 * 60_000).toISOString(),
        },
      };
      state(api).set(invitationId, row);
      return response(row, gate.session.account.actorId);
    }),
    http.get(`${ANY}/api/v1/admin/member-invitations/:invitationId`, ({ request, params }) => {
      const gate = access(api, request, false);
      if ('error' in gate) return gate.error;
      const row = state(api).get(String(params['invitationId']));
      if (!row || row.tenantId !== gate.tenantId)
        return problem(api, 404, 'INVITATION_UNAVAILABLE', 'Unavailable');
      return response(row, gate.session.account.actorId);
    }),
    http.post(
      `${ANY}/api/v1/admin/member-invitations/:invitationId/approve`,
      async ({ request, params }) => {
        const gate = commandAccess(api, request);
        if ('error' in gate) return gate.error;
        const row = state(api).get(String(params['invitationId']));
        if (!row || row.tenantId !== gate.tenantId)
          return problem(api, 404, 'INVITATION_UNAVAILABLE', 'Unavailable');
        const stale = version(api, request, row);
        if (stale) return stale;
        const body = await readJson<Record<string, unknown>>(request);
        if (!validVerification(body?.['verification']))
          return problem(api, 400, 'INVALID_REQUEST_BODY', 'Invalid request');
        if (
          row.makerActorId === gate.session.account.actorId ||
          row.summary.status !== 'AWAITING_APPROVAL'
        )
          return problem(api, 409, 'INVITATION_STATE_CONFLICT', 'Cannot approve');
        row.checkerActorId = gate.session.account.actorId;
        row.summary = {
          ...row.summary,
          status: 'PENDING',
          deliveryStatus: 'READY_FOR_HANDOFF',
          rowVersion: row.summary.rowVersion + 1,
        };
        return response(row, gate.session.account.actorId);
      },
    ),
    http.post(
      `${ANY}/api/v1/admin/member-invitations/:invitationId/handoff`,
      ({ request, params }) => {
        const gate = commandAccess(api, request);
        if ('error' in gate) return gate.error;
        const row = state(api).get(String(params['invitationId']));
        if (!row || row.tenantId !== gate.tenantId)
          return problem(api, 404, 'INVITATION_UNAVAILABLE', 'Unavailable');
        const stale = version(api, request, row);
        if (stale) return stale;
        if (row.summary.status !== 'PENDING')
          return problem(api, 409, 'INVITATION_STATE_CONFLICT', 'Cannot hand off');
        row.proof = `mock-${crypto.randomUUID()}`;
        row.summary = {
          ...row.summary,
          deliveryStatus: 'MANUAL_HANDOFF',
          rowVersion: row.summary.rowVersion + 1,
        };
        return HttpResponse.json(
          {
            code: row.proof,
            expiresAt: row.summary.expiresAt,
            rowVersion: row.summary.rowVersion,
            deliveryChannel: 'MANUAL',
            deliveryStatus: 'MANUAL_HANDOFF',
          },
          { headers: { ETag: etagOf(row.summary.rowVersion), 'Cache-Control': 'no-store' } },
        );
      },
    ),
    http.post(
      `${ANY}/api/v1/admin/member-invitations/:invitationId/cancel`,
      ({ request, params }) => {
        const gate = commandAccess(api, request);
        if ('error' in gate) return gate.error;
        const row = state(api).get(String(params['invitationId']));
        if (!row || row.tenantId !== gate.tenantId)
          return problem(api, 404, 'INVITATION_UNAVAILABLE', 'Unavailable');
        const stale = version(api, request, row);
        if (stale) return stale;
        if (!['AWAITING_APPROVAL', 'PENDING'].includes(row.summary.status))
          return problem(api, 409, 'INVITATION_STATE_CONFLICT', 'Cannot cancel');
        delete row.proof;
        row.summary = {
          ...row.summary,
          status: 'CANCELLED',
          deliveryStatus: 'CANCELLED',
          rowVersion: row.summary.rowVersion + 1,
        };
        return response(row, gate.session.account.actorId);
      },
    ),
  ];
}
