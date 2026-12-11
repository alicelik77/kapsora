import type { Invoice } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import type { FiscalInvoiceCandidate } from '@kapsora/api-client';
import { formatDate, formatDateTime, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Breadcrumb,
  Button,
  EmptyState,
  PageHeader,
  ProblemAlert,
  Spinner,
  useToast,
} from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';
import { Link, useParams } from '@tanstack/react-router';
import { useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { useFiscalAssociation, useFiscalInvoiceCandidates, useFiscalItem } from './queries';
import { XMLValidationSection } from './XMLValidationSection';
import { SignatureVerificationSection } from './SignatureVerificationSection';
import { MockFiscalResponsePanel } from './MockFiscalResponsePanel';
import { SyntheticMatchLink } from './SyntheticMatchLink';

function sameDecimal(left: string, right: string): boolean {
  const canonical = (value: string) => {
    const match = /^([+-]?)(\d+)(?:\.(\d+))?$/.exec(value.trim());
    if (!match) return null;
    const integer = (match[2] ?? '').replace(/^0+(?=\d)/, '');
    const fraction = (match[3] ?? '').replace(/0+$/, '');
    const negative = match[1] === '-' && (integer !== '0' || fraction !== '');
    return `${negative ? '-' : ''}${integer}${fraction ? `.${fraction}` : ''}`;
  };
  const a = canonical(left);
  return a !== null && a === canonical(right);
}

export function FiscalInboxDetailPage() {
  const { inboxId } = useParams({ from: '/app/fiscal/inbox/$inboxId' });
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canMatch = usePermission('fiscal.edocument.match');
  const canInvoiceRead = usePermission('invoice.read');
  const canInvoiceManage = usePermission('invoice.manage');
  const canProviderRead = usePermission('provider.read');
  const canSuggest = canMatch && canInvoiceRead;
  const canAssociate = canSuggest && canInvoiceManage;
  const toast = useToast();
  const detail = useFiscalItem(inboxId);
  const item = !detail.isError ? detail.data?.data.item : undefined;
  const provider = useQuery({
    queryKey: ['fiscal-provider-name', tenantId, context, item?.providerOrganizationId],
    queryFn: async () => {
      let cursor: string | undefined;
      for (let pageNo = 0; pageNo < 10; pageNo += 1) {
        const page = await ops.providers.list(tenantId, {
          limit: 100,
          ...(cursor ? { cursor } : {}),
        });
        const match = page.items.find(
          (profile) => profile.tenantOrganizationId === item?.providerOrganizationId,
        );
        if (match) return match.organizationName;
        if (!page.nextCursor) break;
        cursor = page.nextCursor;
      }
      return null;
    },
    enabled: canProviderRead && Boolean(item),
  });
  const selectionScope = `${tenantId}:${context}:${inboxId}:${item?.rowVersion ?? ''}`;
  const [cursorState, setCursorState] = useState<{ scope: string; cursor: string } | null>(null);
  const invoiceCursor = cursorState?.scope === selectionScope ? cursorState.cursor : undefined;
  const [selection, setSelection] = useState<{
    scope: string;
    candidate: FiscalInvoiceCandidate;
  } | null>(null);
  const [localError, setLocalError] = useState('');
  const [conflictedScope, setConflictedScope] = useState<string | null>(null);
  const candidates = useFiscalInvoiceCandidates(
    inboxId,
    item?.rowVersion,
    invoiceCursor,
    canSuggest,
  );
  const candidatePage =
    canSuggest && !candidates.isError && candidates.data?.inboxRowVersion === item?.rowVersion
      ? candidates.data
      : undefined;
  const candidateVersionConflict = Boolean(
    candidates.data && item && candidates.data.inboxRowVersion !== item.rowVersion,
  );
  const chosen =
    selection?.scope === selectionScope
      ? candidatePage?.items.find(
          (entry) =>
            entry.id === selection.candidate.id &&
            entry.rowVersion === selection.candidate.rowVersion,
        )
      : undefined;
  const selectedId = (candidatePage && chosen?.id) || item?.invoiceId || '';
  const selectedInvoice = useQuery({
    queryKey: ['fiscal-manual-invoice', tenantId, context, selectedId],
    queryFn: () => ops.billing.getInvoice(tenantId, selectedId),
    enabled: canInvoiceRead && Boolean(selectedId),
    retry: false,
  });
  const invoice: Invoice | undefined = selectedInvoice.isError
    ? undefined
    : selectedInvoice.data?.data;
  const pairs =
    item && invoice
      ? [
          {
            label: t('fiscalInbox.invoiceNumber'),
            xml: item.invoiceNumber,
            manual: invoice.invoiceNumber,
            equal: item.invoiceNumber === invoice.invoiceNumber,
          },
          {
            label: t('fiscalInbox.invoiceDate'),
            xml: item.issueDate,
            manual: invoice.invoiceDate,
            equal: item.issueDate === invoice.invoiceDate,
          },
          {
            label: t('fiscalInbox.invoiceCurrency'),
            xml: item.currencyCode,
            manual: invoice.currencyCode,
            equal: item.currencyCode === invoice.currencyCode,
          },
          {
            label: t('fiscalInbox.invoicePayable'),
            xml: item.payableAmount,
            manual: invoice.payableAmount,
            equal: sameDecimal(item.payableAmount, invoice.payableAmount),
          },
        ]
      : [];
  const matching = Boolean(
    item &&
    invoice &&
    invoice.id === chosen?.id &&
    Boolean(candidatePage) &&
    invoice.rowVersion === chosen?.rowVersion &&
    chosen.associationEligible &&
    chosen.numberMatches &&
    chosen.dateMatches &&
    !chosen.alreadyLinked &&
    invoice.status === 'DRAFT' &&
    invoice.source === 'MANUAL' &&
    invoice.providerOrganizationId === item.providerOrganizationId &&
    pairs.every((pair) => pair.equal),
  );
  const associated = useFiscalAssociation(inboxId);
  const commandProblem = associated.link.error || associated.unlink.error;
  const problem = commandProblem ? problemOf(commandProblem) : null;
  const stale =
    conflictedScope === selectionScope ||
    candidateVersionConflict ||
    (candidates.isError && [409, 412].includes(problemOf(candidates.error).status)) ||
    problem?.status === 409 ||
    problem?.status === 412 ||
    Boolean(chosen && invoice && invoice.rowVersion !== chosen.rowVersion);
  const accessLost = problem?.status === 403 || problem?.status === 404;

  async function reload() {
    setConflictedScope(null);
    setLocalError('');
    setSelection(null);
    setCursorState(null);
    associated.link.reset();
    associated.unlink.reset();
    await Promise.all([
      detail.refetch(),
      candidates.refetch(),
      ...(selectedId ? [selectedInvoice.refetch()] : []),
    ]);
  }
  async function link() {
    setLocalError('');
    if (
      !canAssociate ||
      candidates.isError ||
      !matching ||
      !invoice ||
      !detail.data?.etag ||
      !item ||
      item.invoiceId ||
      stale
    ) {
      setLocalError(t('fiscalInbox.matchRequired'));
      return;
    }
    try {
      await associated.link.mutateAsync({
        etag: detail.data.etag,
        body: { invoiceId: invoice.id, invoiceVersion: invoice.rowVersion },
      });
      setSelection(null);
      toast.notify({ tone: 'success', title: t('fiscalInbox.linkSuccess') });
    } catch (error) {
      const status = problemOf(error).status;
      if (status === 409 || status === 412) setConflictedScope(selectionScope);
    }
  }
  async function unlink() {
    setLocalError('');
    if (
      !canAssociate ||
      candidates.isError ||
      !item?.invoiceId ||
      !invoice ||
      invoice.id !== item.invoiceId ||
      invoice.status !== 'DRAFT' ||
      !detail.data?.etag ||
      stale
    )
      return;
    try {
      await associated.unlink.mutateAsync({
        etag: detail.data.etag,
        invoiceVersion: invoice.rowVersion,
      });
      setSelection(null);
      toast.notify({ tone: 'success', title: t('fiscalInbox.unlinkSuccess') });
    } catch (error) {
      const status = problemOf(error).status;
      if (status === 409 || status === 412) setConflictedScope(selectionScope);
    }
  }

  if (detail.isPending) return <Spinner />;
  if (detail.isError)
    return (
      <div className="grid gap-3">
        <Link to="/fiscal/inbox">{t('fiscalInbox.title')}</Link>
        <ProblemAlert
          problem={problemOf(detail.error)}
          actions={
            <Button variant="secondary" onClick={() => void detail.refetch()}>
              {t('fiscalInbox.retry')}
            </Button>
          }
        />
      </div>
    );
  if (!item) return <EmptyState title={t('fiscalInbox.detailUnavailable')} />;
  return (
    <div className="grid min-w-0 gap-4">
      <Breadcrumb
        items={[
          {
            label: t('fiscalInbox.title'),
            render: (label) => <Link to="/fiscal/inbox">{label}</Link>,
          },
          { label: item.invoiceNumber },
        ]}
      />
      <SyntheticMatchLink />
      <PageHeader title={item.invoiceNumber} description={t('fiscalInbox.title')} />
      <div
        className="border-line bg-surface-raised rounded-lg border p-4 text-sm"
        role="note"
        data-testid="fiscal-trust-notice"
      >
        {t('fiscalInbox.trustNotice')}
      </div>
      <section className="border-line bg-surface-raised rounded-xl border p-4 sm:p-5">
        <div className="flex flex-wrap gap-2">
          <Badge tone="warning">{t('fiscalInbox.trustStatus')}</Badge>
          <Badge tone={item.reviewStatus === 'UNMATCHED' ? 'warning' : 'info'}>
            {t(item.reviewStatus === 'UNMATCHED' ? 'fiscalInbox.unmatched' : 'fiscalInbox.linked')}
          </Badge>
        </div>
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalInbox.providerNote')}</p>
        <dl className="mt-4 grid grid-cols-1 gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
          <Field label={t('fiscalInbox.uuid')} value={item.xmlUuid} />
          <Field label={t('fiscalInbox.issueDate')} value={formatDate(item.issueDate)} />
          <Field label={t('fiscalInbox.profile')} value={item.profileId || '—'} />
          <Field label={t('fiscalInbox.invoiceType')} value={item.invoiceTypeCode || '—'} />
          <Field label={t('fiscalInbox.currency')} value={item.currencyCode} />
          <Field
            label={t('fiscalInbox.payable')}
            value={formatMoney(item.payableAmount, item.currencyCode)}
          />
          <Field label={t('fiscalInbox.exactPayable')} value={item.payableAmount} />
          <Field
            label={t('fiscalInbox.provider')}
            value={provider.data ?? t('fiscalInbox.providerUnavailable')}
          />
          <Field
            label={t('fiscalInbox.associatedInvoice')}
            value={item.invoiceId || t('fiscalInbox.none')}
          />
        </dl>
      </section>
      <XMLValidationSection
        key={`${tenantId}:${context}:${inboxId}:${item.rawSha256}`}
        inboxId={inboxId}
        rawSha256={item.rawSha256}
      />
      {detail.data?.etag ? (
        <SignatureVerificationSection
          key={`signature:${tenantId}:${context}:${inboxId}:${item.rawSha256}:${item.rowVersion}`}
          inboxId={inboxId}
          rawSha256={item.rawSha256}
          etag={detail.data.etag}
          onStale={() => void detail.refetch()}
        />
      ) : null}
      {detail.data?.etag ? (
        <MockFiscalResponsePanel
          key={`response:${tenantId}:${context}:${inboxId}:${item.rawSha256}:${item.rowVersion}`}
          inboxId={inboxId}
          rawSha256={item.rawSha256}
          inboxEtag={detail.data.etag}
          onStale={() => void detail.refetch()}
        />
      ) : null}
      {canSuggest ? (
        <section
          className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5"
          aria-labelledby="fiscal-compare-title"
        >
          <h2 id="fiscal-compare-title" className="text-lg font-semibold">
            {t('fiscalInbox.compareTitle')}
          </h2>
          <p className="text-fg-muted mt-1 text-sm">{t('fiscalInbox.invoiceGuidance')}</p>
          {candidates.isPending || (selectedId && selectedInvoice.isPending) ? <Spinner /> : null}
          {candidates.isError ? <ProblemAlert problem={problemOf(candidates.error)} /> : null}
          {selectedInvoice.isError ? (
            <ProblemAlert problem={problemOf(selectedInvoice.error)} />
          ) : null}
          {candidatePage?.multiplicity === 'NONE' ? (
            <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.noInvoices')}</p>
          ) : null}
          {candidatePage?.multiplicity === 'ONE' ? (
            <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.oneCandidate')}</p>
          ) : null}
          {candidatePage?.multiplicity === 'MANY' ? (
            <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.manyCandidates')}</p>
          ) : null}
          {candidatePage &&
          candidatePage.items.length === 0 &&
          candidatePage.multiplicity !== 'NONE' ? (
            <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.pageEmpty')}</p>
          ) : null}
          {candidatePage?.items.length ? (
            <div className="mt-4 grid gap-2" role="group" aria-label={t('fiscalInbox.invoice')}>
              {candidatePage.items.map((entry) => {
                const reasons = [
                  !entry.numberMatches && t('fiscalInbox.numberMismatch'),
                  !entry.dateMatches && t('fiscalInbox.dateMismatch'),
                  entry.alreadyLinked && t('fiscalInbox.alreadyLinked'),
                  !entry.associationEligible &&
                    !entry.alreadyLinked &&
                    entry.numberMatches &&
                    entry.dateMatches &&
                    t('fiscalInbox.notEligible'),
                ].filter(Boolean);
                return (
                  <label
                    key={entry.id}
                    className="border-line flex min-w-0 items-start gap-3 rounded-lg border p-3 text-sm"
                  >
                    <input
                      type="radio"
                      name="fiscal-candidate"
                      value={entry.id}
                      checked={chosen?.id === entry.id}
                      disabled={
                        !canAssociate ||
                        Boolean(item.invoiceId) ||
                        !entry.associationEligible ||
                        !entry.numberMatches ||
                        !entry.dateMatches ||
                        entry.alreadyLinked ||
                        stale
                      }
                      onChange={() => {
                        setSelection({ scope: selectionScope, candidate: entry });
                        setLocalError('');
                      }}
                    />
                    <span className="min-w-0">
                      <span className="block font-medium break-all">
                        {entry.invoiceNumber} · {formatDate(entry.invoiceDate)} ·{' '}
                        {formatMoney(entry.payableAmount, entry.currencyCode)}
                      </span>
                      {reasons.length ? (
                        <span className="text-fg-muted block">{reasons.join(' · ')}</span>
                      ) : (
                        <span className="text-fg-muted block">
                          {t('fiscalInbox.exactCandidate')}
                        </span>
                      )}
                    </span>
                  </label>
                );
              })}
            </div>
          ) : null}
          {candidatePage?.nextCursor ? (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                setCursorState({ scope: selectionScope, cursor: candidatePage.nextCursor! });
                setSelection(null);
              }}
            >
              {t('fiscalInbox.next')}
            </Button>
          ) : null}
          {invoice ? (
            <div className="mt-4 min-w-0 max-w-full overflow-x-auto">
              <table className="w-full min-w-[34rem] text-sm">
                <thead>
                  <tr className="border-line border-b text-left">
                    <th className="py-2">{t('fiscalInbox.compareTitle')}</th>
                    <th>{t('fiscalInbox.xmlValue')}</th>
                    <th>{t('fiscalInbox.manualValue')}</th>
                    <th>{t('fiscalInbox.reviewStatus')}</th>
                  </tr>
                </thead>
                <tbody>
                  {pairs.map((pair) => (
                    <tr key={pair.label} className="border-line border-b">
                      <th className="py-2 text-left font-medium">{pair.label}</th>
                      <td className="break-all">{pair.xml}</td>
                      <td className="break-all">{pair.manual}</td>
                      <td>
                        <Badge tone={pair.equal ? 'success' : 'danger'}>
                          {t(pair.equal ? 'fiscalInbox.matches' : 'fiscalInbox.differs')}
                        </Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}
          {localError ? (
            <p role="alert" className="text-danger mt-2 text-sm">
              {localError}
            </p>
          ) : null}
          {stale ? (
            <div role="alert" className="mt-3 grid gap-2">
              <p>{t('fiscalInbox.conflict')}</p>
              <Button variant="secondary" onClick={() => void reload()}>
                {t('fiscalInbox.reload')}
              </Button>
            </div>
          ) : null}
          {accessLost ? (
            <p role="alert" className="mt-2 text-sm">
              {t('fiscalInbox.permissionLost')}
            </p>
          ) : null}
          {problem && !stale && !accessLost ? <ProblemAlert problem={problem} /> : null}
          <div className="mt-4 flex flex-wrap gap-2">
            {!item.invoiceId && canAssociate ? (
              <Button
                onClick={() => void link()}
                disabled={
                  !matching || stale || associated.link.isPending || associated.unlink.isPending
                }
              >
                {t('fiscalInbox.link')}
              </Button>
            ) : null}
            {item.invoiceId && canAssociate ? (
              <Button
                variant="secondary"
                onClick={() => void unlink()}
                disabled={
                  !invoice ||
                  candidates.isError ||
                  invoice.id !== item.invoiceId ||
                  invoice.status !== 'DRAFT' ||
                  stale ||
                  associated.unlink.isPending ||
                  associated.link.isPending
                }
              >
                {t('fiscalInbox.unlink')}
              </Button>
            ) : null}
          </div>
        </section>
      ) : (
        <p className="text-fg-muted text-sm">{t('fiscalInbox.invoiceReadRequired')}</p>
      )}
      <section className="border-line bg-surface-raised rounded-xl border p-4 sm:p-5">
        <h2 className="text-lg font-semibold">{t('fiscalInbox.history')}</h2>
        {detail.data?.data.history.length ? (
          <ol className="mt-3 grid gap-3">
            {detail.data.data.history.map((event) => (
              <li key={event.id} className="border-line border-b pb-2 text-sm">
                <span className="font-medium">
                  {t(
                    event.action === 'LINK'
                      ? 'fiscalInbox.historyLink'
                      : event.action === 'REPLACE'
                        ? 'fiscalInbox.historyReplace'
                        : 'fiscalInbox.historyUnlink',
                  )}
                </span>
                <span className="text-fg-muted ml-2">{formatDateTime(event.occurredAt)}</span>
                {event.invoiceId ? (
                  <span className="block break-all">{event.invoiceId}</span>
                ) : null}
              </li>
            ))}
          </ol>
        ) : (
          <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.historyEmpty')}</p>
        )}
      </section>
    </div>
  );
}

function Field({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-fg-muted">{label}</dt>
      <dd className="font-medium break-all">{value}</dd>
    </div>
  );
}
