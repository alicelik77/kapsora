import { randomId, type FiscalSignatureVerificationView } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, ProblemAlert, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { RevocationVerificationSection } from './RevocationVerificationSection';

export function SignatureVerificationSection({
  inboxId,
  rawSha256,
  etag,
  onStale,
}: {
  inboxId: string;
  rawSha256: string;
  etag: string;
  onStale: () => void;
}) {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canRead = usePermission('fiscal.edocument.read');
  const canVerify = usePermission('fiscal.signature.verify');
  const canImport = usePermission('fiscal.edocument.import');
  const canUpload = usePermission('document.upload');
  const client = useQueryClient();
  const scope = `${tenantId}:${context}:${inboxId}:${rawSha256}:${etag}`;
  const liveScope = useRef(scope);
  liveScope.current = scope;
  const queryKey = ['fiscal-signature-verification', tenantId, context, inboxId, rawSha256];
  const read = useQuery({
    queryKey,
    queryFn: () => ops.fiscal.getSignatureVerification(tenantId, inboxId),
    enabled: canRead,
    retry: false,
    staleTime: 0,
  });
  const capability = useQuery({
    queryKey: ['fiscal-signature-capability', tenantId, context],
    queryFn: () => ops.fiscal.signatureCapability(tenantId),
    enabled: canRead && canVerify,
    retry: false,
  });
  const [busyScope, setBusyScope] = useState<string | null>(null);
  const [downloadScope, setDownloadScope] = useState<string | null>(null);
  const [commandError, setCommandError] = useState<{ scope: string; error: unknown } | null>(null);
  const [staleScope, setStaleScope] = useState<string | null>(null);
  const requestKey = useRef<string | null>(null);
  const activeError = commandError?.scope === scope ? commandError.error : null;
  const accessLost = Boolean(activeError && [403, 404].includes(problemOf(activeError).status));
  const view: FiscalSignatureVerificationView | undefined =
    canRead && !read.isError && !accessLost ? read.data : undefined;
  const sourceChanged = Boolean(view?.evidence && view.evidence.rawSha256 !== rawSha256);
  const evidence = sourceChanged ? undefined : view?.evidence;
  const attempt = sourceChanged ? undefined : view?.attempt;
  const canCheck = canRead && canVerify && capability.data?.enabled === true;
  const pending = busyScope === scope;
  const downloading = downloadScope === scope;
  const stale = staleScope === scope;

  async function check() {
    if (
      !canCheck ||
      pending ||
      stale ||
      read.isPending ||
      read.isError ||
      accessLost ||
      sourceChanged
    )
      return;
    const key = requestKey.current ?? randomId();
    requestKey.current = key;
    setBusyScope(scope);
    setCommandError(null);
    try {
      const result = await ops.fiscal.checkSignatureVerification(tenantId, inboxId, etag, key);
      if (liveScope.current !== scope) return;
      requestKey.current = null;
      if (result.evidence && result.evidence.rawSha256 !== rawSha256) {
        setStaleScope(scope);
        onStale();
      } else {
        client.setQueryData(queryKey, result);
      }
    } catch (error) {
      if (liveScope.current !== scope) return;
      const status = problemOf(error).status;
      setCommandError({ scope, error });
      if (status && status !== 0) requestKey.current = null;
      if (status === 412) {
        setStaleScope(scope);
        onStale();
      }
    } finally {
      setBusyScope((current) => (current === scope ? null : current));
    }
  }

  async function downloadFixture() {
    if (!canCheck || !canImport || !canUpload || downloading) return;
    setDownloadScope(scope);
    setCommandError(null);
    try {
      const xml = await ops.fiscal.signedFixture(tenantId);
      if (liveScope.current !== scope) return;
      const url = URL.createObjectURL(new Blob([xml], { type: 'application/xml' }));
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = 'signed-invoice-v1.xml';
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
    } catch (error) {
      if (liveScope.current === scope) setCommandError({ scope, error });
    } finally {
      setDownloadScope((current) => (current === scope ? null : current));
    }
  }

  return (
    <section
      className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5"
      aria-labelledby="fiscal-signature-title"
    >
      <h2 id="fiscal-signature-title" className="text-lg font-semibold">
        {t('fiscalSignature.title')}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">{t('fiscalSignature.intro')}</p>
      <p className="text-fg-muted mt-1 text-sm">{t('fiscalSignature.syntheticNotice')}</p>
      {capability.data?.enabled ? (
        <p className="text-fg-muted mt-1 text-sm">
          {t('fiscalSignature.evaluationAt')}:{' '}
          {formatDateTime(capability.data.policy.evaluationTime)}
        </p>
      ) : null}
      {read.isPending ? (
        <p className="mt-3 flex items-center gap-2 text-sm">
          <Spinner />
          {t('fiscalSignature.loading')}
        </p>
      ) : null}
      {read.isError ? (
        <div className="mt-3">
          <ProblemAlert
            problem={problemOf(read.error)}
            actions={
              <Button variant="secondary" size="sm" onClick={() => void read.refetch()}>
                {t('fiscalSignature.retryRead')}
              </Button>
            }
          />
        </div>
      ) : null}
      {capability.isError ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(capability.error)} />
        </div>
      ) : null}
      {capability.data && !capability.data.enabled ? (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalSignature.unavailable')}</p>
      ) : null}
      {accessLost ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(activeError)} />
        </div>
      ) : null}
      {sourceChanged || stale ? (
        <p role="alert" className="text-danger mt-3 text-sm">
          {t('fiscalSignature.sourceChanged')}
        </p>
      ) : null}
      {!read.isPending &&
      !read.isError &&
      !accessLost &&
      !sourceChanged &&
      !evidence &&
      !attempt ? (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalSignature.notChecked')}</p>
      ) : null}
      {evidence ? (
        <div className="mt-3 grid gap-2 text-sm" data-testid="fiscal-signature-evidence">
          <Result
            label={t('fiscalSignature.integrityLabel')}
            value={evidence.integrity}
            prefix="integrity"
          />
          <Result
            label={t('fiscalSignature.signerLabel')}
            value={evidence.signer}
            prefix="signer"
          />
          <Result
            label={t('fiscalSignature.revocationLabel')}
            value={evidence.revocation}
            prefix="revocation"
          />
          <p className="text-fg-muted">
            {t('fiscalSignature.checkedAt', { date: formatDateTime(evidence.checkedAt) })}
          </p>
          <details className="text-fg-muted">
            <summary className="cursor-pointer">{t('fiscalSignature.technicalEvidence')}</summary>
            <dl className="mt-2 grid gap-1 break-all">
              <Field label={t('fiscalSignature.sourceHash')} value={evidence.rawSha256} />
              <Field
                label={t('fiscalSignature.fixture')}
                value={`${evidence.fixtureKey} · ${evidence.fixtureSha256}`}
              />
              <Field
                label={t('fiscalSignature.policy')}
                value={`${evidence.policyVersion} · ${evidence.policySha256}`}
              />
              <Field
                label={t('fiscalSignature.evaluationAt')}
                value={formatDateTime(evidence.evaluationAt)}
              />
              <Field label={t('fiscalSignature.engine')} value={evidence.engineVersion} />
              <Field label={t('fiscalSignature.rootHash')} value={evidence.rootSha256} />
              <Field
                label={t('fiscalSignature.allowedSignerHash')}
                value={evidence.allowedSignerSha256}
              />
              {evidence.signerSha256 ? (
                <Field label={t('fiscalSignature.signerHash')} value={evidence.signerSha256} />
              ) : null}
              {evidence.coveredElement ? (
                <Field
                  label={t('fiscalSignature.coveredElement')}
                  value={evidence.coveredElement}
                />
              ) : null}
            </dl>
          </details>
        </div>
      ) : null}
      {attempt ? (
        <p role="status" className="text-fg-muted mt-3 text-sm">
          {t(`fiscalSignature.attempt.${attempt.outcome}`)}
        </p>
      ) : null}
      {activeError && !accessLost ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(activeError)} />
        </div>
      ) : null}
      {canCheck ? (
        <Button
          className="mt-3"
          size="sm"
          variant="secondary"
          disabled={pending || read.isPending || read.isError || stale || sourceChanged}
          onClick={() => void check()}
        >
          {pending
            ? t('fiscalSignature.checking')
            : activeError
              ? t('fiscalSignature.retryCheck')
              : t('fiscalSignature.check')}
        </Button>
      ) : canRead && !canVerify ? (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalSignature.permissionRequired')}</p>
      ) : null}
      {canCheck && canImport && canUpload ? (
        <div className="mt-3 flex flex-wrap items-center gap-2 text-sm">
          <Button
            size="sm"
            variant="secondary"
            disabled={downloading}
            onClick={() => void downloadFixture()}
          >
            {downloading ? t('fiscalSignature.downloading') : t('fiscalSignature.downloadFixture')}
          </Button>
          <span className="text-fg-muted">
            {t('fiscalSignature.fixtureGuidance')}{' '}
            <Link to="/fiscal/inbox" className="text-link underline">
              {t('fiscalSignature.openInbox')}
            </Link>
          </span>
        </div>
      ) : null}
      {capability.data?.revocation?.enabled || evidence?.fixtureKey === 'signed-invoice-v2' ? (
        <RevocationVerificationSection
          inboxId={inboxId}
          rawSha256={rawSha256}
          etag={etag}
          signature={evidence}
          capability={capability.data}
          onStale={onStale}
        />
      ) : null}
    </section>
  );

  function Result({ label, value, prefix }: { label: string; value: string; prefix: string }) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{label}</span>
        <Badge tone={value === 'PASS' ? 'success' : value === 'REJECT' ? 'danger' : 'warning'}>
          {t(`fiscalSignature.${prefix}.${value}`)}
        </Badge>
      </div>
    );
  }
}

function Field({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="inline font-medium">{label}: </dt>
      <dd className="inline">{value}</dd>
    </div>
  );
}
