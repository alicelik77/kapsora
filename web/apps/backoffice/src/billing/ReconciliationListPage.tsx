import type { ReconciliationRun } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, formatDateTime, formatMoney, useTranslation } from '@kapsora/i18n';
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
import { useEffect, useState } from 'react';

import { directoryContextKey } from '../api';
import { problemOf } from '../problems';
import { BillingNav } from './BillingNav';
import { canRetainListRows, RECONCILIATION_SCOPES, RECONCILIATION_STATUSES } from './listSearch';
import { useReconciliationRuns } from './queries';
import { runTone } from './reportStatus';

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    first: 'İlk sayfa',
    next: 'Sonraki',
    pages: 'Mutabakat sayfaları',
    emptyPage: 'Bu sayfada mutabakat kaydı bulunamadı.',
    emptyFiltered: 'Bu filtrelerle mutabakat kaydı bulunamadı.',
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    shown: (count: number) => `Bu sayfada ${count} mutabakat kaydı gösteriliyor.`,
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    first: 'First page',
    next: 'Next',
    pages: 'Reconciliation pages',
    emptyPage: 'No reconciliation runs on this page.',
    emptyFiltered: 'No reconciliation runs match these filters.',
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    shown: (count: number) => `${count} reconciliation runs shown on this page.`,
  },
};

/** Every daily run, newest first: balanced or not, and by how much. */
export function ReconciliationListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const tenantId = useTenantId();
  const readContext = useSession(directoryContextKey);
  const canRead = usePermission('report.read');
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/billing/reconciliation' });
  const scope = RECONCILIATION_SCOPES.find((value) => value === search.scope);
  const status = RECONCILIATION_STATUSES.find((value) => value === search.status);
  const cursor = search.cursor;
  const baseScope = `${tenantId}:${readContext}`;
  const filterKey = `${scope ?? ''}:${status ?? ''}`;
  const resultScope = `${baseScope}:${filterKey}`;
  const [trail, setTrail] = useState<{ scope: string; byFilter: Record<string, string[]> }>({
    scope: baseScope,
    byFilter: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byFilter[filterKey] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{ scope: string; rows: ReconciliationRun[] } | null>(
    null,
  );
  useEffect(() => {
    if (trail.scope !== baseScope && cursor)
      void navigate({
        to: '/billing/reconciliation',
        search: { ...(scope ? { scope } : {}), ...(status ? { status } : {}) },
        replace: true,
      });
  }, [baseScope, cursor, navigate, scope, status, trail.scope]);
  const runs = useReconciliationRuns(
    {
      ...(scope ? { scope } : {}),
      ...(status ? { status } : {}),
      ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
    },
    canRead,
  );
  const readProblem = runs.isError ? problemOf(runs.error) : null;
  const mayRetain = canRead && readProblem !== null && canRetainListRows(readProblem.status);
  const retained = mayRetain && lastGood?.scope === resultScope ? lastGood : null;
  const rows = !canRead
    ? []
    : runs.isError
      ? mayRetain
        ? (runs.data?.items ?? retained?.rows ?? [])
        : []
      : (runs.data?.items ?? []);
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;
  const navigateFilter = (nextScope: typeof scope, nextStatus: typeof status) =>
    void navigate({
      to: '/billing/reconciliation',
      search: {
        ...(nextScope ? { scope: nextScope } : {}),
        ...(nextStatus ? { status: nextStatus } : {}),
      },
    });

  return (
    <div className="grid gap-4">
      <PageHeader title={t('billing.report.reconciliationTitle')} />
      <BillingNav />
      <p className="text-fg-muted text-sm">{t('billing.report.reconciliationIntro')}</p>
      <div className="flex flex-wrap gap-3">
        <FormField label={t('billing.report.scope')}>
          <Select
            name="scope"
            value={scope ?? ''}
            onChange={(e) =>
              navigateFilter(
                RECONCILIATION_SCOPES.find((value) => value === e.target.value),
                status,
              )
            }
            options={RECONCILIATION_SCOPES.map((value) => ({
              value,
              label: t(`billing.report.scopes.${value}`),
            }))}
            placeholder={t('billing.report.allScopes')}
            className="w-48"
          />
        </FormField>
        <FormField label={t('billing.office.status')}>
          <Select
            name="status"
            value={status ?? ''}
            onChange={(e) =>
              navigateFilter(
                scope,
                RECONCILIATION_STATUSES.find((value) => value === e.target.value),
              )
            }
            options={RECONCILIATION_STATUSES.map((s) => ({
              value: s,
              label: t(`billing.report.runStatus.${s}`),
            }))}
            placeholder={t('billing.office.allStatuses')}
            className="w-48"
          />
        </FormField>
      </div>
      {canRead && runs.isPending && rows.length === 0 ? (
        <p className="text-fg-muted flex items-center gap-2 text-sm" aria-busy="true">
          <Spinner /> {t('billing.report.runsLoading')}
        </p>
      ) : null}
      {readProblem ? (
        <ProblemAlert
          problem={readProblem}
          actions={
            <Button
              size="sm"
              variant="secondary"
              data-testid="run-retry"
              onClick={() => void runs.refetch()}
            >
              {copy.retry}
            </Button>
          }
        />
      ) : null}
      {runs.isError && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="run-retained-notice">
          {copy.retained}
        </p>
      ) : null}
      {canRead && !runs.isPending && !runs.isError && rows.length === 0 ? (
        <p className="text-fg-muted text-sm">
          {effectiveCursor
            ? copy.emptyPage
            : scope || status
              ? copy.emptyFiltered
              : t('billing.report.reconciliationEmpty')}
        </p>
      ) : null}
      {!wide && rows.length > 0 ? (
        <ul className="grid gap-2" data-testid="run-table">
          {rows.map((r) => (
            <li
              key={r.id}
              className="bg-surface-raised border-line rounded-lg border p-3"
              data-testid="run-row"
            >
              <div className="flex items-baseline justify-between gap-3">
                <Link
                  to="/billing/reconciliation/$runId"
                  params={{ runId: r.id }}
                  className="text-primary text-sm underline-offset-4 hover:underline"
                >
                  {formatDate(r.periodFrom)} · {t('billing.report.runNo')} {r.runNo}
                </Link>
                <Badge tone={runTone(r.status)}>{t(`billing.report.runStatus.${r.status}`)}</Badge>
              </div>
              <p className="mt-1 text-sm">
                {r.scope === 'PROVIDER' ? (r.providerName ?? '…') : t('billing.report.tenantWide')}
              </p>
              <p className="text-fg-muted mt-1 flex justify-between text-sm">
                <span>{t('billing.report.differenceCount', { count: r.differenceCount })}</span>
                <span className="text-fg font-mono tabular-nums">
                  {formatMoney(r.difference, r.currencyCode)}
                </span>
              </p>
            </li>
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="run-table">
            <THead>
              <TR>
                <TH>{t('billing.report.period')}</TH>
                <TH>{t('billing.office.status')}</TH>
                <TH>{t('billing.report.scope')}</TH>
                <TH>{t('billing.report.provider')}</TH>
                <TH className="text-right">{t('billing.report.totals.settled')}</TH>
                <TH className="text-right">{t('billing.report.totals.paid')}</TH>
                <TH className="text-right">{t('billing.report.difference')}</TH>
                <TH>{t('billing.report.ranAt')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((r) => (
                <TR key={r.id} data-testid="run-row">
                  <TD className="whitespace-nowrap">
                    <Link
                      to="/billing/reconciliation/$runId"
                      params={{ runId: r.id }}
                      className="text-primary underline-offset-4 hover:underline"
                    >
                      {formatDate(r.periodFrom)}
                    </Link>
                    <span className="text-fg-muted ml-2 text-xs">
                      {t('billing.report.runNo')} {r.runNo}
                    </span>
                  </TD>
                  <TD>
                    <Badge tone={runTone(r.status)}>
                      {t(`billing.report.runStatus.${r.status}`)}
                    </Badge>
                  </TD>
                  <TD>{t(`billing.report.scopes.${r.scope}`)}</TD>
                  <TD>{r.scope === 'PROVIDER' ? (r.providerName ?? '…') : '—'}</TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(r.settledTotal, r.currencyCode)}
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(r.paidTotal, r.currencyCode)}
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(r.difference, r.currencyCode)}
                    <span className="text-fg-muted block font-sans text-xs">
                      {t('billing.report.differenceCount', { count: r.differenceCount })}
                    </span>
                  </TD>
                  <TD className="whitespace-nowrap">{formatDateTime(r.ranAt)}</TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      ) : null}
      {rows.length > 0 ? <p className="text-fg-muted text-sm">{copy.shown(rows.length)}</p> : null}
      {canRead &&
      (!runs.isError || mayRetain) &&
      (effectiveCursor || (runs.isSuccess && runs.data.nextCursor)) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={copy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="run-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/billing/reconciliation',
                search: {
                  ...(scope ? { scope } : {}),
                  ...(status ? { status } : {}),
                  ...(previousCursor ? { cursor: previousCursor } : {}),
                },
              })
            }
          >
            {currentIndex < 0 && effectiveCursor ? copy.first : copy.previous}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            data-testid="run-next"
            disabled={!runs.isSuccess || !runs.data.nextCursor}
            onClick={() => {
              const nextCursor = runs.data?.nextCursor;
              if (!nextCursor || !runs.data) return;
              setLastGood({ scope: resultScope, rows: runs.data.items });
              setTrail((current) => ({
                scope: baseScope,
                byFilter: {
                  ...(current.scope === baseScope ? current.byFilter : {}),
                  [filterKey]: [
                    ...cursors.slice(0, currentIndex + 1),
                    ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                    nextCursor,
                  ],
                },
              }));
              void navigate({
                to: '/billing/reconciliation',
                search: {
                  ...(scope ? { scope } : {}),
                  ...(status ? { status } : {}),
                  cursor: nextCursor,
                },
              });
            }}
          >
            {copy.next}
          </Button>
        </nav>
      ) : null}
    </div>
  );
}
