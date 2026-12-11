import { appOfGrant, withinPeriod, type MockApi, type MockSession } from './handlers';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const validId = (id: string | null | undefined): id is string =>
  typeof id === 'string' && UUID.test(id) && id !== '00000000-0000-0000-0000-000000000000';

/** Each permission contributes its own provider/person alternative; member access stays personal. */
export function requestAuthorityAllows(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  permissions: readonly string[],
  personId: string,
  providerId: string | null | undefined,
): boolean {
  const tenant = api.world.tenants.find((row) => row.id === tenantId);
  if (!tenant) return false;
  const now = new Date().toISOString();
  const grants = session.account.memberships.filter(
    (grant) =>
      grant.tenantCode === tenant.code &&
      !grant.membershipOnly &&
      !grant.validityEmpty &&
      withinPeriod(now, grant.validFrom ?? null, grant.validTo ?? null),
  );
  const people = new Set(
    grants.flatMap((grant) =>
      (grant.scopes ?? [])
        .filter((scope) => scope.type === 'PERSON' && validId(scope.id))
        .map((scope) => scope.id!),
    ),
  );
  const boundPerson = people.size === 1 ? [...people][0] : undefined;
  if (session.app === 'member' && (!boundPerson || personId !== boundPerson)) return false;
  return grants.some((grant) => {
    if (!permissions.some((permission) => grant.permissions.includes(permission))) return false;
    // Existing mock seed rows without scopes represent an explicit tenant grant.
    const scopes = grant.scopes?.length ? grant.scopes : [{ type: 'TENANT', id: null }];
    return scopes.some(
      (scope) =>
        (session.app === null || appOfGrant([scope]) === session.app) &&
        ((scope.type === 'TENANT' && scope.id === null) ||
          (scope.type === 'ORGANIZATION' && validId(scope.id) && scope.id === providerId) ||
          (scope.type === 'PERSON' &&
            validId(scope.id) &&
            scope.id === boundPerson &&
            personId === boundPerson)),
    );
  });
}

export const authorizationReadPermissions = [
  'authorization.manage',
  'fulfilment.record',
  'service_request.read',
] as const;
