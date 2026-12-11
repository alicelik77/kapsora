import type { Settlement, SettlementStatus } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  FormField,
  HelpHint,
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
import { canRetainListRows, SETTLEMENT_STATUSES } from './listSearch';
import { useSettlements } from './queries';
import { DueDate } from './SettlementDue';
import { settlementTone } from './status';

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    first: 'İlk sayfa',
    next: 'Sonraki',
    pages: 'Tahakkuk sayfaları',
    emptyPage: 'Bu sayfada tahakkuk bulunamadı.',
    emptyFiltered: 'Bu durumda tahakkuk bulunamadı.',
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    shown: (count: number) => `Bu sayfada ${count} tahakkuk gösteriliyor.`,
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    first: 'First page',
    next: 'Next',
    pages: 'Settlement pages',
    emptyPage: 'No settlements on this page.',
    emptyFiltered: 'No settlements match this status.',
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    shown: (count: number) => `${count} settlements shown on this page.`,
  },
};

/** What the payer owes whom, by settlement; the ones waiting for a signature first. */
export function SettlementListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const tenantId = useTenantId();
  const readContext = useSession(directoryContextKey);
  const canRead = usePermission('settlement.read');
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/billing/settlements' });
  const status = SETTLEMENT_STATUSES.find((value) => value === search.status);
  const cursor = search.cursor;
  const baseScope = `${tenantId}:${readContext}`;
  const scope = `${baseScope}:${status ?? ''}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope: baseScope,
    byStatus: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byStatus[status ?? ''] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{ scope: string; rows: Settlement[] } | null>(null);
  useEffect(() => {
    if (trail.scope !== baseScope && cursor)
      void navigate({
        to: '/billing/settlements',
        search: status ? { status } : {},
        replace: true,
      });
  }, [baseScope, cursor, navigate, status, trail.scope]);
  const settlements = useSettlements(
    {
      ...(status ? { status } : {}),
      ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
    },
    canRead,
  );
  const readProblem = settlements.isError ? problemOf(settlements.error) : null;
  const mayRetain = canRead && readProblem !== null && canRetainListRows(readProblem.status);
  const retained = mayRetain && lastGood?.scope === scope ? lastGood : null;
  const rows = !canRead
    ? []
    : settlements.isError
      ? mayRetain
        ? (settlements.data?.items ?? retained?.rows ?? [])
        : []
      : (settlements.data?.items ?? []);
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;

  return (
    <div className="grid gap-4">
      <PageHeader title={t('billing.office.settlementsTitle')} />
      <BillingNav />
      <p className="text-fg-muted text-sm">{t('billing.office.settlementsIntro')}</p>
      <FormField label={t('billing.office.status')}>
        <Select
          name="status"
          value={status ?? ''}
          onChange={(event) =>
            void navigate({
              to: '/billing/settlements',
              search: event.target.value ? { status: event.target.value as SettlementStatus } : {},
            })
          }
          options={SETTLEMENT_STATUSES.map((s) => ({
            value: s,
            label: t(`billing.settlementStatus.${s}`),
          }))}
          placeholder={t('billing.office.allStatuses')}
          className="w-full sm:w-56"
        />
      </FormField>
      {canRead && settlements.isPending && rows.length === 0 ? <Spinner /> : null}
      {readProblem ? (
        <ProblemAlert
          problem={readProblem}
          actions={
            <Button
              size="sm"
              variant="secondary"
              data-testid="settlement-retry"
              onClick={() => void settlements.refetch()}
            >
              {copy.retry}
            </Button>
          }
        />
      ) : null}
      {settlements.isError && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="settlement-retained-notice">
          {copy.retained}
        </p>
      ) : null}
      {canRead && !settlements.isPending && !settlements.isError && rows.length === 0 ? (
        <p className="text-fg-muted text-sm">
          {effectiveCursor
            ? copy.emptyPage
            : status
              ? copy.emptyFiltered
              : t('billing.office.settlementsEmpty')}
        </p>
      ) : null}
      {!wide && rows.length > 0 ? (
        <ul className="grid gap-2" data-testid="settlement-table">
          {rows.map((s) => (
            <li
              key={s.id}
              className="bg-surface-raised border-line rounded-lg border p-3"
              data-testid="settlement-row"
            >
              <div className="flex items-baseline justify-between gap-3">
                <Link
                  to="/billing/settlements/$settlementId"
                  params={{ settlementId: s.id }}
                  className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                >
                  {s.reference}
                </Link>
                <Badge tone={settlementTone(s.status)}>
                  {t(`billing.settlementStatus.${s.status}`)}
                </Badge>
              </div>
              <p className="mt-1 text-sm">{s.providerName ?? '…'}</p>
              <p className="text-fg-muted mt-1 flex justify-between text-sm">
                <DueDate settlement={s} withLabel />
                <span className="text-fg font-mono tabular-nums">
                  {formatMoney(s.payableAmount, s.currencyCode)}
                </span>
              </p>
            </li>
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="settlement-table">
            <THead>
              <TR>
                <TH>{t('billing.office.reference')}</TH>
                <TH>{t('billing.office.provider')}</TH>
                <TH>
                  <span className="inline-flex items-center gap-1.5">
                    {t('billing.office.batch')}
                    <HelpHint term="icmal" />
                  </span>
                </TH>
                <TH>{t('billing.office.status')}</TH>
                <TH>{t('billing.office.due')}</TH>
                <TH className="text-right">{t('billing.totals.payable')}</TH>
                <TH className="text-right">{t('billing.totals.paid')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((s) => (
                <TR key={s.id} data-testid="settlement-row">
                  <TD>
                    <Link
                      to="/billing/settlements/$settlementId"
                      params={{ settlementId: s.id }}
                      className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                    >
                      {s.reference}
                    </Link>
                  </TD>
                  <TD>{s.providerName ?? '…'}</TD>
                  <TD className="font-mono text-xs">{s.batchReference}</TD>
                  <TD>
                    <Badge tone={settlementTone(s.status)}>
                      {t(`billing.settlementStatus.${s.status}`)}
                    </Badge>
                  </TD>
                  <TD className="whitespace-nowrap">
                    <DueDate settlement={s} />
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(s.payableAmount, s.currencyCode)}
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(s.paidAmount, s.currencyCode)}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      ) : null}
      {rows.length > 0 ? <p className="text-fg-muted text-sm">{copy.shown(rows.length)}</p> : null}
      {canRead &&
      (!settlements.isError || mayRetain) &&
      (effectiveCursor || (settlements.isSuccess && settlements.data.nextCursor)) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={copy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="settlement-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/billing/settlements',
                search: {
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
            data-testid="settlement-next"
            disabled={!settlements.isSuccess || !settlements.data.nextCursor}
            onClick={() => {
              const nextCursor = settlements.data?.nextCursor;
              if (!nextCursor || !settlements.data) return;
              setLastGood({ scope, rows: settlements.data.items });
              setTrail((current) => ({
                scope: baseScope,
                byStatus: {
                  ...(current.scope === baseScope ? current.byStatus : {}),
                  [status ?? '']: [
                    ...cursors.slice(0, currentIndex + 1),
                    ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                    nextCursor,
                  ],
                },
              }));
              void navigate({
                to: '/billing/settlements',
                search: {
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
