import { appOfGrant, withinPeriod, type MockApi, type MockSession } from './handlers';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const validId = (id: string | null): id is string =>
  typeof id === 'string' && UUID.test(id) && id !== '00000000-0000-0000-0000-000000000000';

export type DocumentAuthority =
  | { kind: 'denied' }
  | { kind: 'tenant' }
  | { kind: 'organizations'; ids: string[] }
  | { kind: 'person'; personId: string };

/** A permission's own active, app-filtered grant pairs determine its document boundary. */
export function documentAuthority(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  permission: string,
  requireExplicitScopes = false,
): DocumentAuthority {
  const tenant = api.world.tenants.find((row) => row.id === tenantId);
  if (!tenant) return { kind: 'denied' };
  const now = new Date().toISOString();
  const active = session.account.memberships.filter(
    (grant) =>
      grant.tenantCode === tenant.code &&
      !grant.membershipOnly &&
      !grant.validityEmpty &&
      withinPeriod(now, grant.validFrom ?? null, grant.validTo ?? null),
  );
  const grants = active.filter(
    (grant) =>
      grant.permissions.includes(permission) &&
      session.app !== null &&
      appOfGrant(grant.scopes) === session.app,
  );

  if (session.app === 'member') {
    // Resolve the unique member-app person, then require this permission's own PERSON grant.
    const people = new Set(
      active
        .filter((grant) => appOfGrant(grant.scopes) === 'member')
        .flatMap((grant) => (grant.scopes ?? []).filter((scope) => scope.type === 'PERSON'))
        .map((scope) => scope.id),
    );
    if (people.size !== 1) return { kind: 'denied' };
    const personId = [...people][0] ?? null;
    if (!validId(personId)) return { kind: 'denied' };
    return grants.some((grant) =>
      (grant.scopes ?? []).some((scope) => scope.type === 'PERSON' && scope.id === personId),
    )
      ? { kind: 'person', personId }
      : { kind: 'denied' };
  }

  if (session.app !== 'provider' && session.app !== 'backoffice') return { kind: 'denied' };
  const ids = new Set<string>();
  for (const grant of grants) {
    // Existing mock seed rows without scopes encode an explicit TENANT grant. This is a
    // fixture convention, not proof of runtime permission provenance.
    const scopes = grant.scopes?.length
      ? grant.scopes
      : requireExplicitScopes
        ? []
        : [{ type: 'TENANT', id: null }];
    for (const scope of scopes) {
      if (scope.type === 'TENANT' && scope.id === null) return { kind: 'tenant' };
      if (scope.type === 'ORGANIZATION' && validId(scope.id)) ids.add(scope.id);
    }
  }
  return ids.size > 0 ? { kind: 'organizations', ids: [...ids] } : { kind: 'denied' };
}

export function documentOwnerAllowed(
  authority: DocumentAuthority,
  ownerOrganizationId: string | null | undefined,
  ownerPersonId: string | null | undefined = null,
): boolean {
  switch (authority.kind) {
    case 'tenant':
      return true;
    case 'person':
      return ownerPersonId != null && ownerPersonId === authority.personId;
    case 'organizations':
      return ownerOrganizationId == null || authority.ids.includes(ownerOrganizationId);
    case 'denied':
      return false;
  }
}

export function documentUploadOwnerAllowed(
  authority: DocumentAuthority,
  ownerOrganizationId: string | null | undefined,
  ownerPersonId: string | null | undefined = null,
): boolean {
  return authority.kind === 'person'
    ? ownerPersonId != null && ownerPersonId === authority.personId
    : authority.kind === 'tenant' ||
        (authority.kind === 'organizations' &&
          (ownerOrganizationId == null || authority.ids.includes(ownerOrganizationId)));
}
