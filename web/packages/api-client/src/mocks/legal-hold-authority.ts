import { appOfGrant, withinPeriod, type MockApi, type MockSession } from './handlers';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const ZERO = '00000000-0000-0000-0000-000000000000';
const validId = (id: string | null | undefined): id is string =>
  typeof id === 'string' && UUID.test(id) && id.toLowerCase() !== ZERO;

export type LegalHoldAuthority =
  { kind: 'denied' } | { kind: 'tenant' } | { kind: 'organizations'; ids: string[] };

/** Only the legal-hold permission's own active staff-app grants supply its scope. */
export function legalHoldAuthority(
  api: MockApi,
  session: MockSession,
  tenantId: string,
): LegalHoldAuthority {
  if (!validId(session.account.actorId)) return { kind: 'denied' };
  if (session.app !== 'provider' && session.app !== 'backoffice') return { kind: 'denied' };
  const tenant = api.world.tenants.find((row) => row.id === tenantId);
  if (!tenant) return { kind: 'denied' };

  const now = new Date().toISOString();
  const ids = new Set<string>();
  for (const grant of session.account.memberships) {
    if (
      grant.tenantCode !== tenant.code ||
      grant.membershipOnly ||
      grant.validityEmpty ||
      !withinPeriod(now, grant.validFrom ?? null, grant.validTo ?? null) ||
      !grant.permissions.includes('document.legal_hold.manage') ||
      appOfGrant(grant.scopes) !== session.app
    ) {
      continue;
    }
    // Missing scopes grant no authority. Malformed entries are skipped individually so
    // another valid grant still works; duplicates cannot broaden the resulting set.
    for (const scope of grant.scopes ?? []) {
      if (scope.type === 'TENANT' && scope.id === null && session.app === 'backoffice') {
        return { kind: 'tenant' };
      }
      if (scope.type === 'ORGANIZATION' && validId(scope.id) && session.app === 'provider') {
        ids.add(scope.id);
      }
    }
  }
  return ids.size > 0 ? { kind: 'organizations', ids: [...ids] } : { kind: 'denied' };
}

export function legalHoldObjectAllowed(
  authority: LegalHoldAuthority,
  ownerOrganizationId: string | null,
): boolean {
  return (
    authority.kind === 'tenant' ||
    (authority.kind === 'organizations' &&
      (ownerOrganizationId === null || authority.ids.includes(ownerOrganizationId)))
  );
}
