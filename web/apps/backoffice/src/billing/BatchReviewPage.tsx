import type { BatchDecision, BatchInvoice, ReviewBatchInvoice } from '@kapsora/api-client';
import { usePermission, useSession } from '@kapsora/auth';
import {
  formatDate,
  formatDateTime,
  formatMoney,
  isZeroDecimal,
  useTranslation,
} from '@kapsora/i18n';
import {
  Badge,
  Breadcrumb,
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
  Textarea,
  useMinWidth,
  useToast,
} from '@kapsora/ui';
import { Link, useParams, useRouter, useRouterState } from '@tanstack/react-router';
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react';

import { directoryContextKey, useServices } from '../api';
import { problemOf } from '../problems';
import { BillingNav } from './BillingNav';
import {
  useBatch,
  useBatchSummary,
  useDecideBatch,
  useInvoice,
  useReviewBatchInvoice,
} from './queries';
import { batchTone, decisionTone, invoiceTone } from './status';
import { billingWorkflowCopy } from './workflowCopy';

const CUT_REASONS = [
  'TARIFF_EXCEEDED',
  'CONTRACT_TERMS',
  'NOT_COVERED',
  'DUPLICATE_SERVICE',
  'DOCUMENT_MISSING',
];

/** The statuses whose stored batch totals have been written by the batch decision. */
const DECIDED_BATCH = new Set<string>(['DECIDED', 'SETTLING', 'CLOSED']);

/**
 * One icmal in front of the payer: every invoice with the decision it has and the form for
 * the one it does not, the server's totals line beneath, and the close that the server
 * refuses to the submitter and, above the threshold, to the last decider.
 */
export function BatchReviewPage() {
  const { batchId } = useParams({ from: '/app/billing/batches/$batchId' });
  const context = useSession(directoryContextKey);
  const href = useRouterState({ select: (s) => s.location.href });
  return (
    <BatchReviewContent
      key={JSON.stringify([context, batchId, href])}
      batchId={batchId}
      context={context}
      href={href}
    />
  );
}

function BatchReviewContent({
  batchId,
  context,
  href,
}: {
  batchId: string;
  context: string;
  href: string;
}) {
  const { t, i18n } = useTranslation();
  const copy = billingWorkflowCopy(i18n.resolvedLanguage ?? i18n.language);
  const services = useServices();
  const router = useRouter();
  const toast = useToast();
  const wide = useMinWidth(768);
  const canReview = usePermission('batch.review');
  const batch = useBatch(batchId);
  const summary = useBatchSummary(batchId);
  const decide = useDecideBatch(batchId);
  const review = useReviewBatchInvoice(batchId);
  const record = batch.data?.data ?? null;
  const etag = batch.data?.etag ?? '';
  const [open, setOpen] = useState<string | null>(null);
  const [invoiceSearch, setInvoiceSearch] = useState('');
  const [pendingOnly, setPendingOnly] = useState(false);
  const [editorDirty, setEditorDirty] = useState(false);
  const [savedDecision, setSavedDecision] = useState(false);
  const nextInvoiceRef = useRef<HTMLButtonElement>(null);
  const savedDecisionRef = useRef<HTMLParagraphElement>(null);
  const openRef = useRef<string | null>(null);
  const locked = useRef(false);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  const current = useRef({ canReview, record, etag });
  useLayoutEffect(() => {
    current.current = { canReview, record, etag };
  });
  const stillHere = () =>
    alive.current &&
    directoryContextKey(services.store.getState()) === context &&
    router.state.location.href === href;

  useEffect(() => {
    if (savedDecision && !open && !review.isPending) {
      const target = nextInvoiceRef.current ?? savedDecisionRef.current;
      target?.focus();
    }
  }, [open, review.isPending, savedDecision]);

  function choose(invoiceId: string) {
    if (locked.current || !current.current.canReview || !stillHere() || editorDirty) return;
    setSavedDecision(false);
    openRef.current = openRef.current === invoiceId ? null : invoiceId;
    setOpen(openRef.current);
    setEditorDirty(false);
    review.reset();
  }

  function close(invoiceId: string) {
    if (locked.current || openRef.current !== invoiceId || !stillHere()) return;
    openRef.current = null;
    setOpen(null);
    setEditorDirty(false);
    review.reset();
  }

  async function save(invoiceId: string, baseEtag: string, body: ReviewBatchInvoice) {
    const now = current.current;
    if (
      locked.current ||
      !stillHere() ||
      !now.canReview ||
      !now.record ||
      (now.record.status !== 'SUBMITTED' && now.record.status !== 'UNDER_REVIEW') ||
      !now.record.invoices.some((invoice) => invoice.invoiceId === invoiceId) ||
      openRef.current !== invoiceId ||
      !baseEtag ||
      now.etag !== baseEtag
    )
      return;
    locked.current = true;
    setSavedDecision(false);
    try {
      await review.mutateAsync({ invoiceId, etag: baseEtag, body });
      if (stillHere() && openRef.current === invoiceId && current.current.canReview) {
        setSavedDecision(true);
        openRef.current = null;
        setOpen(null);
        setEditorDirty(false);
        toast.notify({ tone: 'success', title: t('billing.office.decisionSaved') });
      }
    } catch {
      // The mutation error remains in the form for an explicit retry.
    } finally {
      locked.current = false;
    }
  }

  async function finalize() {
    const now = current.current;
    if (
      locked.current ||
      !stillHere() ||
      openRef.current ||
      !now.canReview ||
      !now.record ||
      !now.etag ||
      (now.record.status !== 'SUBMITTED' && now.record.status !== 'UNDER_REVIEW') ||
      now.record.invoices.some((invoice) => !invoice.decision)
    )
      return;
    locked.current = true;
    try {
      await decide.mutateAsync(now.etag);
      if (stillHere() && current.current.canReview) {
        toast.notify({ tone: 'success', title: t('billing.office.batchDecided') });
      }
    } catch {
      // The server's decision problem remains visible below.
    } finally {
      locked.current = false;
    }
  }

  if (batch.isPending) return <Spinner />;
  if (batch.isError) return <ProblemAlert problem={problemOf(batch.error)} />;
  if (!record) return null;
  const reviewable =
    canReview && (record.status === 'SUBMITTED' || record.status === 'UNDER_REVIEW');
  const pending = record.invoices.filter((i) => !i.decision).length;
  // The batch's own approved, cut, returned and rejected totals are written when the batch is
  // decided. Before that they are not a running result: the per-decision table beside them is,
  // so the stored figures read as "not decided yet" instead of a zero that looks like a verdict.
  const decided = DECIDED_BATCH.has(record.status);
  const storedTotals = (amount: string) =>
    decided ? formatMoney(amount, record.currencyCode) : '—';
  const opened = open ? record.invoices.find((i) => i.invoiceId === open) : undefined;
  // Each answered invoice carries the server's cut (submitted minus approved); before any
  // answer the column would be a dash in every row, so it does not exist.
  const showCut = record.invoices.some((i) => i.cutAmount !== undefined);
  const lookup = invoiceSearch.trim().toLocaleLowerCase(i18n.language);
  const visibleInvoices = record.invoices.filter(
    (invoice) =>
      (!pendingOnly || !invoice.decision) &&
      (!lookup || invoice.invoiceNumber.toLocaleLowerCase(i18n.language).includes(lookup)),
  );

  function openNextInvoice() {
    if (!reviewable || openRef.current || editorDirty || locked.current || !stillHere()) return;
    const next = record?.invoices.find((invoice) => !invoice.decision);
    if (next) choose(next.invoiceId);
  }

  return (
    <div className="grid gap-4">
      <Breadcrumb
        items={[
          {
            label: t('billing.office.batchesTitle'),
            render: (label) => <Link to="/billing/batches">{label}</Link>,
          },
          { label: record.reference },
        ]}
      />
      <PageHeader
        title={record.reference}
        description={`${record.providerName ?? ''} · ${formatDate(record.periodFrom)} – ${formatDate(record.periodTo)} · ${record.currencyCode}`}
        actions={
          <Badge tone={batchTone(record.status)} data-testid="batch-status">
            {t(`billing.batchStatus.${record.status}`)}
          </Badge>
        }
      />
      <p className="text-fg-muted break-words text-sm" data-testid="batch-payer">
        <span className="font-medium">{t('billing.provider.batchPayerLabel')}: </span>
        {record.payerOrganizationId
          ? record.payerName?.trim() ||
            `${t('billing.provider.batchPayerUnknown')} (${record.payerOrganizationId})`
          : t('billing.provider.batchPayerUnnamed')}
      </p>
      <BillingNav />

      <Card className="min-w-0" data-testid="batch-workflow-guidance">
        <h2 className="text-base font-semibold">{copy.nextStep}</h2>
        <p className="mt-1 text-sm">
          {reviewable
            ? pending > 0
              ? copy.pending(pending, record.invoices.length)
              : copy.ready
            : record.status === 'SUBMITTED' || record.status === 'UNDER_REVIEW'
              ? pending > 0
                ? copy.readOnlyPending(pending, record.invoices.length)
                : copy.readOnlyComplete
              : copy.complete}
        </p>
        {reviewable && pending > 0 ? (
          <Button
            ref={nextInvoiceRef}
            size="sm"
            className="mt-3"
            onClick={openNextInvoice}
            disabled={Boolean(open) || review.isPending || decide.isPending}
            data-testid="next-invoice"
          >
            {copy.nextInvoice}
          </Button>
        ) : null}
        {reviewable && open ? <p className="text-fg-muted mt-2 text-xs">{copy.formOpen}</p> : null}
      </Card>

      <Card className="min-w-0">
        {savedDecision ? (
          <p
            ref={savedDecisionRef}
            role="status"
            tabIndex={-1}
            data-tour="decision-saved"
            className="text-success text-sm"
          >
            {t('billing.office.decisionSaved')}
          </p>
        ) : null}
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <h2 className="text-base font-semibold">{t('billing.office.invoices')}</h2>
          {reviewable ? (
            <span className="text-fg-muted text-sm" data-testid="pending-count">
              {t('billing.office.pending', { count: pending })}
            </span>
          ) : null}
        </div>
        {canReview ? (
          <p className="text-fg-muted mt-1 text-sm">{t('billing.office.decideHint')}</p>
        ) : null}
        <div className="mt-3 flex flex-wrap items-end gap-3">
          <FormField label={copy.invoiceSearch} className="min-w-56 flex-1 gap-2">
            <Input
              value={invoiceSearch}
              onChange={(event) => setInvoiceSearch(event.target.value)}
              placeholder={copy.invoiceSearchPlaceholder}
              data-testid="invoice-search"
              autoComplete="off"
            />
          </FormField>
          <label className="text-fg-muted flex min-h-10 items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={pendingOnly}
              onChange={(event) => setPendingOnly(event.target.checked)}
              data-testid="pending-filter"
            />
            {copy.pendingOnly}
          </label>
        </div>
        <p className="text-fg-muted mt-2 text-xs" data-testid="invoice-filter-count">
          {copy.shown(visibleInvoices.length, record.invoices.length)}
        </p>
        {visibleInvoices.length === 0 ? (
          <div className="mt-3 text-sm" data-testid="invoice-no-results">
            <p className="text-fg-muted">{copy.noMatches}</p>
            <Button
              size="sm"
              variant="secondary"
              className="mt-2"
              onClick={() => {
                setInvoiceSearch('');
                setPendingOnly(false);
              }}
            >
              {copy.clearFilters}
            </Button>
          </div>
        ) : null}
        {!wide ? (
          <ul className="mt-3 grid gap-2" data-testid="review-table">
            {visibleInvoices.map((inv) => (
              <li
                key={inv.id}
                className="bg-surface-raised border-line rounded-lg border p-3"
                data-testid="review-row"
              >
                <div className="flex items-baseline justify-between gap-3">
                  <span className="font-mono text-xs">{inv.invoiceNumber}</span>
                  <Badge tone={invoiceTone(inv.invoiceStatus)}>
                    {t(`billing.invoiceStatus.${inv.invoiceStatus}`)}
                  </Badge>
                </div>
                <p className="text-fg-muted mt-1 flex justify-between text-sm">
                  <span>{formatDate(inv.invoiceDate)}</span>
                  <span className="text-fg font-mono tabular-nums">
                    {formatMoney(inv.submittedAmount, inv.currencyCode)}
                  </span>
                </p>
                <p className="mt-2 flex items-center justify-between gap-3 text-sm">
                  <Badge tone={decisionTone(inv.decision)} data-testid="row-decision">
                    {inv.decision
                      ? t(`billing.decision.${inv.decision}`)
                      : t('billing.decision.pending')}
                  </Badge>
                  <span className="font-mono tabular-nums">
                    {inv.approvedAmount ? formatMoney(inv.approvedAmount, inv.currencyCode) : '—'}
                  </span>
                </p>
                {inv.cutAmount && !isZeroDecimal(inv.cutAmount) ? (
                  <p className="text-fg-muted mt-1 flex justify-between gap-3 text-sm">
                    <span>{t('billing.totals.cut')}</span>
                    <span className="text-fg font-mono tabular-nums" data-testid="row-cut">
                      {formatMoney(inv.cutAmount, inv.currencyCode)}
                    </span>
                  </p>
                ) : null}
                {inv.reasonCode ? (
                  <p className="text-fg-muted mt-1 text-xs">
                    {t(`billing.cutReasons.${inv.reasonCode}`, { defaultValue: inv.reasonCode })}
                    {inv.reasonText ? ` · ${inv.reasonText}` : ''}
                  </p>
                ) : null}
                {reviewable ? (
                  <div className="mt-2">
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => choose(inv.invoiceId)}
                      data-tour={!inv.decision ? 'invoice-decide' : undefined}
                      disabled={review.isPending || decide.isPending || editorDirty}
                      aria-expanded={open === inv.invoiceId}
                    >
                      {t('billing.office.decide')}
                    </Button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        ) : (
          <div className="relative mt-3 overflow-x-auto">
            <Table compact data-testid="review-table">
              <THead>
                <TR>
                  <TH>{t('billing.office.invoice')}</TH>
                  <TH>{t('billing.office.status')}</TH>
                  <TH className="text-right">{t('billing.office.submitted')}</TH>
                  <TH>{t('billing.office.decide')}</TH>
                  <TH className="text-right">{t('billing.office.approvedAmount')}</TH>
                  {showCut ? <TH className="text-right">{t('billing.totals.cut')}</TH> : null}
                  <TH>{t('billing.office.reasonCode')}</TH>
                  {reviewable ? <TH /> : null}
                </TR>
              </THead>
              <TBody>
                {visibleInvoices.map((inv) => (
                  <TR key={inv.id} data-testid="review-row">
                    <TD className="font-mono text-xs whitespace-nowrap">
                      {inv.invoiceNumber}
                      <span className="text-fg-muted block font-sans">
                        {formatDate(inv.invoiceDate)}
                      </span>
                    </TD>
                    <TD>
                      <Badge tone={invoiceTone(inv.invoiceStatus)}>
                        {t(`billing.invoiceStatus.${inv.invoiceStatus}`)}
                      </Badge>
                    </TD>
                    <TD className="text-right font-mono tabular-nums">
                      {formatMoney(inv.submittedAmount, inv.currencyCode)}
                    </TD>
                    <TD>
                      <Badge tone={decisionTone(inv.decision)} data-testid="row-decision">
                        {inv.decision
                          ? t(`billing.decision.${inv.decision}`)
                          : t('billing.decision.pending')}
                      </Badge>
                      {/* Who decided sits under the decision rather than in a column of its own:
                          at 1366 px the extra column pushed "Fatura kararı" past the edge. */}
                      {inv.decidedByDisplayName ? (
                        <span
                          className="text-fg-muted mt-1 block text-xs"
                          data-testid="row-decided-by"
                        >
                          <span className="sr-only">{t('billing.office.decidedBy')}: </span>
                          {inv.decidedByDisplayName}
                        </span>
                      ) : null}
                    </TD>
                    <TD className="text-right font-mono tabular-nums">
                      {inv.approvedAmount ? formatMoney(inv.approvedAmount, inv.currencyCode) : '—'}
                    </TD>
                    {showCut ? (
                      <TD className="text-right font-mono tabular-nums" data-testid="row-cut">
                        {inv.cutAmount ? formatMoney(inv.cutAmount, inv.currencyCode) : '—'}
                      </TD>
                    ) : null}
                    <TD className="text-sm">
                      {inv.reasonCode
                        ? t(`billing.cutReasons.${inv.reasonCode}`, {
                            defaultValue: inv.reasonCode,
                          })
                        : '—'}
                      {inv.reasonText ? (
                        <span className="text-fg-muted block text-xs">{inv.reasonText}</span>
                      ) : null}
                    </TD>
                    {reviewable ? (
                      <TD>
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => choose(inv.invoiceId)}
                          data-tour={!inv.decision ? 'invoice-decide' : undefined}
                          disabled={review.isPending || decide.isPending || editorDirty}
                          aria-expanded={open === inv.invoiceId}
                        >
                          {t('billing.office.decide')}
                        </Button>
                      </TD>
                    ) : null}
                  </TR>
                ))}
              </TBody>
            </Table>
          </div>
        )}
        {reviewable && opened ? (
          <DecisionForm
            key={opened.invoiceId}
            etag={etag}
            invoice={opened}
            canReview={canReview}
            pending={review.isPending}
            error={review.isError ? review.error : null}
            onSave={save}
            onDone={() => close(opened.invoiceId)}
            onDirtyChange={setEditorDirty}
          />
        ) : null}
      </Card>

      <Card>
        <h2
          className="text-base font-semibold"
          data-tour={summary.data && !summary.isFetching ? 'batch-totals' : undefined}
        >
          {t('billing.office.totalsLine')}
        </h2>
        <p className="text-fg-muted mt-1 text-xs">{t('billing.totals.arithmetic')}</p>
        {summary.isError ? (
          <div className="mt-3">
            <ProblemAlert problem={problemOf(summary.error)} />
            <Button
              type="button"
              size="sm"
              variant="secondary"
              onClick={() => void summary.refetch()}
            >
              {t('billing.office.summaryRetry')}
            </Button>
          </div>
        ) : summary.data && !summary.isFetching ? (
          // The figures block is capped at 24rem, so its column is too; the breakdown table takes
          // the rest. Below xl the two stack and the table has the card's whole width, rather
          // than half of it and an edge it runs into.
          <div
            className="mt-3 grid gap-4 xl:grid-cols-[minmax(0,24rem)_minmax(0,1fr)]"
            data-testid="batch-totals"
          >
            <div className="self-start">
              <dl className="max-w-sm grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm">
                <dt className="text-fg-muted">{t('billing.totals.submitted')}</dt>
                <dd className="text-right font-mono tabular-nums" data-testid="total-submitted">
                  {formatMoney(summary.data.batch.submittedTotal, record.currencyCode)}
                </dd>
                <dt className="font-medium">{t('billing.totals.approved')}</dt>
                <dd
                  className="text-right font-mono font-semibold tabular-nums"
                  data-testid="total-approved"
                >
                  {storedTotals(summary.data.batch.approvedTotal)}
                </dd>
                <dt className="text-fg-muted">{t('billing.totals.cut')}</dt>
                <dd className="text-right font-mono tabular-nums" data-testid="total-cut">
                  {storedTotals(summary.data.batch.cutTotal)}
                </dd>
                <dt className="text-fg-muted">{t('billing.totals.returned')}</dt>
                <dd className="text-right font-mono tabular-nums" data-testid="total-returned">
                  {storedTotals(summary.data.batch.returnedTotal)}
                </dd>
                <dt className="text-fg-muted">{t('billing.totals.rejected')}</dt>
                <dd className="text-right font-mono tabular-nums" data-testid="total-rejected">
                  {storedTotals(summary.data.batch.rejectedTotal)}
                </dd>
              </dl>
              {decided ? null : (
                <p className="text-fg-muted mt-2 max-w-sm text-xs" data-testid="totals-undecided">
                  {t('billing.office.totalsUndecided')}
                </p>
              )}
            </div>
            {!wide ? (
              <ul className="grid gap-2" data-testid="decision-breakdown">
                {[
                  ...summary.data.decisions.map((row) => ({
                    key: row.decision,
                    label: t(`billing.decision.${row.decision}`),
                    count: row.count,
                    submitted: row.submittedTotal,
                    approved: row.approvedTotal as string | null,
                  })),
                  {
                    key: 'pending',
                    label: t('billing.decision.pending'),
                    count: summary.data.pendingCount,
                    submitted: summary.data.pendingTotal,
                    approved: null,
                  },
                ].map((row) => (
                  <li
                    key={row.key}
                    className="bg-surface-raised border-line rounded-lg border p-3 text-sm"
                    data-testid={`decision-${row.key === 'pending' ? 'PENDING' : row.key}`}
                  >
                    <div className="flex items-baseline justify-between gap-3">
                      <span>{row.label}</span>
                      <span className="text-fg-muted">
                        {t('billing.provider.invoiceCount', { count: row.count })}
                      </span>
                    </div>
                    <p className="text-fg-muted mt-1 flex justify-between">
                      <span>{t('billing.totals.submitted')}</span>
                      <span className="text-fg font-mono tabular-nums">
                        {formatMoney(row.submitted, record.currencyCode)}
                      </span>
                    </p>
                    {row.approved !== null ? (
                      <p className="text-fg-muted mt-1 flex justify-between">
                        <span>{t('billing.totals.approved')}</span>
                        <span className="text-fg font-mono tabular-nums">
                          {formatMoney(row.approved, record.currencyCode)}
                        </span>
                      </p>
                    ) : null}
                  </li>
                ))}
              </ul>
            ) : (
              <div className="relative overflow-x-auto">
                <Table>
                  <THead>
                    <TR>
                      <TH>{t('billing.office.decide')}</TH>
                      <TH className="text-right">{t('billing.office.invoices')}</TH>
                      <TH className="text-right">{t('billing.totals.submitted')}</TH>
                      <TH className="text-right">{t('billing.totals.approved')}</TH>
                    </TR>
                  </THead>
                  <TBody>
                    {summary.data.decisions.map((row) => (
                      <DecisionTotal key={row.decision} row={row} currency={record.currencyCode} />
                    ))}
                    <TR>
                      <TD>{t('billing.decision.pending')}</TD>
                      <TD className="text-right font-mono tabular-nums">
                        {summary.data.pendingCount}
                      </TD>
                      <TD className="text-right font-mono tabular-nums" data-testid="pending-total">
                        {formatMoney(summary.data.pendingTotal, record.currencyCode)}
                      </TD>
                      <TD />
                    </TR>
                  </TBody>
                </Table>
              </div>
            )}
          </div>
        ) : (
          <Spinner />
        )}
      </Card>

      {reviewable ? (
        <Card>
          {/* The mark sits beside the heading, not inside it: it is not part of the name. */}
          <div className="flex items-baseline gap-1.5">
            <h2
              className="text-base font-semibold"
              data-tour={pending > 0 || open ? 'batch-finalize' : undefined}
            >
              {t('billing.office.decideBatch')}
            </h2>
            <HelpHint term="dortGoz" />
          </div>
          <p className="text-fg-muted mt-1 text-sm">{t('billing.office.decideBatchHint')}</p>
          <ProblemAlert
            problem={decide.isError ? problemOf(decide.error) : null}
            className="mt-3"
          />
          {pending === 0 && open ? (
            <p className="text-fg-muted mt-3 text-sm">{t('billing.office.closeDecisionFirst')}</p>
          ) : null}
          {pending === 0 && !open ? (
            <div className="mt-3">
              <Button
                onClick={() => void finalize()}
                loading={decide.isPending || review.isPending}
                data-testid="decide-batch"
                data-tour="batch-finalize"
              >
                {t('billing.office.decideBatch')}
              </Button>
            </div>
          ) : null}
        </Card>
      ) : record.decidedAt ? (
        <p className="text-fg-muted text-sm" data-testid="decided-line">
          {t('billing.office.decidedAt')}: {formatDateTime(record.decidedAt)}
        </p>
      ) : null}
    </div>
  );
}

function DecisionTotal({
  row,
  currency,
}: {
  row: { decision: BatchDecision; count: number; submittedTotal: string; approvedTotal: string };
  currency: string;
}) {
  const { t } = useTranslation();
  return (
    <TR data-testid={`decision-${row.decision}`}>
      <TD>{t(`billing.decision.${row.decision}`)}</TD>
      <TD className="text-right font-mono tabular-nums">{row.count}</TD>
      <TD className="text-right font-mono tabular-nums">
        {formatMoney(row.submittedTotal, currency)}
      </TD>
      <TD className="text-right font-mono tabular-nums">
        {formatMoney(row.approvedTotal, currency)}
      </TD>
    </TR>
  );
}

/** One decision for one invoice; the server checks the amount and the reason. */
function DecisionForm({
  etag,
  invoice,
  canReview,
  pending,
  error,
  onSave,
  onDone,
  onDirtyChange,
}: {
  etag: string;
  invoice: BatchInvoice;
  canReview: boolean;
  pending: boolean;
  error: unknown;
  onSave: (invoiceId: string, etag: string, body: ReviewBatchInvoice) => void;
  onDone: () => void;
  onDirtyChange: (dirty: boolean) => void;
}) {
  const { t, i18n } = useTranslation();
  const copy = billingWorkflowCopy(i18n.resolvedLanguage ?? i18n.language);
  const formRef = useRef<HTMLFormElement>(null);
  const decisionRef = useRef<HTMLSelectElement>(null);
  const initial = (version: string) => {
    const values = {
      decision: (invoice.decision ?? '') as BatchDecision | '',
      approvedAmount: invoice.decision === 'CUT' ? (invoice.approvedAmount ?? '') : '',
      reasonCode: invoice.reasonCode ?? '',
      reasonText: invoice.reasonText ?? '',
    };
    return { baseEtag: version, ...values, base: values };
  };
  const [storedDraft, setDraft] = useState(() => initial(etag));
  const [showNote, setShowNote] = useState(Boolean(invoice.reasonText?.trim()));
  const [noteTouched, setNoteTouched] = useState(false);
  const dirty =
    storedDraft.decision !== storedDraft.base.decision ||
    storedDraft.approvedAmount !== storedDraft.base.approvedAmount ||
    storedDraft.reasonCode !== storedDraft.base.reasonCode ||
    storedDraft.reasonText !== storedDraft.base.reasonText;
  const draft = storedDraft.baseEtag !== etag && !dirty && !pending ? initial(etag) : storedDraft;
  const outdated = draft.baseEtag !== etag;
  const noteVisible = noteTouched ? showNote : Boolean(draft.reasonText.trim());

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  useEffect(() => {
    formRef.current?.scrollIntoView?.({ block: 'start' });
    decisionRef.current?.focus({ preventScroll: true });
  }, []);

  function edit(change: Partial<typeof draft>) {
    setDraft({ ...draft, ...change });
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!canReview || pending || !draft.decision || outdated) return;
    onSave(invoice.invoiceId, draft.baseEtag, {
      decision: draft.decision,
      ...(draft.decision === 'CUT' ? { approvedAmount: draft.approvedAmount.trim() } : {}),
      ...(draft.decision !== 'APPROVE' ? { reasonCode: draft.reasonCode.trim() } : {}),
      ...(draft.reasonText.trim() ? { reasonText: draft.reasonText.trim() } : {}),
    });
  }

  return (
    <form
      ref={formRef}
      onSubmit={submit}
      className="border-line bg-surface-sunken mt-5 grid scroll-mt-24 gap-4 rounded-xl border p-4 md:grid-cols-4 md:p-5"
      noValidate
      data-testid="decision-form"
      aria-label={`${t('billing.office.decide')} ${invoice.invoiceNumber}`}
    >
      <p className="text-base font-semibold md:col-span-4" data-testid="deciding-for">
        {t('billing.office.decidingFor', { number: invoice.invoiceNumber })} ·{' '}
        <span className="font-mono tabular-nums">
          {formatMoney(invoice.submittedAmount, invoice.currencyCode)}
        </span>
      </p>
      <InvoiceClaims invoiceId={invoice.invoiceId} currency={invoice.currencyCode} />
      {outdated && dirty ? (
        <div className="md:col-span-4" data-testid="decision-outdated">
          <p className="text-sm">{t('billing.office.draftOutdated')}</p>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={pending}
            onClick={() => setDraft(initial(etag))}
          >
            {t('billing.office.discardAndReload')}
          </Button>
        </div>
      ) : null}
      <FormField
        label={t('billing.office.decide')}
        className="md:col-span-2"
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Select
          ref={decisionRef}
          name="decision"
          data-tour="invoice-decision"
          value={draft.decision}
          onChange={(e) => edit({ decision: e.target.value as BatchDecision })}
          placeholder={t('billing.office.selectDecision')}
          disabled={pending || outdated}
          options={[
            { value: 'APPROVE', label: t('billing.office.approve') },
            { value: 'CUT', label: t('billing.office.cut') },
            { value: 'RETURN', label: t('billing.office.return') },
            { value: 'REJECT', label: t('billing.office.reject') },
          ]}
        />
      </FormField>
      {draft.decision === 'CUT' ? (
        <FormField
          label={t('billing.office.approvedAmount')}
          required
          requiredLabel={t('common.requiredMark')}
          hint={`< ${formatMoney(invoice.submittedAmount, invoice.currencyCode)}`}
        >
          <Input
            name="approvedAmount"
            inputMode="decimal"
            value={draft.approvedAmount}
            onChange={(e) => edit({ approvedAmount: e.target.value })}
            disabled={pending || outdated}
            className="text-right font-mono"
            required
          />
        </FormField>
      ) : null}
      {draft.decision && draft.decision !== 'APPROVE' ? (
        <FormField
          label={t('billing.office.reasonCode')}
          required
          requiredLabel={t('common.requiredMark')}
        >
          {draft.decision === 'CUT' ? (
            <Select
              name="reasonCode"
              value={draft.reasonCode}
              onChange={(e) => edit({ reasonCode: e.target.value })}
              disabled={pending || outdated}
              options={CUT_REASONS.map((c) => ({ value: c, label: t(`billing.cutReasons.${c}`) }))}
              placeholder="—"
            />
          ) : (
            <Input
              name="reasonCode"
              value={draft.reasonCode}
              onChange={(e) => edit({ reasonCode: e.target.value.toUpperCase() })}
              disabled={pending || outdated}
              className="font-mono"
              required
            />
          )}
        </FormField>
      ) : null}
      <div className="md:col-span-4">
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-expanded={noteVisible}
          data-testid="optional-note-toggle"
          onClick={() => {
            setNoteTouched(true);
            setShowNote(!noteVisible);
          }}
        >
          {noteVisible ? copy.hideNote : copy.optionalNote}
        </Button>
        {noteVisible ? (
          <FormField label={t('billing.office.reasonText')}>
            <Textarea
              name="reasonText"
              rows={2}
              value={draft.reasonText}
              onChange={(e) => edit({ reasonText: e.target.value })}
              disabled={pending || outdated}
            />
          </FormField>
        ) : null}
      </div>
      <div className="md:col-span-4">
        <ProblemAlert problem={error ? problemOf(error) : null} className="mb-3" />
        <div className="border-line flex flex-wrap gap-2 border-t pt-4">
          <Button
            type="submit"
            loading={pending}
            disabled={!draft.decision || outdated}
            data-testid="save-decision"
            data-tour="invoice-save"
          >
            {t('billing.office.saveDecision')}
          </Button>
          <Button type="button" size="sm" variant="secondary" onClick={onDone} disabled={pending}>
            {t('common.cancel')}
          </Button>
        </div>
      </div>
    </form>
  );
}

/**
 * The claims the invoice carries, each opening the claim itself — which answers with the
 * projection the reader holds, so a financial reviewer sees the lines and the sponsor's HR
 * never sees a line description.
 */
function InvoiceClaims({ invoiceId, currency }: { invoiceId: string; currency: string }) {
  const canReadInvoice = usePermission('invoice.read');
  const canReadClaim = usePermission('claim.read');
  if (!canReadInvoice) return null;
  return (
    <ReadableInvoiceClaims invoiceId={invoiceId} currency={currency} canReadClaim={canReadClaim} />
  );
}

function ReadableInvoiceClaims({
  invoiceId,
  currency,
  canReadClaim,
}: {
  invoiceId: string;
  currency: string;
  canReadClaim: boolean;
}) {
  const { t } = useTranslation();
  const invoice = useInvoice(invoiceId);
  if (invoice.isPending) {
    return (
      <p className="text-fg-muted flex items-center gap-2 text-sm md:col-span-4" aria-busy="true">
        <Spinner /> {t('billing.report.claimsLoading')}
      </p>
    );
  }
  if (invoice.isError) {
    return (
      <div className="md:col-span-4">
        <ProblemAlert problem={problemOf(invoice.error)} />
      </div>
    );
  }
  const allocations = invoice.data.data.allocations;
  return (
    <div className="md:col-span-4" data-testid="invoice-claims">
      <h3 className="text-sm font-semibold">{t('billing.report.claimsOnInvoice')}</h3>
      <ul className="mt-1 grid max-w-lg gap-1 text-sm">
        {allocations.map((a) => (
          <li
            key={a.claimId}
            className="grid grid-cols-[minmax(0,1fr)_9rem] items-baseline gap-x-3"
            data-testid="invoice-claim"
          >
            {canReadClaim ? (
              <Link
                to="/claims/$claimId"
                params={{ claimId: a.claimId }}
                className="text-primary font-mono text-xs underline-offset-4 hover:underline"
              >
                {a.claimReference}
              </Link>
            ) : (
              <span className="font-mono text-xs">{a.claimReference}</span>
            )}
            <span className="text-right font-mono tabular-nums">
              {formatMoney(a.allocatedAmount, currency)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
