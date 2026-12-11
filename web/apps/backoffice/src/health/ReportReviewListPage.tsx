import type { MedicalReportStatus } from '@kapsora/api-client';
import { usePermission, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  EmptyState,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
} from '@kapsora/ui';
import { Link } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { useOrganizationName, usePersonName } from '../claims/names';
import { useReports } from '../claims/queries';
import { reportTone } from '../claims/status';
import { problemOf } from '../problems';
import { useOps } from '../api';

const STATUSES: MedicalReportStatus[] = ['SUBMITTED', 'UNDER_REVIEW', 'APPROVED', 'REJECTED'];

function PersonCell({ personId }: { personId: string }) {
  const name = usePersonName(personId);
  return <>{name === undefined ? '…' : (name ?? '—')}</>;
}
function ProviderCell({ organizationId }: { organizationId: string | null | undefined }) {
  const name = useOrganizationName(organizationId);
  if (!organizationId) return <>—</>;
  return <>{name === undefined ? '…' : (name ?? '—')}</>;
}

/**
 * The reports sent to medical review, newest first. It opens on every status, so a report
 * the reviewer just decided is still found here; the status filter narrows it to the queue.
 */
export function ReportReviewListPage() {
  const { t } = useTranslation();
  const [status, setStatus] = useState<MedicalReportStatus | ''>('');
  const [createdFrom, setCreatedFrom] = useState('');
  const [createdTo, setCreatedTo] = useState('');
  const [creatorId, setCreatorId] = useState('');
  const ops = useOps();
  const tenantId = useTenantId();
  const creators = useQuery({
    queryKey: ['medical-report-creators', tenantId],
    queryFn: () => ops.reports.creators(tenantId),
  });
  const canReadOrganizations = usePermission('organization.read');
  const query = useReports({
    ...(status ? { status } : {}),
    limit: 50,
    ...(createdFrom ? { createdFrom } : {}),
    ...(createdTo ? { createdTo } : {}),
    ...(creatorId ? { creatorId } : {}),
  });
  const rows = query.data?.pages.flatMap((page) => page.items) ?? [];
  const firstPageError = query.isError && rows.length === 0;

  return (
    <>
      <PageHeader title={t('review.report.listTitle')} description={t('review.report.listIntro')} />
      <div className="mb-3 flex flex-wrap items-end gap-3">
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('health.reports.columns.status')}</span>
          <Select
            name="status"
            value={status}
            onChange={(e) => setStatus(e.target.value as MedicalReportStatus | '')}
            placeholder={t('health.reports.search.allStatuses')}
            options={STATUSES.map((s) => ({ value: s, label: t(`health.reports.status.${s}`) }))}
          />
        </label>
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('health.reports.search.createdFrom')}</span>
          <Input type="date" value={createdFrom} onChange={(e) => setCreatedFrom(e.target.value)} />
        </label>
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('health.reports.search.createdTo')}</span>
          <Input
            type="date"
            min={createdFrom || undefined}
            value={createdTo}
            onChange={(e) => setCreatedTo(e.target.value)}
          />
        </label>
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('health.reports.search.creator')}</span>
          <Select
            value={creatorId}
            onChange={(e) => setCreatorId(e.target.value)}
            placeholder={t('health.reports.search.allCreators')}
            options={(creators.data?.items ?? []).map((creator) => ({
              value: creator.id,
              label: creator.displayName,
            }))}
          />
        </label>
        <Button
          variant="secondary"
          onClick={() => {
            setStatus('');
            setCreatedFrom('');
            setCreatedTo('');
            setCreatorId('');
          }}
        >
          {t('health.reports.search.reset')}
        </Button>
      </div>
      {query.isPending ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : firstPageError ? (
        <ProblemAlert
          problem={problemOf(query.error)}
          actions={
            <Button variant="secondary" onClick={() => void query.refetch()}>
              {t('common.retry')}
            </Button>
          }
        />
      ) : rows.length === 0 ? (
        <EmptyState title={t('review.report.empty')} />
      ) : (
        <Table data-testid="report-table">
          <THead>
            <TR>
              <TH>{t('health.reports.columns.reference')}</TH>
              <TH>{t('health.reports.columns.status')}</TH>
              <TH>{t('claims.columns.member')}</TH>
              {canReadOrganizations ? <TH>{t('review.report.provider')}</TH> : null}
              <TH>{t('health.reports.columns.valid')}</TH>
            </TR>
          </THead>
          <TBody>
            {rows.map((r) => (
              <TR key={r.id} data-status={r.status}>
                <TD>
                  <Link
                    to="/medical-reports/$reportId"
                    params={{ reportId: r.id }}
                    className="font-mono underline-offset-2 hover:underline"
                  >
                    {r.reference} · v{r.versionNo}
                  </Link>
                </TD>
                <TD>
                  <Badge tone={reportTone(r.status)}>
                    {t(`health.reports.status.${r.status}`)}
                  </Badge>
                </TD>
                <TD>
                  <PersonCell personId={r.personId} />
                </TD>
                {canReadOrganizations ? (
                  <TD>
                    <ProviderCell organizationId={r.issuingProviderOrganizationId} />
                  </TD>
                ) : null}
                <TD>
                  {formatDate(r.validFrom)} – {formatDate(r.validTo)}
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      )}
      {rows.length > 0 && query.isFetchNextPageError && query.error ? (
        <ProblemAlert
          problem={problemOf(query.error)}
          actions={
            <Button variant="secondary" onClick={() => void query.fetchNextPage()}>
              {t('common.retry')}
            </Button>
          }
        />
      ) : null}
      {rows.length > 0 && query.hasNextPage && !query.isFetchNextPageError ? (
        <Button
          variant="secondary"
          className="mt-4"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {query.isFetchingNextPage ? t('common.loading') : t('common.loadMore')}
        </Button>
      ) : null}
    </>
  );
}
