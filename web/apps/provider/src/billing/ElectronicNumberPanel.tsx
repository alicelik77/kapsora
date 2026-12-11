import { ApiError, type InvoiceStatus } from '@kapsora/api-client';
import { usePermission, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { Button, Card, Input, ProblemAlert } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';

import { problemOf } from '../problems';
import { useOps } from '../services';
import { saveSummary } from './printSummary';

/**
 * The statuses in which the server records an electronic number; past them it answers
 * ELECTRONIC_NUMBER_LOCKED, so the field and its button are absent rather than offered.
 */
const NUMBER_EDITABLE: ReadonlySet<InvoiceStatus> = new Set<InvoiceStatus>([
  'DRAFT',
  'SUBMITTED',
  'IN_BATCH',
  'RETURNED',
  'APPROVED',
  'PARTIALLY_APPROVED',
]);

export function ElectronicNumberPanel({
  status,
  invoiceId,
  invoiceEtag,
  reference,
}: {
  status?: InvoiceStatus;
  invoiceId: string;
  invoiceEtag: string;
  reference: string;
}) {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const ops = useOps();
  const qc = useQueryClient();
  const canManage =
    usePermission('invoice.manage') && (status === undefined || NUMBER_EDITABLE.has(status));
  const [number, setNumber] = useState('');
  const [saving, setSaving] = useState(false);
  const [printing, setPrinting] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  // Most invoices have no electronic number yet, and the server says so with 404. That is an
  // answer, not a failure: it settles as `null` here, so the query is not in error, nothing
  // retries it and nothing reports it. (The browser's own network log still lists the 404;
  // the invoice carries no field that would let the page skip the read.)
  const query = useQuery({
    queryKey: ['provider', tenantId, 'billing', 'electronic-number', invoiceId],
    queryFn: async () => {
      try {
        return await ops.billing.getElectronicNumber(tenantId, invoiceId);
      } catch (error) {
        if (error instanceof ApiError && error.problem.status === 404) return null;
        throw error;
      }
    },
    retry: false,
  });
  const missing = query.isSuccess && query.data === null;
  async function save() {
    if (saving || !number.trim() || !canManage) return;
    setSaving(true);
    setIssue(null);
    try {
      await ops.billing.setElectronicNumber(tenantId, invoiceId, invoiceEtag, number.trim());
      setNumber('');
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['provider', tenantId, 'billing', 'invoice', invoiceId] }),
        query.refetch(),
      ]);
    } catch (error) {
      setIssue(error);
    } finally {
      setSaving(false);
    }
  }
  async function print() {
    if (printing) return;
    setPrinting(true);
    setIssue(null);
    try {
      saveSummary(
        await ops.billing.invoiceSummaryPDF(tenantId, invoiceId),
        `fatura-ozeti-${reference}.pdf`,
      );
    } catch (error) {
      setIssue(error);
    } finally {
      setPrinting(false);
    }
  }
  return (
    <Card>
      <h2 className="text-base font-semibold">{t('billing.einvoice.title')}</h2>
      <p className="text-fg-muted mt-1 text-sm">{t('billing.einvoice.independent')}</p>
      {query.data ? (
        <p className="mt-2 text-sm">
          {t('billing.einvoice.number')}: <strong>{query.data.number}</strong>
        </p>
      ) : null}
      {query.error && !missing ? (
        <ProblemAlert problem={problemOf(query.error)} className="mt-2" />
      ) : null}
      {missing ? <p className="text-fg-muted mt-2 text-sm">{t('billing.einvoice.none')}</p> : null}
      {canManage ? (
        <div className="mt-3 flex flex-wrap items-end gap-2">
          <label className="grid gap-1 text-sm">
            {t('billing.einvoice.number')}
            <Input value={number} onChange={(e) => setNumber(e.target.value)} maxLength={64} />
          </label>
          <Button
            size="sm"
            onClick={() => void save()}
            disabled={!number.trim() || saving}
            loading={saving}
          >
            {t('common.save')}
          </Button>
        </div>
      ) : null}
      <Button
        className="mt-3"
        size="sm"
        variant="secondary"
        onClick={() => void print()}
        loading={printing}
        disabled={printing}
      >
        {t('billing.einvoice.printInvoiceSummary')}
      </Button>
      <ProblemAlert problem={issue ? problemOf(issue) : null} className="mt-2" />
    </Card>
  );
}
