import type { MockWorld, StoredDocument, StoredMedicalReport } from './data';
import {
  appOfGrant,
  personScope,
  withinPeriod,
  withinScope,
  type MockApi,
  type MockSession,
} from './handlers';
import { decideProjection, type AccessRequest } from './health-handlers';

type ReportPermission =
  | 'health.case.read'
  | 'health.medical_report.manage'
  | 'health.clinical.read'
  | 'health.sensitive.read';
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const NIL = '00000000-0000-0000-0000-000000000000';

/** The mock keeps the same logical-object confidentiality relation as migration 000072. */
const remembered = new WeakMap<MockWorld, Map<string, Set<string>>>();

function relations(world: MockWorld): Map<string, Set<string>> {
  let rows = remembered.get(world);
  if (!rows) {
    rows = new Map();
    for (const link of world.documentLinks) {
      if (link.aggregateType !== 'MEDICAL_REPORT') continue;
      const ids = rows.get(link.documentId) ?? new Set<string>();
      ids.add(link.aggregateId);
      rows.set(link.documentId, ids);
    }
    remembered.set(world, rows);
  }
  return rows;
}

export function rememberReportLink(world: MockWorld, documentId: string, reportId: string): void {
  const rows = relations(world);
  const ids = rows.get(documentId) ?? new Set<string>();
  ids.add(reportId);
  rows.set(documentId, ids);
}

export function reportRelations(world: MockWorld, documentId: string): string[] {
  const ids = new Set(relations(world).get(documentId) ?? []);
  for (const link of world.documentLinks) {
    if (link.documentId === documentId && link.aggregateType === 'MEDICAL_REPORT')
      ids.add(link.aggregateId);
  }
  return [...ids];
}

function scope(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  permission: ReportPermission,
): string[] | null {
  const tenant = api.world.tenants.find((row) => row.id === tenantId);
  if (!tenant) return [];
  const now = new Date().toISOString();
  const organizations = new Set<string>();
  for (const grant of session.account.memberships) {
    if (
      grant.tenantCode !== tenant.code ||
      grant.membershipOnly ||
      grant.validityEmpty ||
      !withinPeriod(now, grant.validFrom ?? null, grant.validTo ?? null) ||
      (session.app !== null && appOfGrant(grant.scopes) !== session.app) ||
      !grant.permissions.includes(permission)
    )
      continue;
    if (!grant.scopes?.length) return null;
    if (grant.scopes.some((item) => item.type === 'TENANT') && grant.scopes.length !== 1) continue;
    for (const item of grant.scopes) {
      if (item.type === 'TENANT' && item.id === null) return null;
      if (
        item.type === 'ORGANIZATION' &&
        item.id !== null &&
        UUID.test(item.id) &&
        item.id.toLowerCase() !== NIL
      )
        organizations.add(item.id);
    }
  }
  return [...organizations];
}

function clinicalAllowed(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  report: StoredMedicalReport,
  permission: 'health.clinical.read' | 'health.sensitive.read',
): boolean {
  if (withinScope(scope(api, session, tenantId, permission), report.issuingProviderOrganizationId))
    return true;
  const tenant = api.world.tenants.find((row) => row.id === tenantId);
  if (!tenant || personScope(api, session, tenantId) !== report.personId) return false;
  const now = new Date().toISOString();
  return session.account.memberships.some(
    (grant) =>
      grant.tenantCode === tenant.code &&
      !grant.membershipOnly &&
      !grant.validityEmpty &&
      withinPeriod(now, grant.validFrom ?? null, grant.validTo ?? null) &&
      (session.app === null || appOfGrant(grant.scopes) === session.app) &&
      grant.permissions.includes(permission) &&
      !grant.scopes?.some((item) => item.type === 'TENANT') &&
      grant.scopes?.some((item) => item.type === 'PERSON' && item.id === report.personId),
  );
}

export function reportTarget(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  reportId: string,
  permission: 'health.case.read' | 'health.medical_report.manage',
): StoredMedicalReport | undefined {
  const report = api.world.medicalReports.find(
    (row) => row.id === reportId && row.tenantId === tenantId,
  );
  if (!report) return undefined;
  return withinScope(
    scope(api, session, tenantId, permission),
    report.issuingProviderOrganizationId,
  )
    ? report
    : undefined;
}

export type ReportDisclosure = 'allowed' | 'denied' | 'purpose';

export function reportDisclosure(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  document: StoredDocument,
  req: AccessRequest,
): ReportDisclosure {
  let purposeMissing = false;
  for (const id of reportRelations(api.world, document.id)) {
    const report = reportTarget(api, session, tenantId, id, 'health.case.read');
    if (
      !report ||
      req.financialOnly ||
      !clinicalAllowed(api, session, tenantId, report, 'health.clinical.read')
    )
      return 'denied';
    const sensitivity =
      report.caseId === null
        ? 'STANDARD'
        : (api.world.healthCases.find(
            (row) => row.id === report.caseId && row.tenantId === tenantId,
          )?.sensitivity ?? 'STANDARD');
    if (
      sensitivity === 'SENSITIVE' &&
      !clinicalAllowed(api, session, tenantId, report, 'health.sensitive.read')
    )
      return 'denied';
    const decision = decideProjection(api, session, tenantId, sensitivity, req);
    if (decision.purposeMissing) {
      purposeMissing = true;
      continue;
    }
    if (decision.projection !== 'CLINICAL') return 'denied';
  }
  return purposeMissing ? 'purpose' : 'allowed';
}

export function recordReportDocumentAccess(
  api: MockApi,
  session: MockSession,
  tenantId: string,
  document: StoredDocument,
  req: AccessRequest,
  accessType: 'SEARCH' | 'VIEW',
  outcome: 'SUCCESS' | 'DENIED',
): void {
  for (const id of reportRelations(api.world, document.id)) {
    const report = api.world.medicalReports.find(
      (row) => row.id === id && row.tenantId === tenantId,
    );
    if (!report) continue;
    if (outcome === 'DENIED') {
      const eligible =
        reportTarget(api, session, tenantId, id, 'health.case.read') &&
        clinicalAllowed(api, session, tenantId, report, 'health.clinical.read');
      const sensitive =
        report.caseId !== null &&
        api.world.healthCases.some(
          (row) =>
            row.id === report.caseId &&
            row.tenantId === tenantId &&
            row.sensitivity === 'SENSITIVE',
        );
      if (!eligible || !sensitive) continue;
    }
    api.world.healthAccessEvents.push({
      tenantId,
      id: api.world.nextId(),
      occurredAt: new Date().toISOString(),
      actorId: session.account.actorId,
      membershipId: null,
      personId: report.personId,
      resourceType: 'MEDICAL_REPORT',
      resourceId: report.id,
      accessType,
      purposeCode: req.purposeCode || null,
      reasonText: req.reasonText || null,
      outcome,
    });
  }
}
