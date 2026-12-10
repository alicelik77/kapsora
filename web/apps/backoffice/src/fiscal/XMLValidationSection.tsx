import { randomId, type FiscalXMLValidationView } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, ProblemAlert, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

export function XMLValidationSection({
  inboxId,
  rawSha256,
}: {
  inboxId: string;
  rawSha256: string;
}) {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canRead = usePermission('fiscal.edocument.read');
  const canImport = usePermission('fiscal.edocument.import');
  const canReadDocument = usePermission('document.read');
  const canCheck = canRead && canImport && canReadDocument;
  const client = useQueryClient();
  const queryKey = ['fiscal-xml-validation', tenantId, context, inboxId, rawSha256];
  const read = useQuery({
    queryKey,
    queryFn: () => ops.fiscal.getXMLValidation(tenantId, inboxId),
    enabled: canRead,
    retry: false,
    staleTime: 0,
  });
  const [pending, setPending] = useState(false);
  const [commandError, setCommandError] = useState<unknown>(null);
  const pendingKey = useRef<string | null>(null);
  const accessLost = Boolean(commandError && [403, 404].includes(problemOf(commandError).status));
  const view: FiscalXMLValidationView | undefined =
    canRead && !read.isError && !accessLost ? read.data : undefined;
  const hashMismatch = Boolean(view?.evidence && view.evidence.rawSha256 !== rawSha256);
  const evidence = hashMismatch ? undefined : view?.evidence;
  const attempt = hashMismatch ? undefined : view?.attempt;

  async function check() {
    if (!canCheck || pending || read.isPending || read.isError || accessLost) return;
    const key = pendingKey.current ?? randomId();
    pendingKey.current = key;
    setPending(true);
    setCommandError(null);
    try {
      const result = await ops.fiscal.checkXMLValidation(tenantId, inboxId, key);
      pendingKey.current = null;
      client.setQueryData(queryKey, result);
    } catch (error) {
      setCommandError(error);
      if ([403, 404].includes(problemOf(error).status)) pendingKey.current = null;
    } finally {
      setPending(false);
    }
  }

  return (
    <section
      className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5"
      aria-labelledby="fiscal-xml-validation-title"
    >
      <h2 id="fiscal-xml-validation-title" className="text-lg font-semibold">
        {t('fiscalXML.title')}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">{t('fiscalXML.intro')}</p>
      {read.isPending ? (
        <p className="mt-3 flex items-center gap-2 text-sm">
          <Spinner />
          {t('fiscalXML.loading')}
        </p>
      ) : null}
      {read.isError ? (
        <div className="mt-3">
          <ProblemAlert
            problem={problemOf(read.error)}
            actions={
              <Button variant="secondary" size="sm" onClick={() => void read.refetch()}>
                {t('fiscalXML.retryRead')}
              </Button>
            }
          />
        </div>
      ) : null}
      {accessLost ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(commandError)} />
        </div>
      ) : null}
      {hashMismatch ? (
        <p role="alert" className="text-danger mt-3 text-sm">
          {t('fiscalXML.sourceChanged')}
        </p>
      ) : null}
      {!read.isPending && !read.isError && !accessLost && !hashMismatch && !evidence && !attempt ? (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalXML.notChecked')}</p>
      ) : null}
      {evidence ? (
        <div className="mt-3 grid gap-2 text-sm" data-testid="fiscal-xml-evidence">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium">{t('fiscalXML.structure')}</span>
            <Badge
              tone={
                evidence.xsd === 'PASS'
                  ? 'success'
                  : evidence.xsd === 'REJECT'
                    ? 'danger'
                    : 'warning'
              }
            >
              {t(`fiscalXML.xsd.${evidence.xsd}`)}
            </Badge>
          </div>
          <p>{t('fiscalXML.rulesUnavailable')}</p>
          <p>{t('fiscalXML.signatureNotChecked')}</p>
          <p className="text-fg-muted">
            {t('fiscalXML.checkedAt', { date: formatDateTime(evidence.checkedAt) })}
          </p>
          <details className="text-fg-muted">
            <summary className="cursor-pointer">{t('fiscalXML.technicalEvidence')}</summary>
            <dl className="mt-2 grid gap-1 break-all">
              <div>
                <dt className="inline font-medium">{t('fiscalXML.engine')}: </dt>
                <dd className="inline">{evidence.engineVersion}</dd>
              </div>
              <div>
                <dt className="inline font-medium">{t('fiscalXML.policy')}: </dt>
                <dd className="inline">{evidence.policyVersion}</dd>
              </div>
              <div>
                <dt className="inline font-medium">{t('fiscalXML.manifest')}: </dt>
                <dd className="inline">{evidence.schemaManifestSha256}</dd>
              </div>
              <div>
                <dt className="inline font-medium">{t('fiscalXML.archive')}: </dt>
                <dd className="inline">{evidence.schemaArchiveSha256}</dd>
              </div>
              <div>
                <dt className="inline font-medium">{t('fiscalXML.sourceHash')}: </dt>
                <dd className="inline">{evidence.rawSha256}</dd>
              </div>
            </dl>
          </details>
        </div>
      ) : null}
      {attempt ? (
        <p role="status" className="text-fg-muted mt-3 text-sm">
          {t(`fiscalXML.attempt.${attempt.outcome}`)}
        </p>
      ) : null}
      {commandError && !accessLost ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(commandError)} />
        </div>
      ) : null}
      {canCheck ? (
        <Button
          className="mt-3"
          size="sm"
          variant="secondary"
          disabled={pending || read.isPending || read.isError || Boolean(accessLost)}
          onClick={() => void check()}
        >
          {pending
            ? t('fiscalXML.checking')
            : commandError
              ? t('fiscalXML.retryCheck')
              : t('fiscalXML.check')}
        </Button>
      ) : (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalXML.permissionRequired')}</p>
      )}
    </section>
  );
}
