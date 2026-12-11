import type { Batch, BatchStatus } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  FormField,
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
  useMinWidth,
} from '@kapsora/ui';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useMemo, useState } from 'react';

import { directoryContextKey } from '../api';
import { problemOf } from '../problems';
import { BillingNav } from './BillingNav';
import { BATCH_REVIEW_STATUSES, canRetainListRows } from './listSearch';
import { useBatches } from './queries';
import { useOps } from '../api';
import {
  RecordSearchFilters,
  activeRecordFilters,
  type RecordFilters,
} from '../RecordSearchFilters';
import { batchTone } from './status';
import { billingWorkflowCopy } from './workflowCopy';

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    first: 'İlk sayfa',
    next: 'Sonraki',
    pages: 'İcmal sayfaları',
    emptyPage: 'Bu sayfada icmal bulunamadı.',
    emptyFiltered: 'Bu durumda icmal bulunamadı.',
    draftPage: 'Bu sayfada incelemeye açılmış icmal yok. Sonraki sayfada olabilir.',
    noSubmitted: 'İncelemeye açılmış icmal bulunamadı.',
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    shown: (count: number) => `Bu sayfada ${count} icmal gösteriliyor.`,
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    first: 'First page',
    next: 'Next',
    pages: 'Batch pages',
    emptyPage: 'No batches on this page.',
    emptyFiltered: 'No batches match this status.',
    draftPage: 'No submitted batches on this page. There may be some on the next page.',
    noSubmitted: 'No submitted batches found.',
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    shown: (count: number) => `${count} batches shown on this page.`,
  },
};

/** The icmals providers sent, the ones waiting first. */
export function BatchReviewListPage() {
  const { t, i18n } = useTranslation();
  const pageCopy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const copy = billingWorkflowCopy(i18n.resolvedLanguage ?? i18n.language);
  const wide = useMinWidth(768);
  const canReview = usePermission('batch.review');
  const canRead = usePermission('invoice.read');
  const tenantId = useTenantId();
  const readContext = useSession(directoryContextKey);
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/billing/batches' });
  const status = BATCH_REVIEW_STATUSES.find((value) => value === search.status) ?? '';
  const createdDateFrom = search.createdDateFrom ?? '';
  const createdDateTo = search.createdDateTo ?? '';
  const creatorId = search.creatorId ?? '';
  const filters: RecordFilters = { createdDateFrom, createdDateTo, creatorId };
  const filterSearch = useMemo(
    () => ({
      ...(status ? { status } : {}),
      ...Object.fromEntries(
        Object.entries({ createdDateFrom, createdDateTo, creatorId }).filter(([, v]) => v),
      ),
    }),
    [createdDateFrom, createdDateTo, creatorId, status],
  );
  const ops = useOps();
  const cursor =
    typeof search.cursor === 'string' &&
    search.cursor.length <= 8192 &&
    /^[A-Za-z0-9_.-]+$/.test(search.cursor)
      ? search.cursor
      : undefined;
  const baseScope = `${tenantId}:${readContext}`;
  const scope = `${baseScope}:${JSON.stringify(filterSearch)}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope: baseScope,
    byStatus: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byStatus[status] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{ scope: string; rows: Batch[] } | null>(null);
  useEffect(() => {
    if (trail.scope !== baseScope && cursor)
      void navigate({ to: '/billing/batches', search: filterSearch, replace: true });
  }, [baseScope, cursor, filterSearch, navigate, trail.scope]);
  const batches = useBatches(
    {
      ...(status ? { status: status as BatchStatus } : {}),
      ...activeRecordFilters(filters),
      ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
    },
    canRead,
  );
  const readProblem = batches.isError ? problemOf(batches.error) : null;
  const mayRetain = canRead && readProblem !== null && canRetainListRows(readProblem.status);
  const retained = mayRetain && lastGood?.scope === scope ? lastGood : null;
  const unfilteredRows = !canRead
    ? []
    : batches.isError
      ? mayRetain
        ? (batches.data?.items ?? retained?.rows ?? [])
        : []
      : (batches.data?.items ?? []);
  const rows = unfilteredRows.filter((b) => b.status !== 'DRAFT');
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;
  const setStatus = (value: string) => {
    const nextStatus = BATCH_REVIEW_STATUSES.find((item) => item === value);
    void navigate({
      to: '/billing/batches',
      search: { ...activeRecordFilters(filters), ...(nextStatus ? { status: nextStatus } : {}) },
    });
  };

  return (
    <div className="grid gap-4">
      <PageHeader
        title={t('billing.office.batchesTitle')}
        description={t('billing.office.batchesIntro')}
      />
      <BillingNav />
      <p className="text-fg-muted text-sm" data-testid="batch-list-guidance">
        {canReview ? copy.listGuidance : copy.listReadOnly}
      </p>
      <div className="border-line bg-surface-raised rounded-xl border p-4 sm:p-5">
        <div className="flex flex-wrap items-end gap-3 sm:gap-5">
          <div className="flex flex-wrap gap-2" role="group" aria-label={copy.statusShortcuts}>
            {[
              { value: '', label: copy.all },
              { value: 'SUBMITTED', label: copy.submitted },
              { value: 'UNDER_REVIEW', label: copy.underReview },
            ].map((option) => (
              <Button
                key={option.value}
                size="sm"
                variant={status === option.value ? 'primary' : 'secondary'}
                aria-pressed={status === option.value}
                onClick={() => setStatus(option.value)}
              >
                {option.label}
              </Button>
            ))}
          </div>
          <FormField label={t('billing.office.status')} className="w-full max-w-xs gap-2 sm:w-56">
            <Select
              name="status"
              value={status}
              onChange={(e) => setStatus(e.target.value)}
              options={BATCH_REVIEW_STATUSES.map((s) => ({
                value: s,
                label: t(`billing.batchStatus.${s}`),
              }))}
              placeholder={t('billing.office.allStatuses')}
              className="w-full"
            />
          </FormField>
          <RecordSearchFilters
            key={baseScope}
            value={filters}
            scope={baseScope}
            kind="batches"
            load={(q, pageCursor) =>
              ops.billing.listBatchCreators(tenantId, {
                q,
                ...(pageCursor ? { cursor: pageCursor } : {}),
                limit: 50,
              })
            }
            onChange={(next) =>
              void navigate({
                to: '/billing/batches',
                search: { ...(status ? { status } : {}), ...activeRecordFilters(next) },
              })
            }
          />
        </div>
      </div>
      {canRead && batches.isPending && rows.length === 0 ? <Spinner /> : null}
      {readProblem ? (
        <ProblemAlert
          problem={readProblem}
          actions={
            canRead ? (
              <Button
                size="sm"
                variant="secondary"
                data-testid="batch-retry"
                onClick={() => void batches.refetch()}
              >
                {pageCopy.retry}
              </Button>
            ) : undefined
          }
        />
      ) : null}
      {batches.isError && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="batch-retained-notice">
          {pageCopy.retained}
        </p>
      ) : null}
      {canRead && !batches.isPending && !batches.isError && rows.length === 0 ? (
        <p
          className="text-fg-muted text-sm"
          data-tour={!effectiveCursor && !batches.data?.nextCursor ? 'batch-empty' : undefined}
        >
          {effectiveCursor
            ? pageCopy.emptyPage
            : batches.data?.nextCursor
              ? pageCopy.draftPage
              : status
                ? pageCopy.emptyFiltered
                : unfilteredRows.length > 0
                  ? pageCopy.noSubmitted
                  : t('billing.office.batchesEmpty')}
        </p>
      ) : null}
      {!wide && rows.length > 0 ? (
        <ul className="grid gap-2" data-testid="batch-table">
          {rows.map((b) => (
            <li
              key={b.id}
              className="bg-surface-raised border-line rounded-lg border p-3"
              data-testid="batch-row"
            >
              <div className="flex items-baseline justify-between gap-3">
                <Link
                  to="/billing/batches/$batchId"
                  data-tour={
                    b.status === 'SUBMITTED' || b.status === 'UNDER_REVIEW'
                      ? 'batch-result'
                      : undefined
                  }
                  params={{ batchId: b.id }}
                  className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                >
                  {b.reference}
                </Link>
                <Badge tone={batchTone(b.status)}>{t(`billing.batchStatus.${b.status}`)}</Badge>
              </div>
              <p className="mt-1 text-sm">{b.providerName ?? '…'}</p>
              <p className="text-fg-muted mt-1 flex justify-between text-sm">
                <span>
                  {formatDate(b.periodFrom)} – {formatDate(b.periodTo)}
                </span>
                <span className="text-fg font-mono tabular-nums">
                  {formatMoney(b.submittedTotal, b.currencyCode)}
                </span>
              </p>
              <Link
                to="/billing/batches/$batchId"
                params={{ batchId: b.id }}
                className="text-primary mt-2 inline-block text-sm font-medium underline-offset-4 hover:underline"
              >
                {canReview && (b.status === 'SUBMITTED' || b.status === 'UNDER_REVIEW')
                  ? copy.review
                  : copy.view}
              </Link>
            </li>
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="batch-table">
            <THead>
              <TR>
                <TH>{t('billing.office.reference')}</TH>
                <TH>{t('billing.office.provider')}</TH>
                <TH>{t('billing.office.period')}</TH>
                <TH>{t('billing.office.status')}</TH>
                <TH className="text-right">{t('billing.office.invoices')}</TH>
                <TH className="text-right">{t('billing.office.submitted')}</TH>
                <TH />
              </TR>
            </THead>
            <TBody>
              {rows.map((b) => (
                <TR key={b.id} data-testid="batch-row">
                  <TD className="whitespace-nowrap">
                    <Link
                      to="/billing/batches/$batchId"
                      data-tour={
                        b.status === 'SUBMITTED' || b.status === 'UNDER_REVIEW'
                          ? 'batch-result'
                          : undefined
                      }
                      params={{ batchId: b.id }}
                      className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                    >
                      {b.reference}
                    </Link>
                  </TD>
                  <TD>{b.providerName ?? '…'}</TD>
                  <TD className="whitespace-nowrap">
                    {formatDate(b.periodFrom)} – {formatDate(b.periodTo)}
                  </TD>
                  <TD>
                    <Badge tone={batchTone(b.status)}>{t(`billing.batchStatus.${b.status}`)}</Badge>
                  </TD>
                  <TD className="text-right font-mono tabular-nums">{b.invoiceCount}</TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(b.submittedTotal, b.currencyCode)}
                  </TD>
                  <TD>
                    <Link
                      to="/billing/batches/$batchId"
                      params={{ batchId: b.id }}
                      className="text-primary text-sm font-medium underline-offset-4 hover:underline"
                    >
                      {canReview && (b.status === 'SUBMITTED' || b.status === 'UNDER_REVIEW')
                        ? copy.review
                        : copy.view}
                    </Link>
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      ) : null}
      {rows.length > 0 ? (
        <p className="text-fg-muted text-sm">{pageCopy.shown(rows.length)}</p>
      ) : null}
      {canRead &&
      (!batches.isError || mayRetain) &&
      (effectiveCursor || (batches.isSuccess && batches.data.nextCursor)) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={pageCopy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="batch-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/billing/batches',
                search: {
                  ...filterSearch,
                  ...(previousCursor ? { cursor: previousCursor } : {}),
                },
              })
            }
          >
            {currentIndex < 0 && effectiveCursor ? pageCopy.first : pageCopy.previous}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            data-testid="batch-next"
            disabled={!batches.isSuccess || !batches.data.nextCursor}
            onClick={() => {
              const nextCursor = batches.data?.nextCursor;
              if (!nextCursor || !batches.data) return;
              setLastGood({ scope, rows: batches.data.items });
              setTrail((current) => ({
                scope: baseScope,
                byStatus: {
                  ...(current.scope === baseScope ? current.byStatus : {}),
                  [status]: [
                    ...cursors.slice(0, currentIndex + 1),
                    ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                    nextCursor,
                  ],
                },
              }));
              void navigate({
                to: '/billing/batches',
                search: {
                  ...filterSearch,
                  cursor: nextCursor,
                },
              });
            }}
          >
            {pageCopy.next}
          </Button>
        </nav>
      ) : null}
    </div>
  );
}
