import type { Reimbursement, ReimbursementStatus } from '@kapsora/api-client';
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
import { useEffect, useState } from 'react';

import { directoryContextKey } from '../api';
import { usePersonName } from '../claims/names';
import { problemOf } from '../problems';
import { BillingNav } from './BillingNav';
import { canRetainListRows, REIMBURSEMENT_STATUSES } from './listSearch';
import { useReimbursements } from './queries';
import { reimbursementTone } from './status';

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    first: 'İlk sayfa',
    next: 'Sonraki',
    pages: 'Geri ödeme sayfaları',
    emptyPage: 'Bu sayfada gönderilmiş geri ödeme bulunamadı.',
    emptyFiltered: 'Bu durumda geri ödeme bulunamadı.',
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    shown: (count: number) => `Bu sayfada ${count} geri ödeme gösteriliyor.`,
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    first: 'First page',
    next: 'Next',
    pages: 'Reimbursement pages',
    emptyPage: 'No submitted reimbursements on this page.',
    emptyFiltered: 'No reimbursements match this status.',
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    shown: (count: number) => `${count} reimbursements shown on this page.`,
  },
};

/** Members' reimbursement requests, the ones waiting for a decision first. */
export function ReimbursementListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const tenantId = useTenantId();
  const readContext = useSession(directoryContextKey);
  const canReview = usePermission('claim.financial.review');
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/billing/reimbursements' });
  const status = REIMBURSEMENT_STATUSES.find((value) => value === search.status);
  const cursor = search.cursor;
  const baseScope = `${tenantId}:${readContext}`;
  const scope = `${baseScope}:${status ?? ''}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope: baseScope,
    byStatus: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byStatus[status ?? ''] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{ scope: string; rows: Reimbursement[] } | null>(null);
  useEffect(() => {
    if (trail.scope !== baseScope && cursor)
      void navigate({
        to: '/billing/reimbursements',
        search: status ? { status } : {},
        replace: true,
      });
  }, [baseScope, cursor, navigate, status, trail.scope]);
  const reimbursements = useReimbursements(
    {
      ...(status ? { status } : {}),
      ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
    },
    canReview,
  );
  const readProblem = reimbursements.isError ? problemOf(reimbursements.error) : null;
  const mayRetain = canReview && readProblem !== null && canRetainListRows(readProblem.status);
  const retained = mayRetain && lastGood?.scope === scope ? lastGood : null;
  const pageRows = !canReview
    ? []
    : reimbursements.isError
      ? mayRetain
        ? (reimbursements.data?.items ?? retained?.rows ?? [])
        : []
      : (reimbursements.data?.items ?? []);
  const rows = pageRows.filter((row) => row.status !== 'DRAFT');
  // The service and provider names come with each record; a column no row carries is absent.
  const showService = rows.some((row) => row.serviceName || row.providerName);
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;

  return (
    <div className="grid gap-4">
      <PageHeader title={t('billing.office.reimbursementsTitle')} />
      <BillingNav />
      <p className="text-fg-muted text-sm">{t('billing.office.reimbursementsIntro')}</p>
      <FormField label={t('billing.office.status')}>
        <Select
          data-tour="reimbursement-status-filter"
          name="status"
          value={status ?? ''}
          onChange={(event) =>
            void navigate({
              to: '/billing/reimbursements',
              search: event.target.value
                ? { status: event.target.value as ReimbursementStatus }
                : {},
            })
          }
          options={REIMBURSEMENT_STATUSES.map((s) => ({
            value: s,
            label: t(`billing.reimbursementStatus.${s}`),
          }))}
          placeholder={t('billing.office.allStatuses')}
          className="w-full sm:w-56"
        />
      </FormField>
      {canReview && reimbursements.isPending && rows.length === 0 ? <Spinner /> : null}
      {readProblem ? (
        <ProblemAlert
          problem={readProblem}
          actions={
            <Button
              size="sm"
              variant="secondary"
              data-testid="reimbursement-retry"
              onClick={() => void reimbursements.refetch()}
            >
              {copy.retry}
            </Button>
          }
        />
      ) : null}
      {reimbursements.isError && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="reimbursement-retained-notice">
          {copy.retained}
        </p>
      ) : null}
      {canReview && !reimbursements.isPending && !reimbursements.isError && rows.length === 0 ? (
        <p className="text-fg-muted text-sm">
          {effectiveCursor || pageRows.length > 0
            ? copy.emptyPage
            : status
              ? copy.emptyFiltered
              : t('billing.office.reimbursementsEmpty')}
        </p>
      ) : null}
      {!wide && rows.length > 0 ? (
        <ul className="grid gap-2" data-testid="reimbursement-table">
          {rows.map((r) => (
            <StackedRow key={r.id} row={r} />
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="reimbursement-table">
            <THead>
              <TR>
                <TH>{t('billing.office.reference')}</TH>
                <TH>{t('billing.office.person')}</TH>
                <TH>{t('billing.office.serviceDate')}</TH>
                {showService ? <TH>{t('billing.member.service')}</TH> : null}
                <TH>{t('billing.office.status')}</TH>
                <TH className="text-right">{t('billing.office.requested')}</TH>
                <TH className="text-right">{t('billing.office.approved')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((r) => (
                <Row key={r.id} row={r} showService={showService} />
              ))}
            </TBody>
          </Table>
        </div>
      ) : null}
      {rows.length > 0 ? <p className="text-fg-muted text-sm">{copy.shown(rows.length)}</p> : null}
      {canReview &&
      (!reimbursements.isError || mayRetain) &&
      (effectiveCursor || (reimbursements.isSuccess && reimbursements.data.nextCursor)) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={copy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="reimbursement-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/billing/reimbursements',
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
            data-testid="reimbursement-next"
            disabled={!reimbursements.isSuccess || !reimbursements.data.nextCursor}
            onClick={() => {
              const nextCursor = reimbursements.data?.nextCursor;
              if (!nextCursor || !reimbursements.data) return;
              setLastGood({ scope, rows: reimbursements.data.items });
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
                to: '/billing/reimbursements',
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

interface RowProps {
  row: {
    id: string;
    reference: string;
    personId: string;
    serviceDate: string;
    status: ReimbursementStatus;
    requestedAmount: string;
    approvedAmount?: string | null;
    currencyCode: string;
    serviceName?: string;
    providerName?: string;
  };
  showService?: boolean;
}

/** What the refund was for and where: the service name, the provider under it. */
function ServiceAndProvider({ row }: { row: RowProps['row'] }) {
  return (
    <>
      <span className="block">{row.serviceName ?? '—'}</span>
      {row.providerName ? (
        <span className="text-fg-muted block text-xs">{row.providerName}</span>
      ) : null}
    </>
  );
}

function StackedRow({ row }: RowProps) {
  const { t } = useTranslation();
  const name = usePersonName(row.personId);
  return (
    <li
      className="bg-surface-raised border-line rounded-lg border p-3"
      data-testid="reimbursement-row"
    >
      <div className="flex items-baseline justify-between gap-3">
        <Link
          data-tour={
            row.status === 'SUBMITTED' || row.status === 'UNDER_REVIEW'
              ? 'reimbursement-review-row'
              : row.status === 'APPROVED' ||
                  row.status === 'PARTIALLY_APPROVED' ||
                  row.status === 'PAYMENT_ORDERED'
                ? 'reimbursement-payment-row'
                : undefined
          }
          to="/billing/reimbursements/$reimbursementId"
          params={{ reimbursementId: row.id }}
          className="text-primary font-mono text-xs underline-offset-4 hover:underline"
        >
          {row.reference}
        </Link>
        <Badge tone={reimbursementTone(row.status)}>
          {t(`billing.reimbursementStatus.${row.status}`)}
        </Badge>
      </div>
      <p className="mt-1 text-sm">{name === undefined ? '…' : (name ?? '—')}</p>
      <p className="text-fg-muted mt-1 text-sm">{formatDate(row.serviceDate)}</p>
      {row.serviceName || row.providerName ? (
        <p className="mt-1 text-sm">
          <ServiceAndProvider row={row} />
        </p>
      ) : null}
      <p className="text-fg-muted mt-1 flex justify-between text-sm">
        <span>{t('billing.office.requested')}</span>
        <span className="text-fg font-mono tabular-nums">
          {formatMoney(row.requestedAmount, row.currencyCode)}
        </span>
      </p>
      <p className="text-fg-muted flex justify-between text-sm">
        <span>{t('billing.office.approved')}</span>
        <span className="text-fg font-mono tabular-nums">
          {row.approvedAmount ? formatMoney(row.approvedAmount, row.currencyCode) : '—'}
        </span>
      </p>
    </li>
  );
}

function Row({ row, showService = false }: RowProps) {
  const { t } = useTranslation();
  const name = usePersonName(row.personId);
  return (
    <TR data-testid="reimbursement-row">
      <TD>
        <Link
          data-tour={
            row.status === 'SUBMITTED' || row.status === 'UNDER_REVIEW'
              ? 'reimbursement-review-row'
              : row.status === 'APPROVED' ||
                  row.status === 'PARTIALLY_APPROVED' ||
                  row.status === 'PAYMENT_ORDERED'
                ? 'reimbursement-payment-row'
                : undefined
          }
          to="/billing/reimbursements/$reimbursementId"
          params={{ reimbursementId: row.id }}
          className="text-primary font-mono text-xs underline-offset-4 hover:underline"
        >
          {row.reference}
        </Link>
      </TD>
      <TD>{name === undefined ? '…' : (name ?? '—')}</TD>
      <TD className="whitespace-nowrap">{formatDate(row.serviceDate)}</TD>
      {showService ? (
        <TD>
          <ServiceAndProvider row={row} />
        </TD>
      ) : null}
      <TD>
        <Badge tone={reimbursementTone(row.status)}>
          {t(`billing.reimbursementStatus.${row.status}`)}
        </Badge>
      </TD>
      <TD className="text-right font-mono tabular-nums">
        {formatMoney(row.requestedAmount, row.currencyCode)}
      </TD>
      <TD className="text-right font-mono tabular-nums">
        {row.approvedAmount ? formatMoney(row.approvedAmount, row.currencyCode) : '—'}
      </TD>
    </TR>
  );
}
