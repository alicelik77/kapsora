import { usePermission, useStepUp, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import { Button, Card, Input, ProblemAlert, StepUpDialog } from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { useOps } from '../api';
import { problemOf } from '../problems';

export function EInvoiceCapabilityPanel({ providerId }: { providerId: string }) {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const ops = useOps();
  const stepUp = useStepUp();
  const canManage = usePermission('provider.manage');
  const [effectiveFrom, setEffectiveFrom] = useState('');
  const [sourceRef, setSourceRef] = useState('');
  const [copyOnSubmit, setCopyOnSubmit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  const query = useQuery({
    queryKey: ['provider', tenantId, providerId, 'einvoice-capabilities'],
    queryFn: () => ops.billing.listEInvoiceCapabilities(tenantId, providerId),
  });
  async function create() {
    if (busy || !effectiveFrom || !sourceRef.trim()) return;
    setBusy(true);
    setIssue(null);
    try {
      await stepUp.run(() =>
        ops.billing.createEInvoiceCapability(tenantId, providerId, {
          effectiveFrom,
          copyOnSubmit,
          sourceRef: sourceRef.trim(),
        }),
      );
      setSourceRef('');
      await query.refetch();
    } catch (error) {
      setIssue(error);
    } finally {
      setBusy(false);
    }
  }
  async function activate(id: string, rowVersion: number) {
    if (busy) return;
    setBusy(true);
    setIssue(null);
    try {
      await stepUp.run(() =>
        ops.billing.activateEInvoiceCapability(tenantId, providerId, id, `"${rowVersion}"`),
      );
      await query.refetch();
    } catch (error) {
      setIssue(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <h2 className="text-base font-semibold">{t('billing.einvoice.capabilityTitle')}</h2>
      <ProblemAlert problem={query.error ? problemOf(query.error) : null} className="mt-2" />
      <div className="mt-3 grid gap-2">
        {query.data?.items.map((row) => (
          <div key={row.id} className="flex flex-wrap items-center gap-3 border-b py-2 text-sm">
            <span>
              {t('billing.einvoice.version')} {row.version}
            </span>
            <span>{formatDate(row.effectiveFrom)}</span>
            <span>
              {t('billing.einvoice.status')}: {row.status}
            </span>
            <span>{row.sourceRef}</span>
            {canManage && row.status === 'DRAFT' ? (
              <Button
                size="sm"
                variant="secondary"
                disabled={busy}
                onClick={() => void activate(row.id, row.rowVersion)}
              >
                {t('billing.einvoice.activateCapability')}
              </Button>
            ) : null}
          </div>
        ))}
      </div>
      {canManage ? (
        <div className="mt-4 grid max-w-lg gap-3">
          <label className="grid gap-1 text-sm">
            {t('billing.einvoice.effectiveFrom')}
            <Input
              type="date"
              value={effectiveFrom}
              onChange={(e) => setEffectiveFrom(e.target.value)}
            />
          </label>
          <label className="grid gap-1 text-sm">
            {t('billing.einvoice.sourceRef')}
            <Input
              value={sourceRef}
              onChange={(e) => setSourceRef(e.target.value)}
              maxLength={500}
            />
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={copyOnSubmit}
              onChange={(e) => setCopyOnSubmit(e.target.checked)}
            />
            {t('billing.einvoice.copyOnSubmit')}
          </label>
          <Button
            disabled={busy || !effectiveFrom || !sourceRef.trim()}
            loading={busy}
            onClick={() => void create()}
          >
            {t('billing.einvoice.createCapability')}
          </Button>
        </div>
      ) : null}
      <ProblemAlert problem={issue ? problemOf(issue) : null} className="mt-2" />
      <StepUpDialog
        open={stepUp.required}
        action={t('billing.einvoice.capabilityTitle')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </Card>
  );
}
