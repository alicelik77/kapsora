import { usePermission, useStepUp, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import { Button, Card, Input, ProblemAlert, StepUpDialog } from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { useOps } from '../api';
import { problemOf } from '../problems';

export function ProvisionTemplatePolicyPanel({ programId }: { programId: string }) {
  const { t } = useTranslation();
  const tenantId = useTenantId();
  const ops = useOps();
  const stepUp = useStepUp();
  const canManageProgram = usePermission('program.manage');
  const canManageSettings = usePermission('platform.tenant_settings.manage');
  const canManage = canManageProgram && canManageSettings;
  const [effectiveFrom, setEffectiveFrom] = useState('');
  const [requiresDischarge, setRequiresDischarge] = useState(true);
  const [sourceRef, setSourceRef] = useState('');
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  const query = useQuery({
    queryKey: ['program', tenantId, programId, 'provision-template-policies'],
    queryFn: () => ops.benefit.listProvisionTemplatePolicies(tenantId, programId),
    enabled: canManage,
  });
  async function create() {
    if (busy || !effectiveFrom || !sourceRef.trim()) return;
    setBusy(true);
    setIssue(null);
    try {
      await stepUp.run(() =>
        ops.benefit.createProvisionTemplatePolicy(tenantId, programId, {
          effectiveFrom,
          requiresDischarge,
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
  async function activate(version: number, rowVersion: number) {
    if (busy) return;
    setBusy(true);
    setIssue(null);
    try {
      await stepUp.run(() =>
        ops.benefit.activateProvisionTemplatePolicy(
          tenantId,
          programId,
          version,
          `"${rowVersion}"`,
        ),
      );
      await query.refetch();
    } catch (error) {
      setIssue(error);
    } finally {
      setBusy(false);
    }
  }
  if (!canManage) return null;
  return (
    <Card>
      <h2 className="text-base font-semibold">{t('provision.template.title')}</h2>
      <p className="text-fg-muted mt-1 text-sm">{t('provision.template.default')}</p>
      <ProblemAlert problem={query.error ? problemOf(query.error) : null} className="mt-2" />
      <div className="mt-3 grid gap-2">
        {query.data?.items.map((row) => (
          <div key={row.id} className="flex flex-wrap items-center gap-3 border-b py-2 text-sm">
            <span>
              {t('provision.template.version')} {row.version}
            </span>
            <span>{formatDate(row.effectiveFrom)}</span>
            <span>
              {row.requiresDischarge
                ? t('provision.template.dischargeRequired')
                : t('provision.template.dischargeOptional')}
            </span>
            <span>{row.status}</span>
            <span>{row.sourceRef}</span>
            {row.status === 'DRAFT' ? (
              <Button
                size="sm"
                variant="secondary"
                disabled={busy}
                onClick={() => void activate(row.version, row.rowVersion)}
              >
                {t('provision.template.activate')}
              </Button>
            ) : null}
          </div>
        ))}
      </div>
      <div className="mt-4 grid max-w-lg gap-3">
        <label className="grid gap-1 text-sm">
          {t('provision.template.effectiveFrom')}
          <Input
            type="date"
            value={effectiveFrom}
            onChange={(e) => setEffectiveFrom(e.target.value)}
          />
        </label>
        <label className="grid gap-1 text-sm">
          {t('provision.template.sourceRef')}
          <Input value={sourceRef} onChange={(e) => setSourceRef(e.target.value)} maxLength={500} />
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={requiresDischarge}
            onChange={(e) => setRequiresDischarge(e.target.checked)}
          />
          {t('provision.template.requiresDischarge')}
        </label>
        <Button
          disabled={busy || !effectiveFrom || !sourceRef.trim()}
          loading={busy}
          onClick={() => void create()}
        >
          {t('provision.template.create')}
        </Button>
      </div>
      <ProblemAlert problem={issue ? problemOf(issue) : null} className="mt-2" />
      <StepUpDialog
        open={stepUp.required}
        action={t('provision.template.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </Card>
  );
}
