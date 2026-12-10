import { usePermission } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Button,
  Card,
  FormField,
  HelpHint,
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
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useState } from 'react';

import { useClaim, useReadiness } from '../claims/queries';
import { problemOf } from '../problems';
import { useProviderOrganizationId } from '../queries';
import { useEarnings } from './queries';
import { earningsCopy } from './earningsCopy';
import { monthStart, today } from './earningsDates';

/**
 * Hakediş: what the provider earned in a period, per currency, and the invoiceable part —
 * the figure its invoice will be checked against. Every number is the server's.
 */
export function EarningsPage() {
  const { t, i18n } = useTranslation();
  const copy = earningsCopy(i18n.resolvedLanguage ?? i18n.language);
  const navigate = useNavigate();
  const { claimId } = useSearch({ from: '/app/billing' });
  const canReadInvoices = usePermission('invoice.read');
  const canReadStatement = usePermission('report.read');
  const canManageInvoice = usePermission('invoice.manage');
  const providerId = useProviderOrganizationId();
  const [from, setFrom] = useState(() => monthStart(new Date()));
  const [to, setTo] = useState(() => today(new Date()));
  const [currency, setCurrency] = useState('');
  const sourceClaim = useClaim(claimId ?? '', Boolean(claimId));
  const earnings = useEarnings(providerId, {
    from,
    to,
    ...(currency ? { currency } : {}),
  });
  const selectedEarnings = useEarnings(providerId, {}, Boolean(claimId), claimId ?? '');
  const sourceReady =
    Boolean(claimId) &&
    !sourceClaim.isPending &&
    !sourceClaim.isFetching &&
    !sourceClaim.isError &&
    sourceClaim.data?.data.id === claimId;
  const source = sourceReady ? sourceClaim.data!.data : undefined;
  const decided = source?.status === 'APPROVED' || source?.status === 'PARTIALLY_APPROVED';
  const readiness = useReadiness(claimId ?? '', Boolean(source && decided));
  const selectedFigures =
    source &&
    decided &&
    !readiness.isPending &&
    !readiness.isFetching &&
    !readiness.isError &&
    readiness.data?.claimId === claimId
      ? readiness.data
      : undefined;
  const selectedCurrency =
    sourceReady &&
    !selectedEarnings.isPending &&
    !selectedEarnings.isFetching &&
    !selectedEarnings.isError
      ? selectedEarnings.data?.currencies.find((row) => row.invoiceableClaimIds.includes(claimId!))
      : undefined;
  const currencies = [
    ...new Set([currency, ...(earnings.data?.currencies.map((row) => row.currencyCode) ?? [])]),
  ]
    .filter(Boolean)
    .map((value) => ({ value, label: value }));

  return (
    <div className="grid min-w-0 gap-4">
      <PageHeader
        title={t('billing.provider.earningsTitle')}
        actions={
          <div className="flex flex-wrap gap-2">
            {canReadInvoices ? (
              <Link
                to="/billing/invoices"
                data-tour="billing-invoice-list"
                className="text-primary self-center text-sm underline-offset-4 hover:underline"
              >
                {t('billing.provider.invoicesTitle')}
              </Link>
            ) : null}
            {canReadInvoices ? (
              <Link
                to="/billing/batches"
                className="text-primary self-center text-sm underline-offset-4 hover:underline"
              >
                {t('billing.provider.batchesTitle')}
              </Link>
            ) : null}
            {canReadStatement ? (
              <Link
                to="/billing/statement"
                className="text-primary self-center text-sm underline-offset-4 hover:underline"
              >
                {t('billing.report.statementTitle')}
              </Link>
            ) : null}
          </div>
        }
      />
      <p className="text-fg-muted text-sm">{t('billing.provider.earningsIntro')}</p>
      {claimId ? (
        <Card data-testid="selected-claim-context" className="min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-base font-semibold">{copy.selectedTitle}</h2>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="secondary"
                data-testid="selected-claim-refresh"
                disabled={
                  sourceClaim.isFetching || selectedEarnings.isFetching || readiness.isFetching
                }
                onClick={() => {
                  void sourceClaim.refetch();
                  void selectedEarnings.refetch();
                  if (decided) void readiness.refetch();
                }}
              >
                {copy.refreshSelected}
              </Button>
              <Link
                to="/billing"
                search={{}}
                data-testid="selected-claim-clear"
                className="text-primary self-center text-sm underline-offset-4 hover:underline"
              >
                {copy.clearSelected}
              </Link>
            </div>
          </div>
          {sourceClaim.isPending || sourceClaim.isFetching ? (
            <Spinner />
          ) : sourceClaim.isError ? (
            <ProblemAlert problem={problemOf(sourceClaim.error)} />
          ) : !sourceReady ? (
            <p className="text-fg-muted text-sm">
              {t('billing.provider.selectedClaimUnavailable')}
            </p>
          ) : source ? (
            <div className="mt-2 grid min-w-0 gap-1 text-sm break-words">
              <p>
                {t('billing.provider.sourceClaim')}: <strong>{source.reference}</strong>
              </p>
              <p>
                {copy.selectedServiceDates}: {formatDate(source.serviceDateFrom)} –{' '}
                {formatDate(source.serviceDateTo)}
              </p>
              <Link
                to="/claims/$claimId"
                params={{ claimId }}
                className="text-primary w-fit underline-offset-4 hover:underline"
              >
                {copy.openClaim}
              </Link>
            </div>
          ) : null}
          {source && decided && (readiness.isPending || readiness.isFetching) ? <Spinner /> : null}
          {source && decided && readiness.isError ? (
            <ProblemAlert problem={problemOf(readiness.error)} />
          ) : null}
          {selectedFigures ? (
            <div className="mt-3" data-testid="selected-claim-figures">
              <h3 className="text-sm font-semibold">{copy.selectedFigures}</h3>
              <dl className="mt-1 grid max-w-sm min-w-0 grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm sm:gap-x-6">
                <dt className="text-fg-muted">{t('claims.readiness.approvedTotal')}</dt>
                <dd className="min-w-0 text-right font-mono break-all tabular-nums">
                  {formatMoney(selectedFigures.approvedTotal, selectedFigures.currencyCode)}
                </dd>
                <dt className="text-fg-muted">{t('claims.readiness.payerTotal')}</dt>
                <dd className="min-w-0 text-right font-mono break-all tabular-nums">
                  {formatMoney(selectedFigures.payerTotal, selectedFigures.currencyCode)}
                </dd>
                <dt className="text-fg-muted">{t('claims.readiness.memberTotal')}</dt>
                <dd className="min-w-0 text-right font-mono break-all tabular-nums">
                  {formatMoney(selectedFigures.memberTotal, selectedFigures.currencyCode)}
                </dd>
              </dl>
            </div>
          ) : source && !decided ? (
            <p className="text-fg-muted mt-2 text-sm">{copy.selectedFiguresUnavailable}</p>
          ) : null}
          {sourceReady && (selectedEarnings.isPending || selectedEarnings.isFetching) ? (
            <Spinner />
          ) : null}
          {sourceReady && selectedEarnings.isError ? (
            <ProblemAlert problem={problemOf(selectedEarnings.error)} />
          ) : null}
          {sourceReady &&
          selectedEarnings.isSuccess &&
          !selectedEarnings.isFetching &&
          !selectedCurrency ? (
            <p className="text-fg-muted mt-2 text-sm" data-testid="selected-claim-unavailable">
              {t('billing.provider.selectedClaimUnavailable')}
            </p>
          ) : null}
          {selectedCurrency && canManageInvoice && canReadInvoices ? (
            <Button
              size="sm"
              onClick={() =>
                void navigate({
                  to: '/billing/invoices/new',
                  search: { currency: selectedCurrency.currencyCode, claims: claimId! },
                })
              }
            >
              {t('billing.provider.newInvoiceForClaim')}
            </Button>
          ) : null}
        </Card>
      ) : null}
      <div data-testid="selected-claim-period-note">
        <h2 className="text-base font-semibold">{copy.periodTitle}</h2>
        {claimId ? <p className="text-fg-muted text-sm">{copy.periodScope}</p> : null}
      </div>
      <Card>
        <div className="grid gap-3 sm:grid-cols-3">
          <FormField label={t('billing.provider.from')}>
            <Input type="date" name="from" value={from} onChange={(e) => setFrom(e.target.value)} />
          </FormField>
          <FormField label={t('billing.provider.to')}>
            <Input type="date" name="to" value={to} onChange={(e) => setTo(e.target.value)} />
          </FormField>
          <FormField label={t('billing.provider.currency')}>
            <Select
              name="currency"
              value={currency}
              onChange={(e) => setCurrency(e.target.value)}
              options={currencies}
              placeholder={t('billing.provider.anyCurrency')}
            />
          </FormField>
        </div>
      </Card>

      {(earnings.isPending || earnings.isFetching) && providerId ? (
        <Spinner />
      ) : earnings.isError ? (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(earnings.error)} />
          <Button size="sm" variant="secondary" onClick={() => void earnings.refetch()}>
            {copy.refreshPeriod}
          </Button>
        </div>
      ) : !earnings.data || earnings.data.currencies.length === 0 ? (
        <p className="text-fg-muted text-sm">{t('billing.provider.noEarnings')}</p>
      ) : (
        earnings.data.currencies.map((c) => (
          <Card key={c.currencyCode} className="min-w-0" data-testid="earnings-currency">
            <div className="flex flex-wrap items-baseline justify-between gap-3">
              <h2 className="text-base font-semibold">{c.currencyCode}</h2>
              <span className="text-fg-muted text-sm">
                {t('billing.provider.invoiceableCount', { count: c.invoiceableClaimIds.length })}
              </span>
            </div>
            <div className="relative mt-3 overflow-x-auto">
              <Table>
                <THead>
                  <TR>
                    <TH>{t('billing.provider.status')}</TH>
                    <TH className="text-right">{t('billing.provider.count')}</TH>
                    <TH className="text-right">{t('billing.provider.approved')}</TH>
                  </TR>
                </THead>
                <TBody>
                  {c.byStatus.map((row) => (
                    <TR key={row.status}>
                      <TD>{t(`claims.status.${row.status}`)}</TD>
                      <TD className="text-right font-mono tabular-nums">{row.claimCount}</TD>
                      <TD className="text-right font-mono tabular-nums">
                        {formatMoney(row.approvedTotal, c.currencyCode)}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </div>
            <dl className="mt-3 max-w-sm grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm">
              <dt className="text-fg-muted">{t('billing.provider.approved')}</dt>
              <dd className="text-right font-mono tabular-nums">
                {formatMoney(c.approvedTotal, c.currencyCode)}
              </dd>
              <dt className="text-fg-muted inline-flex items-center gap-1.5">
                {t('billing.provider.adjustments')}
                <HelpHint term="kesinti" />
              </dt>
              <dd className="text-right font-mono tabular-nums">
                {formatMoney(c.adjustmentTotal, c.currencyCode)}
              </dd>
              <dt className="font-medium">{t('billing.provider.invoiceable')}</dt>
              <dd
                className="text-right font-mono text-base font-semibold tabular-nums"
                data-testid="invoiceable-total"
              >
                {formatMoney(c.invoiceableTotal, c.currencyCode)}
              </dd>
            </dl>
            {!claimId && canManageInvoice && canReadInvoices && c.invoiceableClaimIds.length > 0 ? (
              <div className="mt-3">
                <Button
                  size="sm"
                  onClick={() =>
                    void navigate({
                      to: '/billing/invoices/new',
                      search: { currency: c.currencyCode, claims: c.invoiceableClaimIds.join(',') },
                    })
                  }
                >
                  {t('billing.provider.newInvoice')}
                </Button>
              </div>
            ) : null}
          </Card>
        ))
      )}
    </div>
  );
}
