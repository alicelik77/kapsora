import type { AccessContext } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import { ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';

import { PurposeDialog } from '../../../backoffice/src/health/PurposeDialog';
import { accessFor, needsPurpose, useAccessState } from '../../../backoffice/src/health/access';
import { problemOf } from '../problems';
import { useOps } from '../services';

export interface ReportCandidateScope {
  programId: string;
  personId: string;
  caseId?: string;
  providerOrganizationId: string;
  serviceDefinitionId: string;
  serviceDate: string;
}

export function ReportCandidateSelect({
  scope,
  value,
  onChange,
  disabled,
  clinical,
  accessOverride,
}: {
  scope: ReportCandidateScope;
  value: string;
  onChange: (id: string) => void;
  disabled?: boolean;
  clinical: boolean;
  accessOverride?: AccessContext | undefined;
}) {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const ops = useOps();
  const canClinical = usePermission('health.clinical.read');
  const gate = useAccessState(scope.caseId || scope.personId);
  const access = accessOverride ?? accessFor(gate.state);
  const enabled =
    clinical &&
    canClinical &&
    !gate.state.declined &&
    Boolean(
      scope.programId &&
      scope.personId &&
      scope.providerOrganizationId &&
      scope.serviceDefinitionId &&
      scope.serviceDate,
    );
  const query = useQuery({
    queryKey: ['provider', tenantId, actorId, 'required-report-candidates', scope, access ?? null],
    queryFn: () =>
      ops.reports.requiredCandidates(
        tenantId,
        {
          programId: scope.programId,
          personId: scope.personId,
          ...(scope.caseId ? { caseId: scope.caseId } : {}),
          providerOrganizationId: scope.providerOrganizationId,
          serviceDefinitionId: scope.serviceDefinitionId,
          serviceDate: scope.serviceDate,
        },
        access,
      ),
    enabled,
    retry: false,
  });
  if (!clinical || !canClinical || gate.state.declined)
    return <p className="text-fg-muted text-xs">{t('claims.reportPicker.financial')}</p>;
  return (
    <div className="grid gap-1 text-sm" data-testid="report-candidate-picker">
      <label
        className="font-medium"
        htmlFor={`report-${scope.caseId ?? scope.personId}-${scope.serviceDefinitionId}`}
      >
        {t('claims.reportPicker.label')}
      </label>
      {needsPurpose(query.error) && !gate.state.purpose && !gate.state.declined ? (
        <PurposeDialog
          open
          defaultPurpose="CLAIM_REVIEW"
          onGrant={gate.grant}
          onDecline={gate.decline}
        />
      ) : null}
      <Select
        id={`report-${scope.caseId ?? scope.personId}-${scope.serviceDefinitionId}`}
        value={value}
        disabled={disabled || !enabled || query.isPending || query.isError}
        onChange={(event) => onChange(event.target.value)}
        placeholder={t('claims.reportPicker.none')}
        options={(query.data?.items ?? []).map((item) => ({
          value: item.id,
          label: `${item.reference} · v${item.versionNo} · ${formatDate(item.validFrom)}–${formatDate(item.validTo)}`,
        }))}
      />
      {query.isPending && enabled ? (
        <span className="text-fg-muted flex items-center gap-1 text-xs">
          <Spinner /> {t('common.loading')}
        </span>
      ) : null}
      {query.isError && !needsPurpose(query.error) ? (
        <ProblemAlert problem={problemOf(query.error)} />
      ) : null}
      {!query.isPending && query.data?.items.length === 0 ? (
        <p className="text-fg-muted text-xs">{t('claims.reportPicker.empty')}</p>
      ) : null}
      {value && !query.data?.items.some((item) => item.id === value) && !query.isPending ? (
        <p role="alert" className="text-danger text-xs">
          {t('claims.reportPicker.stale')}
        </p>
      ) : null}
    </div>
  );
}
