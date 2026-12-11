import { formatDate, formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, Card, ProblemAlert, useMinWidth, useToast } from '@kapsora/ui';
import { Link, useParams } from '@tanstack/react-router';

import { Loading } from '../lodging/Loading';
import { Receipt, type ReceiptLine } from '../lodging/Receipt';
import { money } from '../lodging/words';
import { problemOf } from '../problems';
import {
  useDocument,
  useReimbursement,
  useServiceDefinitions,
  useSubmitReimbursement,
} from './queries';
import { receiptReadyForSubmission, reimbursementTone } from './words';

/**
 * One reimbursement as a receipt: what was asked, what was agreed, the account's last four
 * characters, and what happened when. A draft carries the one action, Gönder, which the
 * server accepts only once the receipt scanned clean.
 */
export function ReimbursementPage() {
  const { reimbursementId } = useParams({ from: '/app/reimbursements/$reimbursementId' });
  const { t } = useTranslation();
  const toast = useToast();
  const wide = useMinWidth(1024);
  const reimbursement = useReimbursement(reimbursementId);
  const submit = useSubmitReimbursement(reimbursementId);
  const definitions = useServiceDefinitions();
  const record = reimbursement.data?.data ?? null;
  const etag = reimbursement.data?.etag ?? '';
  const receipt = useDocument(
    record?.status === 'DRAFT' ? (record.receiptDocumentId ?? null) : null,
  );

  if (reimbursement.isPending) {
    return (
      <div className="p-4">
        <Loading />
      </div>
    );
  }
  if (reimbursement.isError) {
    return (
      <div className="grid justify-items-start gap-2 p-4">
        <ProblemAlert problem={problemOf(reimbursement.error)} />
        <Button variant="secondary" onClick={() => void reimbursement.refetch()}>
          {t('billing.member.retryDetail')}
        </Button>
      </div>
    );
  }
  if (!record) return null;

  const scan = receipt.data?.data.scanStatus ?? null;
  const receiptVerified = receiptReadyForSubmission({
    documentId: record.receiptDocumentId,
    scanStatus: scan,
    isSuccess: receipt.isSuccess,
    isFetching: receipt.isFetching,
  });
  // The record names its service and provider; the catalogue read is only for a record without.
  const service =
    record.serviceName ??
    definitions.data?.items.find((d) => d.id === record.serviceDefinitionId)?.name;
  const lines: ReceiptLine[] = [
    { label: t('billing.member.service'), value: service ?? '…' },
    { label: t('billing.member.serviceDate'), value: formatDate(record.serviceDate) },
    ...(record.providerName
      ? [{ label: t('billing.member.provider'), value: record.providerName }]
      : []),
    {
      label: t('billing.member.requested'),
      value: money(record.requestedAmount, record.currencyCode),
      mono: true,
    },
    {
      label: t('billing.member.iban'),
      value: t('billing.member.ibanMasked', { tail: record.bankAccountMasked }),
      mono: true,
    },
  ];
  if (record.decisionReasonCode) {
    lines.push({
      label: t('billing.member.reason'),
      value: t(`billing.member.decisionReasons.${record.decisionReasonCode}`, {
        defaultValue: record.decisionReasonCode,
      }),
    });
  }
  const total =
    record.approvedAmount != null
      ? {
          label: t('billing.member.approved'),
          amount: money(record.approvedAmount, record.currencyCode),
        }
      : undefined;

  const receiptCard = (
    <Receipt
      title={record.reference}
      lines={lines}
      total={total}
      action={
        record.status === 'DRAFT' ? (
          <div className="grid gap-2">
            {receipt.isError ? (
              <div className="grid justify-items-start gap-2">
                <ProblemAlert problem={problemOf(receipt.error)} />
                <Button variant="secondary" onClick={() => void receipt.refetch()}>
                  {t('billing.member.retryReceipt')}
                </Button>
              </div>
            ) : !record.receiptDocumentId ||
              (!receipt.isPending && !receipt.isFetching && !scan) ? (
              <p className="text-fg-muted text-sm" role="status" data-testid="receipt-scan">
                {t('billing.member.receiptUnavailable')}
              </p>
            ) : receipt.isPending || receipt.isFetching ? (
              <p className="text-fg-muted text-sm" role="status" data-testid="receipt-scan">
                {t('billing.member.receiptChecking')}
              </p>
            ) : scan !== 'CLEAN' ? (
              <p className="text-fg-muted text-sm" role="status" data-testid="receipt-scan">
                {scan === 'PENDING' || scan === 'SCANNING'
                  ? t('billing.member.receiptScanning')
                  : t(`documents.scan.${scan}`)}
              </p>
            ) : null}
            <ProblemAlert problem={submit.isError ? problemOf(submit.error) : null} />
            <Button
              onClick={() => {
                if (!etag || !receiptVerified || reimbursement.isFetching || submit.isPending)
                  return;
                submit.mutate(etag, {
                  onSuccess: () =>
                    toast.notify({ tone: 'success', title: t('billing.member.submitted') }),
                  onError: () => void reimbursement.refetch(),
                });
              }}
              loading={submit.isPending}
              disabled={!etag || !receiptVerified || reimbursement.isFetching}
              data-testid="submit-reimbursement"
            >
              {t('billing.member.submit')}
            </Button>
          </div>
        ) : undefined
      }
    />
  );

  return (
    <div
      data-tour="reimbursement-detail"
      className={wide ? 'grid grid-cols-[1fr_22rem] items-start gap-6 p-6' : 'grid gap-4 p-4'}
    >
      <div className="grid gap-4">
        <Link
          to="/reimbursements"
          className="text-primary text-sm underline-offset-4 hover:underline"
        >
          ← {t('billing.member.title')}
        </Link>
        <div className="flex items-baseline justify-between gap-3">
          <h1 className="font-mono text-base font-semibold">{record.reference}</h1>
          <Badge tone={reimbursementTone(record.status)} data-testid="reimbursement-status">
            {t(`billing.reimbursementStatus.${record.status}`)}
          </Badge>
        </div>

        {record.duplicateOfReference ? (
          <p
            className="border-warning bg-warning-soft rounded-md border px-3 py-2 text-sm"
            role="status"
          >
            {t('billing.member.duplicateWarning', { reference: record.duplicateOfReference })}
          </p>
        ) : null}

        <Card>
          <h2 className="text-base font-semibold">{t('billing.member.nextStep')}</h2>
          <p className="text-fg-muted mt-1 text-sm">{t(`billing.member.next.${record.status}`)}</p>
        </Card>

        {!wide ? receiptCard : null}

        <Card>
          <h2 className="text-base font-semibold">{t('billing.member.sequence')}</h2>
          <ol className="mt-2 grid gap-1 text-sm" data-testid="reimbursement-sequence">
            <li className="flex flex-wrap justify-between gap-x-3 gap-y-1">
              <span>{t('billing.reimbursementStatus.DRAFT')}</span>
              <span className="text-fg-muted">{formatDateTime(record.createdAt)}</span>
            </li>
            {record.submittedAt ? (
              <li className="flex flex-wrap justify-between gap-x-3 gap-y-1">
                <span>{t('billing.reimbursementStatus.SUBMITTED')}</span>
                <span className="text-fg-muted">{formatDateTime(record.submittedAt)}</span>
              </li>
            ) : null}
            {record.decidedAt ? (
              <li className="flex flex-wrap justify-between gap-x-3 gap-y-1">
                <span>{t('billing.member.decided')}</span>
                <span className="text-fg-muted">{formatDateTime(record.decidedAt)}</span>
              </li>
            ) : null}
            {record.paidAt ? (
              <li className="flex flex-wrap justify-between gap-x-3 gap-y-1">
                <span>
                  {t('billing.member.paidTo')} ·{' '}
                  <span className="font-mono text-xs">{record.paymentReference}</span>
                </span>
                <span className="text-fg-muted">{formatDateTime(record.paidAt)}</span>
              </li>
            ) : null}
          </ol>
        </Card>
      </div>
      {wide ? receiptCard : null}
    </div>
  );
}
