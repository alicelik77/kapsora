import type { DashboardFilter } from '@kapsora/api-client';
import { formatDateTime, formatMoney, useTranslation } from '@kapsora/i18n';
import { Card, ProblemAlert, Spinner } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';
import { usePermission } from '@kapsora/auth';
import type { ReactNode } from 'react';

import { problemOf } from '../problems';
import { presentationCopy } from '../presentationCopy';
import { useDashboard } from './queries';

/**
 * The list a figure's filter leads to, but only when that list reproduces the figure
 * exactly. The list endpoints take one status and no date window, so a filter naming two
 * statuses, an aging bucket or a due window has no list that counts the same rows — and a
 * link to a list that shows a different number is worse than no link.
 */
function exactTarget(filter: DashboardFilter): ReactNode | null {
  const windowed =
    filter.dueFrom || filter.dueTo || filter.dueBefore || filter.agingBucket ? true : false;
  if (filter.resource === 'workItems') return 'worklist';
  if (windowed || (filter.statuses ?? []).length !== 1) return null;
  return filter.resource === 'claims' ? 'claims' : null;
}

function FigureLabel({ filter, children }: { filter: DashboardFilter; children: ReactNode }) {
  const target = exactTarget(filter);
  const canReadClaims = usePermission('claim.read');
  const canReadWorklist = usePermission('worklist.read');
  const className = 'text-primary underline underline-offset-4';
  if (target === 'claims' && canReadClaims) {
    const status = filter.statuses![0]!;
    return (
      <Link to="/claims" search={{ status: status as never }} className={className}>
        {children}
      </Link>
    );
  }
  if (target === 'worklist' && canReadWorklist) {
    return (
      <Link to="/worklist" search={{ view: 'overdue' }} className={className}>
        {children}
      </Link>
    );
  }
  return <span>{children}</span>;
}

/** One figure as a row: the label, the count, the amount — the figures block's grammar. */
function FigureRow({
  filter,
  label,
  count,
  amount,
  note,
  testId,
}: {
  filter: DashboardFilter;
  label: string;
  count: number;
  amount?: string | null;
  note?: string | null;
  testId?: string;
}) {
  return (
    <li
      className="border-line col-span-3 grid grid-cols-subgrid items-baseline gap-y-0.5 border-b py-2.5 text-sm last:border-b-0"
      {...(testId ? { 'data-testid': testId } : {})}
    >
      <span className="min-w-0">
        <FigureLabel filter={filter}>{label}</FigureLabel>
        {note ? <span className="text-fg-muted block text-xs">{note}</span> : null}
      </span>
      <span className="text-fg text-right font-semibold whitespace-nowrap tabular-nums">
        {count}
      </span>
      <span className="text-right whitespace-nowrap tabular-nums">
        {amount === undefined || amount === null ? '' : formatMoney(amount, 'TRY')}
      </span>
    </li>
  );
}

/** A server-reported waiting figure, with its count first and optional amount and age below. */
function WaitingMetric({
  filter,
  label,
  count,
  amount,
  note,
  testId,
  countLabel,
  amountLabel,
  overdue = false,
}: {
  filter: DashboardFilter;
  label: string;
  count: number;
  amount?: string | null;
  note?: string | null;
  testId?: string;
  countLabel: string;
  amountLabel: string;
  overdue?: boolean;
}) {
  return (
    <li
      className="bg-surface-raised flex min-w-0 flex-col px-4 py-4 sm:last:col-span-2 xl:last:col-span-1"
      {...(testId ? { 'data-testid': testId } : {})}
    >
      <div className="text-fg text-sm font-medium leading-5">
        <FigureLabel filter={filter}>{label}</FigureLabel>
      </div>
      <div className="mt-3 flex items-baseline gap-2">
        <strong
          className={`text-3xl leading-none font-semibold tracking-tight tabular-nums ${overdue && count > 0 ? 'text-danger' : 'text-fg'}`}
        >
          {count}
        </strong>
        <span className="text-fg-muted text-xs">{countLabel}</span>
      </div>
      {amount !== undefined && amount !== null ? (
        <div className="mt-2 text-xs tabular-nums">
          <span className="text-fg-muted">{amountLabel} </span>
          <span className="text-fg font-medium">{formatMoney(amount, 'TRY')}</span>
        </div>
      ) : null}
      {note ? <p className="text-fg-muted mt-auto pt-2 text-xs leading-4">{note}</p> : null}
    </li>
  );
}

/** Waiting work first, then supporting claim status and aging. */
export function Dashboard() {
  const { t, i18n } = useTranslation();
  const copy = presentationCopy(i18n.language);
  const dashboard = useDashboard();
  if (dashboard.isPending) {
    return (
      <p className="text-fg-muted flex items-center gap-2 text-sm" aria-busy="true">
        <Spinner /> {t('billing.report.dashboardLoading')}
      </p>
    );
  }
  if (dashboard.isError) return <ProblemAlert problem={problemOf(dashboard.error)} />;
  const d = dashboard.data;

  return (
    <section aria-labelledby="dashboard-heading" className="grid gap-4" data-testid="dashboard">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h2 id="dashboard-heading" className="text-fg text-base font-semibold">
          {t('billing.report.dashboardTitle')}
        </h2>
        <span className="text-fg-muted text-xs">
          {t('billing.report.asOf')} {formatDateTime(d.asOf)}
        </span>
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        <section className="lg:col-span-2" data-testid="dashboard-waiting">
          <h3 className="text-fg text-base font-semibold">{t('billing.report.waiting')}</h3>
          <ul className="bg-line border-line mt-3 grid gap-px overflow-hidden rounded-xl border sm:grid-cols-2 xl:grid-cols-5">
            <WaitingMetric
              filter={d.batchesAwaitingReview.filter}
              label={t('billing.report.batchesAwaitingReview')}
              count={d.batchesAwaitingReview.batchCount}
              amount={d.batchesAwaitingReview.submittedTotal}
              countLabel={copy.count}
              amountLabel={copy.amount}
              note={
                d.batchesAwaitingReview.oldestSubmittedAt
                  ? `${t('billing.report.oldest')} ${formatDateTime(d.batchesAwaitingReview.oldestSubmittedAt)}`
                  : null
              }
              testId="dashboard-batches"
            />
            <WaitingMetric
              filter={d.settlements.dueSoonFilter}
              label={t('billing.report.settlementsDueSoon')}
              count={d.settlements.dueSoonCount}
              amount={d.settlements.dueSoonTotal}
              countLabel={copy.count}
              amountLabel={copy.amount}
              testId="dashboard-due-soon"
            />
            <WaitingMetric
              filter={d.settlements.overdueFilter}
              label={t('billing.report.settlementsOverdue')}
              count={d.settlements.overdueCount}
              amount={d.settlements.overdueTotal}
              countLabel={copy.count}
              amountLabel={copy.amount}
              testId="dashboard-overdue"
              overdue
            />
            <WaitingMetric
              filter={d.reimbursements.filter}
              label={t('billing.report.reimbursementsWaiting')}
              count={d.reimbursements.reimbursementCount}
              amount={d.reimbursements.requestedTotal}
              countLabel={copy.count}
              amountLabel={copy.amount}
              note={
                d.reimbursements.oldestSubmittedAt
                  ? `${t('billing.report.oldest')} ${formatDateTime(d.reimbursements.oldestSubmittedAt)}`
                  : null
              }
            />
            <WaitingMetric
              filter={d.workItemsPastSla.filter}
              label={t('billing.report.workItemsPastSla')}
              count={d.workItemsPastSla.itemCount}
              countLabel={copy.count}
              amountLabel={copy.amount}
              note={
                d.workItemsPastSla.oldestDueAt
                  ? `${t('billing.report.slaDue')} ${formatDateTime(d.workItemsPastSla.oldestDueAt)}`
                  : null
              }
              testId="dashboard-workitems"
              overdue
            />
          </ul>
        </section>
        <Card data-testid="dashboard-claims">
          <h3 className="text-sm font-semibold">{t('billing.report.claimsByStatus')}</h3>
          <ul className="mt-3 grid grid-cols-[minmax(0,1fr)_auto_auto] gap-x-4">
            <li
              aria-hidden="true"
              className="text-fg-muted col-span-3 grid grid-cols-subgrid border-line border-b pb-2 text-xs font-semibold uppercase"
            >
              <span></span>
              <span className="text-right">{copy.count}</span>
              <span className="text-right">{copy.amount}</span>
            </li>
            {d.claimsByStatus.map((row) => (
              <FigureRow
                key={row.status}
                filter={row.filter}
                label={t(`claims.status.${row.status}`)}
                count={row.claimCount}
                amount={row.approvedTotal}
                testId={`claims-${row.status}`}
              />
            ))}
          </ul>
        </Card>
        <Card data-testid="dashboard-aging">
          <h3 className="text-sm font-semibold">{t('billing.report.claimAging')}</h3>
          {/* A row of zeros is not a table worth reading: when no claim waits in any bucket the
              card says so in a sentence. */}
          {d.claimAging.every((row) => row.claimCount === 0) ? (
            <p className="text-fg-muted mt-3 text-sm" data-testid="dashboard-aging-empty">
              {t('billing.report.claimAgingEmpty')}
            </p>
          ) : (
            <ul className="mt-3 grid grid-cols-[minmax(0,1fr)_auto_auto] gap-x-4">
              <li
                aria-hidden="true"
                className="text-fg-muted col-span-3 grid grid-cols-subgrid border-line border-b pb-2 text-xs font-semibold uppercase"
              >
                <span></span>
                <span className="text-right">{copy.count}</span>
                <span className="text-right">{copy.amount}</span>
              </li>
              {d.claimAging.map((row) => (
                <FigureRow
                  key={row.bucket}
                  filter={row.filter}
                  label={t(`billing.report.aging.${row.bucket}`)}
                  count={row.claimCount}
                  amount={row.approvedTotal}
                />
              ))}
            </ul>
          )}
        </Card>
      </div>
    </section>
  );
}
