import type { InvoiceStatus } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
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
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useMemo, useState } from 'react';

import { problemOf } from '../problems';
import { useProviderOrganizationId } from '../queries';
import { useOps } from '../services';
import {
  RecordSearchFilters,
  activeRecordFilters,
  type RecordFilters,
} from '../RecordSearchFilters';
import { invoiceTone } from './status';

const STATUSES: InvoiceStatus[] = [
  'DRAFT',
  'SUBMITTED',
  'IN_BATCH',
  'RETURNED',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'REJECTED',
  'SETTLED',
  'CANCELLED',
];
const PAGE_LIMIT = 100;

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    next: 'Sonraki',
    pages: 'Fatura sayfaları',
    clearFilter: 'Filtreyi temizle',
    filteredEmpty: 'Bu durumda fatura bulunamadı.',
    pageEmpty: 'Bu sayfada fatura bulunamadı.',
    displayed: (count: number) => `Bu sayfada ${count} fatura`,
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    next: 'Next',
    pages: 'Invoice pages',
    clearFilter: 'Clear filter',
    filteredEmpty: 'No invoices match this status.',
    pageEmpty: 'No invoices on this page.',
    displayed: (count: number) => `${count} invoices on this page`,
  },
};

/** The provider's invoices as they are, newest first, with the batch each sits in. */
export function InvoiceListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const canReadEarnings = usePermission('claim.read');
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/billing/invoices' });
  const status = STATUSES.find((value) => value === search.status);
  const cursor =
    typeof search.cursor === 'string' &&
    search.cursor.length <= 8192 &&
    /^[A-Za-z0-9_.-]+$/.test(search.cursor)
      ? search.cursor
      : undefined;
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const providerId = useProviderOrganizationId();
  const ops = useOps();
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
  const scope = `${tenantId}:${actorId}:${providerId ?? ''}:${JSON.stringify(filterSearch)}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope,
    byStatus: {},
  });
  const effectiveCursor = trail.scope === scope ? cursor : undefined;
  const cursors = trail.scope === scope ? (trail.byStatus[status ?? ''] ?? []) : [];
  useEffect(() => {
    if (trail.scope !== scope && cursor)
      void navigate({ to: '/billing/invoices', search: filterSearch, replace: true });
  }, [cursor, filterSearch, navigate, scope, trail.scope]);
  const invoices = useQuery({
    queryKey: [
      'provider',
      tenantId,
      'billing',
      'invoices',
      'list',
      actorId,
      providerId,
      status,
      filters,
      effectiveCursor,
    ],
    enabled: providerId !== null,
    retry: false,
    queryFn: () =>
      ops.billing.listInvoices(tenantId, {
        limit: PAGE_LIMIT,
        ...(status ? { status } : {}),
        ...activeRecordFilters(filters),
        ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
      }),
  });
  const rows = invoices.data?.items ?? [];
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;

  return (
    <div className="grid gap-4">
      <PageHeader
        title={t('billing.provider.invoicesTitle')}
        actions={
          canReadEarnings ? (
            <Link
              to="/billing"
              className="text-primary self-center text-sm underline-offset-4 hover:underline"
            >
              {t('billing.provider.earningsTitle')}
            </Link>
          ) : null
        }
      />
      <FormField label={t('billing.provider.status')}>
        <Select
          name="status"
          data-tour="invoice-status-filter"
          value={status ?? ''}
          onChange={(e) => {
            const next = e.target.value as InvoiceStatus | '';
            void navigate({
              to: '/billing/invoices',
              search: { ...activeRecordFilters(filters), ...(next ? { status: next } : {}) },
            });
          }}
          options={STATUSES.map((s) => ({ value: s, label: t(`billing.invoiceStatus.${s}`) }))}
          placeholder={t('billing.office.allStatuses')}
          className="w-56"
        />
      </FormField>
      <RecordSearchFilters
        key={`${tenantId}:${actorId}:${providerId ?? ''}`}
        value={filters}
        scope={`${tenantId}:${actorId}:${providerId ?? ''}`}
        kind="invoices"
        load={(q, pageCursor) =>
          ops.billing.listInvoiceCreators(tenantId, {
            q,
            ...(pageCursor ? { cursor: pageCursor } : {}),
            limit: 50,
          })
        }
        onChange={(next) =>
          void navigate({
            to: '/billing/invoices',
            search: { ...(status ? { status } : {}), ...activeRecordFilters(next) },
          })
        }
      />
      {invoices.isPending ? (
        <Spinner />
      ) : invoices.isError ? (
        <ProblemAlert
          problem={problemOf(invoices.error)}
          actions={
            <Button
              size="sm"
              variant="secondary"
              data-testid="invoice-retry"
              onClick={() => void invoices.refetch()}
            >
              {copy.retry}
            </Button>
          }
        />
      ) : rows.length === 0 ? (
        <div className="grid justify-items-start gap-2">
          <p className="text-fg-muted text-sm">
            {status
              ? copy.filteredEmpty
              : effectiveCursor
                ? copy.pageEmpty
                : t('billing.provider.invoicesEmpty')}
          </p>
          {status ? (
            <Button
              size="sm"
              variant="secondary"
              data-testid="invoice-clear-filter"
              onClick={() => void navigate({ to: '/billing/invoices', search: {} })}
            >
              {copy.clearFilter}
            </Button>
          ) : null}
        </div>
      ) : !wide ? (
        <ul className="grid gap-2" data-testid="invoice-table">
          {rows.map((inv) => (
            <li
              key={inv.id}
              className="bg-surface-raised border-line min-w-0 rounded-lg border p-3"
              data-testid="invoice-row"
            >
              <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-3">
                <Link
                  to="/billing/invoices/$invoiceId"
                  data-tour="invoice-open"
                  params={{ invoiceId: inv.id }}
                  className="text-primary min-w-0 break-all font-mono text-sm underline-offset-4 hover:underline"
                >
                  {inv.invoiceNumber}
                </Link>
                <Badge tone={invoiceTone(inv.status)}>
                  {t(`billing.invoiceStatus.${inv.status}`)}
                </Badge>
              </div>
              <p className="text-fg-muted mt-1 flex flex-wrap justify-between gap-2 text-sm">
                <span>{formatDate(inv.invoiceDate)}</span>
                <span className="text-fg font-mono tabular-nums">
                  {formatMoney(inv.payableAmount, inv.currencyCode)}
                </span>
              </p>
              <p className="text-fg-muted mt-1 flex flex-wrap justify-between gap-2 text-sm">
                <span>{t('billing.provider.allocationTotal')}</span>
                <span className="text-fg min-w-0 break-all font-mono tabular-nums">
                  {formatMoney(inv.allocationTotal, inv.currencyCode)}
                </span>
              </p>
              <p className="text-fg-muted mt-1 min-w-0 break-all text-sm">
                {inv.batchId ? (
                  <Link
                    to="/billing/batches/$batchId"
                    params={{ batchId: inv.batchId }}
                    className="text-primary underline-offset-4 hover:underline"
                  >
                    {t('billing.provider.batch')}
                  </Link>
                ) : (
                  t('billing.provider.noBatch')
                )}
              </p>
            </li>
          ))}
        </ul>
      ) : (
        <div className="relative overflow-x-auto">
          <Table data-testid="invoice-table">
            <THead>
              <TR>
                <TH>{t('billing.provider.number')}</TH>
                <TH>{t('billing.provider.date')}</TH>
                <TH>{t('billing.provider.status')}</TH>
                <TH className="text-right">{t('billing.provider.payable')}</TH>
                <TH className="text-right">{t('billing.provider.allocationTotal')}</TH>
                <TH>
                  <span className="inline-flex items-center gap-1.5">
                    {t('billing.provider.batch')}
                    <HelpHint term="icmal" />
                  </span>
                </TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((inv) => (
                <TR key={inv.id} data-testid="invoice-row">
                  <TD className="whitespace-nowrap">
                    <Link
                      to="/billing/invoices/$invoiceId"
                      data-tour="invoice-open"
                      params={{ invoiceId: inv.id }}
                      className="text-primary break-all font-mono text-xs underline-offset-4 hover:underline"
                    >
                      {inv.invoiceNumber}
                    </Link>
                  </TD>
                  <TD>{formatDate(inv.invoiceDate)}</TD>
                  <TD>
                    <Badge tone={invoiceTone(inv.status)}>
                      {t(`billing.invoiceStatus.${inv.status}`)}
                    </Badge>
                  </TD>
                  <TD className="break-all text-right font-mono tabular-nums">
                    {formatMoney(inv.payableAmount, inv.currencyCode)}
                  </TD>
                  <TD className="break-all text-right font-mono tabular-nums">
                    {formatMoney(inv.allocationTotal, inv.currencyCode)}
                  </TD>
                  <TD>
                    {inv.batchId ? (
                      <Link
                        to="/billing/batches/$batchId"
                        params={{ batchId: inv.batchId }}
                        className="text-primary underline-offset-4 hover:underline"
                      >
                        {t('billing.provider.batch')}
                      </Link>
                    ) : (
                      <span className="text-fg-muted">{t('billing.provider.noBatch')}</span>
                    )}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      )}
      {invoices.isSuccess && rows.length > 0 ? (
        <p className="text-fg-muted text-sm">{copy.displayed(rows.length)}</p>
      ) : null}
      {effectiveCursor || (invoices.isSuccess && invoices.data.nextCursor) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={copy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="invoice-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/billing/invoices',
                search: {
                  ...filterSearch,
                  ...(previousCursor ? { cursor: previousCursor } : {}),
                },
              })
            }
          >
            {copy.previous}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            data-testid="invoice-next"
            disabled={!invoices.isSuccess || !invoices.data.nextCursor}
            onClick={() => {
              const nextCursor = invoices.data?.nextCursor;
              if (!nextCursor) return;
              setTrail((current) => ({
                scope,
                byStatus: {
                  ...(current.scope === scope ? current.byStatus : {}),
                  [status ?? '']: [
                    ...cursors.slice(0, currentIndex + 1),
                    ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                    nextCursor,
                  ],
                },
              }));
              void navigate({
                to: '/billing/invoices',
                search: { ...filterSearch, cursor: nextCursor },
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
