import {
  randomId,
  type FiscalRevocationEvidence,
  type FiscalRevocationEvidenceView,
  type FiscalSignatureEvidence,
  type FiscalSignatureCapability,
} from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, ProblemAlert, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

const maxCRLBytes = 700 << 10;

export function sameInstant(left: string, right: string): boolean {
  const a = Date.parse(left);
  const b = Date.parse(right);
  return Number.isFinite(a) && Number.isFinite(b) && a === b;
}

export function matchesReadableSignature(
  signature: FiscalSignatureEvidence | undefined,
  rawSha256: string,
): boolean {
  return Boolean(
    signature &&
    signature.rawSha256 === rawSha256 &&
    signature.integrity === 'PASS' &&
    signature.signer === 'PASS' &&
    signature.fixtureKey === 'signed-invoice-v2',
  );
}

export function matchesCurrentSignature(
  signature: FiscalSignatureEvidence | undefined,
  rawSha256: string,
  capability: FiscalSignatureCapability | undefined,
): boolean {
  const revocation = capability?.revocation;
  return Boolean(
    revocation?.enabled &&
    signature &&
    signature.rawSha256 === rawSha256 &&
    signature.integrity === 'PASS' &&
    signature.signer === 'PASS' &&
    signature.fixtureKey === 'signed-invoice-v2' &&
    signature.fixtureSha256 === revocation.fixtureSha256 &&
    sameInstant(signature.evaluationAt, revocation.evaluationTime) &&
    signature.policySha256 === revocation.policy.policySha256,
  );
}

export function currentRevocationHistory(
  evidence: FiscalRevocationEvidence[],
  signature: FiscalSignatureEvidence | undefined,
  rawSha256: string,
): FiscalRevocationEvidence[] {
  if (!signature) return [];
  return evidence.filter(
    (item) =>
      item.rawSha256 === rawSha256 &&
      item.policySha256 === signature.policySha256 &&
      item.signatureEvidenceId === signature.id &&
      sameInstant(item.evaluationAt, signature.evaluationAt),
  );
}

export function RevocationVerificationSection({
  inboxId,
  rawSha256,
  etag,
  signature,
  capability,
  onStale,
}: {
  inboxId: string;
  rawSha256: string;
  etag: string;
  signature: FiscalSignatureEvidence | undefined;
  capability: FiscalSignatureCapability | undefined;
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
  const revocation = capability?.revocation;
  const signatureReadable = matchesReadableSignature(signature, rawSha256);
  const signatureCurrent = matchesCurrentSignature(signature, rawSha256, capability);
  const scope = `${tenantId}:${context}:${inboxId}:${rawSha256}:${etag}:${signature?.id ?? ''}:${signature?.policySha256 ?? ''}`;
  const liveScope = useRef<string | null>(null);
  useLayoutEffect(() => {
    liveScope.current = scope;
    return () => {
      liveScope.current = null;
    };
  }, [scope]);
  const readKey = [
    'fiscal-revocation-verification',
    tenantId,
    context,
    inboxId,
    rawSha256,
    etag,
    signature?.id,
  ];
  const read = useQuery({
    queryKey: readKey,
    queryFn: () => ops.fiscal.getRevocationVerification(tenantId, inboxId),
    enabled: canRead && signatureReadable,
    retry: false,
    staleTime: 0,
  });
  const [fileState, setFileState] = useState<{
    scope: string;
    name: string;
    base64: string;
  } | null>(null);
  const [fileError, setFileError] = useState<{ scope: string; message: string } | null>(null);
  const [busyScope, setBusyScope] = useState<string | null>(null);
  const [downloadScope, setDownloadScope] = useState<string | null>(null);
  const [moreScope, setMoreScope] = useState<string | null>(null);
  const [commandError, setCommandError] = useState<{ scope: string; error: unknown } | null>(null);
  const [staleScope, setStaleScope] = useState<string | null>(null);
  const inFlight = useRef(false);
  const fileEpoch = useRef(0);
  const requestKey = useRef<string | null>(null);
  const activeError = commandError?.scope === scope ? commandError.error : null;
  const accessLost = Boolean(activeError && [403, 404].includes(problemOf(activeError).status));
  const currentFile = fileState?.scope === scope ? fileState : null;
  const currentFileError = fileError?.scope === scope ? fileError.message : null;
  const stale = staleScope === scope;
  const canCheck = canRead && canVerify && signatureCurrent && revocation?.enabled === true;
  const canDownload =
    canRead && canVerify && canImport && canUpload && revocation?.enabled === true;
  const history: FiscalRevocationEvidence[] =
    canRead && signatureReadable && !read.isError && !accessLost && signature
      ? currentRevocationHistory(read.data?.evidence ?? [], signature, rawSha256)
      : [];

  async function chooseFile(file?: File) {
    const epoch = ++fileEpoch.current;
    requestKey.current = null;
    setFileState(null);
    setFileError(null);
    setCommandError(null);
    if (!file) return;
    if (file.size === 0 || file.size > maxCRLBytes) {
      setFileError({ scope, message: t('fiscalRevocation.fileLimit') });
      return;
    }
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (epoch !== fileEpoch.current || liveScope.current !== scope) return;
      if (bytes.length === 0 || bytes.length > maxCRLBytes) {
        setFileError({ scope, message: t('fiscalRevocation.fileLimit') });
        return;
      }
      let binary = '';
      for (let i = 0; i < bytes.length; i += 8192) {
        binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
      }
      setFileState({ scope, name: file.name, base64: btoa(binary) });
    } catch {
      if (epoch === fileEpoch.current && liveScope.current === scope)
        setFileError({ scope, message: t('fiscalRevocation.fileReadFailed') });
    }
  }

  async function check() {
    if (
      !canCheck ||
      !signature ||
      !currentFile ||
      inFlight.current ||
      stale ||
      read.isPending ||
      read.isError ||
      accessLost
    )
      return;
    inFlight.current = true;
    const epoch = fileEpoch.current;
    const key = requestKey.current ?? randomId();
    requestKey.current = key;
    setBusyScope(scope);
    setCommandError(null);
    try {
      const result = await ops.fiscal.checkRevocationVerification(
        tenantId,
        inboxId,
        etag,
        key,
        signature.id,
        currentFile.base64,
      );
      if (liveScope.current !== scope || fileEpoch.current !== epoch) return;
      if (
        result.evidence.rawSha256 !== rawSha256 ||
        result.evidence.policySha256 !== signature.policySha256 ||
        result.evidence.signatureEvidenceId !== signature.id ||
        !sameInstant(result.evidence.evaluationAt, signature.evaluationAt)
      ) {
        setStaleScope(scope);
        onStale();
        return;
      }
      requestKey.current = null;
      client.setQueryData(readKey, (old: FiscalRevocationEvidenceView | undefined) => ({
        evidence: [
          result.evidence,
          ...(old?.evidence ?? []).filter((item) => item.id !== result.evidence.id),
        ],
        nextCursor: old?.nextCursor,
      }));
    } catch (error) {
      if (liveScope.current !== scope || fileEpoch.current !== epoch) return;
      const status = problemOf(error).status;
      setCommandError({ scope, error });
      if (status && status !== 0) requestKey.current = null;
      if (status === 412) {
        setStaleScope(scope);
        onStale();
      }
    } finally {
      inFlight.current = false;
      setBusyScope((current) => (current === scope ? null : current));
    }
  }

  async function loadMore() {
    const cursor = read.data?.nextCursor;
    if (!cursor || !signatureReadable || moreScope === scope || read.isError || accessLost) return;
    setMoreScope(scope);
    try {
      const next = await ops.fiscal.getRevocationVerification(tenantId, inboxId, cursor);
      if (liveScope.current !== scope) return;
      client.setQueryData(readKey, (old: FiscalRevocationEvidenceView | undefined) => ({
        evidence: [
          ...(old?.evidence ?? []),
          ...next.evidence.filter(
            (item) => !(old?.evidence ?? []).some((seen) => seen.id === item.id),
          ),
        ],
        nextCursor: next.nextCursor,
      }));
    } catch (error) {
      if (liveScope.current === scope) setCommandError({ scope, error });
    } finally {
      setMoreScope((current) => (current === scope ? null : current));
    }
  }

  async function download(kind: 'invoice' | 'good' | 'revoked') {
    if (!canDownload || downloadScope === scope) return;
    setDownloadScope(scope);
    setCommandError(null);
    try {
      const bytes =
        kind === 'invoice'
          ? await ops.fiscal.signedFixtureV2(tenantId)
          : kind === 'good'
            ? await ops.fiscal.goodCRLFixture(tenantId)
            : await ops.fiscal.revokedCRLFixture(tenantId);
      if (liveScope.current !== scope) return;
      const url = URL.createObjectURL(
        new Blob([bytes], {
          type: kind === 'invoice' ? 'application/xml' : 'application/pkix-crl',
        }),
      );
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = kind === 'invoice' ? 'signed-invoice-v2.xml' : `${kind}-crl-v2.der`;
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
      className="border-line mt-4 rounded-lg border p-3"
      aria-labelledby="fiscal-revocation-title"
    >
      <h3 id="fiscal-revocation-title" className="font-semibold">
        {t('fiscalRevocation.title')}
      </h3>
      <p className="text-fg-muted mt-1 text-sm">{t('fiscalRevocation.notice')}</p>
      {revocation?.enabled ? (
        <p className="text-fg-muted mt-1 text-sm">
          {t('fiscalRevocation.testTime', { date: formatDateTime(revocation.evaluationTime) })}
        </p>
      ) : null}
      {canVerify && !revocation?.enabled ? (
        <p className="text-fg-muted mt-2 text-sm">{t('fiscalRevocation.unavailable')}</p>
      ) : null}
      {revocation?.enabled && !signatureCurrent ? (
        <p className="text-fg-muted mt-2 text-sm">{t('fiscalRevocation.signatureRequired')}</p>
      ) : null}
      {read.isPending && signatureReadable ? (
        <p className="mt-2 flex items-center gap-2 text-sm">
          <Spinner />
          {t('fiscalRevocation.loading')}
        </p>
      ) : null}
      {read.isError && signatureReadable ? (
        <div className="mt-2">
          <ProblemAlert problem={problemOf(read.error)} />
        </div>
      ) : null}
      {stale ? (
        <p role="alert" className="text-danger mt-2 text-sm">
          {t('fiscalRevocation.sourceChanged')}
        </p>
      ) : null}
      {history.length ? (
        <div className="mt-3" data-testid="fiscal-revocation-history">
          <p className="text-sm font-medium">{t('fiscalRevocation.history')}</p>
          <ol className="mt-1 grid gap-2">
            {history.map((item) => (
              <li key={item.id} className="text-sm">
                <Badge
                  tone={item.outcome === 'GOOD' ? 'success' : 'danger'}
                  className="max-w-full whitespace-normal break-words"
                  style={{
                    display: 'inline-block',
                    maxWidth: '100%',
                    whiteSpace: 'normal',
                    overflowWrap: 'anywhere',
                    verticalAlign: 'top',
                  }}
                >
                  {t(`fiscalRevocation.outcome.${item.outcome}`)}
                </Badge>{' '}
                <span className="text-fg-muted">{formatDateTime(item.checkedAt)}</span>
                <details className="text-fg-muted mt-1">
                  <summary className="cursor-pointer">
                    {t('fiscalRevocation.technicalEvidence')}
                  </summary>
                  <dl className="mt-1 break-all">
                    <Field label={t('fiscalRevocation.crlHash')} value={item.crlSha256} />
                    <Field label={t('fiscalRevocation.issuerHash')} value={item.issuerSha256} />
                    <Field label={t('fiscalRevocation.leafHash')} value={item.leafSha256} />
                    <Field
                      label={t('fiscalRevocation.policy')}
                      value={`${item.policyVersion} · ${item.policySha256}`}
                    />
                    <Field
                      label={t('fiscalRevocation.validity')}
                      value={`${formatDateTime(item.thisUpdate)} — ${formatDateTime(item.nextUpdate)}`}
                    />
                    <Field label={t('fiscalRevocation.engine')} value={item.engineVersion} />
                  </dl>
                </details>
              </li>
            ))}
          </ol>
        </div>
      ) : null}
      {history.length && read.data?.nextCursor && !read.isError && !accessLost ? (
        <Button
          size="sm"
          variant="secondary"
          className="mt-2"
          disabled={moreScope === scope}
          onClick={() => void loadMore()}
        >
          {moreScope === scope ? t('fiscalRevocation.loading') : t('fiscalRevocation.loadMore')}
        </Button>
      ) : null}
      {canCheck ? (
        <div className="mt-3 grid gap-2 text-sm">
          <label className="font-medium" htmlFor="fiscal-crl-file">
            {t('fiscalRevocation.chooseFile')}
          </label>
          <input
            id="fiscal-crl-file"
            type="file"
            accept=".crl,.der,application/pkix-crl,application/octet-stream"
            disabled={busyScope === scope || stale}
            onChange={(event) => void chooseFile(event.currentTarget.files?.[0])}
          />
          {currentFile ? <span className="text-fg-muted">{currentFile.name}</span> : null}
          {currentFileError ? (
            <p role="alert" className="text-danger">
              {currentFileError}
            </p>
          ) : null}
          <Button
            size="sm"
            variant="secondary"
            disabled={
              !currentFile ||
              busyScope === scope ||
              stale ||
              read.isPending ||
              read.isError ||
              accessLost
            }
            onClick={() => void check()}
          >
            {busyScope === scope ? t('fiscalRevocation.checking') : t('fiscalRevocation.check')}
          </Button>
        </div>
      ) : canRead && !canVerify && signatureReadable ? (
        <p className="text-fg-muted mt-2 text-sm">{t('fiscalRevocation.permissionRequired')}</p>
      ) : null}
      {canDownload ? (
        <div className="mt-2 flex flex-wrap gap-2">
          <Button
            size="sm"
            variant="secondary"
            disabled={downloadScope === scope}
            onClick={() => void download('invoice')}
          >
            {t('fiscalRevocation.downloadInvoice')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={downloadScope === scope}
            onClick={() => void download('good')}
          >
            {t('fiscalRevocation.downloadGood')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={downloadScope === scope}
            onClick={() => void download('revoked')}
          >
            {t('fiscalRevocation.downloadRevoked')}
          </Button>
        </div>
      ) : null}
      {activeError ? (
        <div className="mt-2">
          <ProblemAlert problem={problemOf(activeError)} />
        </div>
      ) : null}
    </section>
  );
}

function Field({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="inline font-medium">{label}: </dt>
      <dd className="inline">{value}</dd>
    </div>
  );
}
