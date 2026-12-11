import type { Invoice } from '@kapsora/api-client';
import { formatMoney, isZeroDecimal, useTranslation } from '@kapsora/i18n';
import { Badge, Button, Card, ProblemAlert, Spinner } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';

import { problemOf } from '../problems';
import { useBatch } from './queries';
import { batchTone, decisionTone } from './status';

/**
 * The payer's answer to this invoice, read from the icmal it sits in: what was sent, what the
 * payer approved, the decision and its reason. The invoice itself carries none of these, and
 * the icmal is the one record that does; it is the same body the provider's icmal page reads,
 * under the same `invoice.read`. A cut is written as adjustments on the invoice's claims, so
 * the note under a cut says why their approved totals now read below what was allocated.
 *
 * The cut is the server's `cutAmount` (submitted minus approved, computed there), shown only
 * when the payer answered and took something off; the screen never subtracts the two itself.
 */
export function InvoiceDecisionCard({ record }: { record: Invoice }) {
  const { t } = useTranslation();
  const batch = useBatch(record.batchId ?? null);
  if (!record.batchId) return null;

  if (batch.isPending) {
    return (
      <Card>
        <h2 className="text-base font-semibold">{t('billing.provider.invoiceDecisionTitle')}</h2>
        <Spinner />
      </Card>
    );
  }
  if (batch.isError) {
    return (
      <Card>
        <h2 className="text-base font-semibold">{t('billing.provider.invoiceDecisionTitle')}</h2>
        <ProblemAlert problem={problemOf(batch.error)} className="mt-3" />
        <Button size="sm" variant="secondary" onClick={() => void batch.refetch()}>
          {t('common.retry')}
        </Button>
      </Card>
    );
  }
  const icmal = batch.data.data;
  const row = icmal.invoices.find((inv) => inv.invoiceId === record.id);
  if (!row) return null;

  return (
    <Card data-testid="invoice-decision">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h2 className="text-base font-semibold">{t('billing.provider.invoiceDecisionTitle')}</h2>
        <span className="flex flex-wrap items-center gap-2 text-sm">
          <Link
            to="/billing/batches/$batchId"
            params={{ batchId: icmal.id }}
            className="text-primary font-mono text-xs underline-offset-4 hover:underline"
          >
            {icmal.reference}
          </Link>
          <Badge tone={batchTone(icmal.status)}>{t(`billing.batchStatus.${icmal.status}`)}</Badge>
        </span>
      </div>
      <dl
        className="mt-3 max-w-sm grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm"
        data-testid="invoice-decision-figures"
      >
        <dt className="text-fg-muted">{t('billing.totals.submitted')}</dt>
        <dd className="text-right font-mono tabular-nums" data-testid="invoice-decision-submitted">
          {formatMoney(row.submittedAmount, row.currencyCode)}
        </dd>
        <dt className="text-fg-muted">{t('billing.provider.decision')}</dt>
        <dd className="text-right">
          <Badge tone={decisionTone(row.decision)} data-testid="invoice-decision-badge">
            {row.decision ? t(`billing.decision.${row.decision}`) : t('billing.decision.pending')}
          </Badge>
        </dd>
        {row.cutAmount && !isZeroDecimal(row.cutAmount) ? (
          <>
            <dt className="text-fg-muted">{t('billing.totals.cut')}</dt>
            <dd
              className="text-right font-mono tabular-nums"
              data-testid="invoice-decision-cut-amount"
            >
              {formatMoney(row.cutAmount, row.currencyCode)}
            </dd>
          </>
        ) : null}
        <dt className="font-medium">{t('billing.provider.approvedAmount')}</dt>
        <dd
          className="text-right font-mono font-semibold tabular-nums"
          data-testid="invoice-decision-approved"
        >
          {row.approvedAmount ? formatMoney(row.approvedAmount, row.currencyCode) : '—'}
        </dd>
        {row.reasonCode ? (
          <>
            <dt className="text-fg-muted">{t('billing.provider.reason')}</dt>
            <dd className="text-right" data-testid="invoice-decision-reason">
              {t(`billing.cutReasons.${row.reasonCode}`, { defaultValue: row.reasonCode })}
              {row.reasonText ? (
                <span className="text-fg-muted block text-xs">{row.reasonText}</span>
              ) : null}
            </dd>
          </>
        ) : null}
      </dl>
      {row.decision === 'CUT' ? (
        <p className="text-fg-muted mt-2 max-w-prose text-xs" data-testid="invoice-decision-cut">
          {t('billing.provider.invoiceCutNote')}
        </p>
      ) : null}
      {!row.decision ? (
        <p className="text-fg-muted mt-2 text-xs">{t('billing.provider.invoiceDecisionPending')}</p>
      ) : null}
    </Card>
  );
}
