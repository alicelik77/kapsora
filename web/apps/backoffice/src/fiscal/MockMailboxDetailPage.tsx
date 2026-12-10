import { randomId, type Document, type FiscalMockRun } from '@kapsora/api-client';
import { usePermission, useSession, useSessionStore, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, PageHeader, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { MockMailboxClockSection } from './MockMailboxClockSection';

const MAX_XML_BYTES = 2 * 1024 * 1024;
type CommandKind = 'enable' | 'enroll' | 'poll' | 'retry';

export function MockMailboxDetailPage() {
  const { mailboxId } = useParams({ from: '/app/fiscal/mock-mailboxes/$mailboxId' });
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const sessionStore = useSessionStore();
  const client = useQueryClient();
  const canManage = usePermission('fiscal.mock.manage');
  const canImport = usePermission('fiscal.edocument.import');
  const canReadDocument = usePermission('document.read');
  const canUploadDocument = usePermission('document.upload');
  const canMutate = canManage && canImport;
  const baseScope = `${tenantId}:${context}:${mailboxId}`;
  const detail = useQuery({
    queryKey: ['fiscal-mock-detail', tenantId, context, mailboxId],
    queryFn: () => ops.fiscalMock.get(tenantId, mailboxId),
    enabled: canManage,
    retry: false,
  });
  const mailbox = !detail.isError ? detail.data?.data.mailbox : undefined;
  const versionScope = `${baseScope}:${mailbox?.rowVersion ?? ''}`;
  const [fixtureState, setFixtureState] = useState<{ scope: string; key: string } | null>(null);
  const fixtureKey = fixtureState?.scope === versionScope ? fixtureState.key : '';
  const [documentState, setDocumentState] = useState<{ scope: string; id: string } | null>(null);
  const documentId =
    documentState?.scope === `${versionScope}:${fixtureKey}` ? documentState.id : '';
  const [documentCursor, setDocumentCursor] = useState<{ scope: string; cursor: string } | null>(
    null,
  );
  const cursor = documentCursor?.scope === versionScope ? documentCursor.cursor : undefined;
  const [historyCursor, setHistoryCursor] = useState<{ scope: string; cursor: string } | null>(
    null,
  );
  const eventCursor = historyCursor?.scope === versionScope ? historyCursor.cursor : undefined;
  const [file, setFile] = useState<File | null>(null);
  const [uploadedState, setUploadedState] = useState<{
    scope: string;
    id: string;
    startedAt: number;
  } | null>(null);
  const uploadedId = uploadedState?.scope === versionScope ? uploadedState.id : '';
  const [busyScope, setBusyScope] = useState<string | null>(null);
  const [uploadBusyScope, setUploadBusyScope] = useState<string | null>(null);
  const [downloadBusyScope, setDownloadBusyScope] = useState<string | null>(null);
  const [commandErrorState, setCommandErrorState] = useState<{
    scope: string;
    error: unknown;
  } | null>(null);
  const [uploadErrorState, setUploadErrorState] = useState<{
    scope: string;
    error: unknown;
  } | null>(null);
  const busy = busyScope === baseScope;
  const uploadBusy = uploadBusyScope === baseScope;
  const downloadBusy = downloadBusyScope === baseScope;
  const commandError = commandErrorState?.scope === baseScope ? commandErrorState.error : null;
  const uploadError = uploadErrorState?.scope === baseScope ? uploadErrorState.error : null;
  const liveScope = useRef(baseScope);
  useEffect(() => {
    liveScope.current = baseScope;
  }, [baseScope]);
  const [conflictScope, setConflictScope] = useState<string | null>(null);
  const [lastRun, setLastRun] = useState<{ scope: string; run: FiscalMockRun } | null>(null);
  const [clock, setClock] = useState(Date.now);
  const commandKey = useRef<{ signature: string; key: string } | null>(null);
  const capability = useQuery({
    queryKey: ['fiscal-mock-capability', tenantId, context],
    queryFn: () => ops.fiscalMock.capability(tenantId),
    enabled: canManage,
    retry: false,
  });
  const fixtures = !capability.isError && capability.data?.enabled ? capability.data.fixtures : [];
  const fixture = fixtures.find((entry) => entry.key === fixtureKey);
  const documents = useQuery({
    queryKey: ['fiscal-mock-documents', tenantId, context, mailboxId, mailbox?.rowVersion, cursor],
    queryFn: () =>
      ops.documents.list(tenantId, {
        scanStatus: 'CLEAN',
        limit: 100,
        ...(cursor ? { cursor } : {}),
      }),
    enabled: Boolean(mailbox && canReadDocument && fixture),
    retry: false,
  });
  const uploaded = useQuery({
    queryKey: ['fiscal-mock-uploaded', tenantId, context, uploadedId],
    queryFn: () => ops.documents.get(tenantId, uploadedId),
    enabled: Boolean(uploadedId && canReadDocument),
    refetchInterval: (query) =>
      uploadedState?.scope === versionScope &&
      Date.now() - uploadedState.startedAt < 120_000 &&
      ['PENDING', 'SCANNING'].includes(query.state.data?.data.scanStatus ?? '')
        ? 2_000
        : false,
    retry: false,
  });
  const matchingDocuments = [
    ...(!documents.isError ? (documents.data?.items ?? []) : []),
    ...(!uploaded.isError && uploaded.data?.data ? [uploaded.data.data] : []),
  ].filter(
    (document, index, all) =>
      document.ownerOrganizationId === mailbox?.providerOrganizationId &&
      document.scanStatus === 'CLEAN' &&
      document.downloadable &&
      document.sha256 === fixture?.sha256 &&
      all.findIndex((other) => other.id === document.id) === index,
  );
  const selectedDocument = matchingDocuments.find((document) => document.id === documentId);
  const history = useQuery({
    queryKey: [
      'fiscal-mock-history',
      tenantId,
      context,
      mailboxId,
      mailbox?.rowVersion,
      eventCursor,
    ],
    queryFn: () =>
      ops.fiscalMock.history(tenantId, mailboxId, {
        limit: 25,
        ...(eventCursor ? { cursor: eventCursor } : {}),
      }),
    enabled: Boolean(mailbox && canManage),
    retry: false,
  });
  const readLoss = [
    history.isError ? history.error : null,
    capability.isError ? capability.error : null,
  ].find((error) => error && [403, 404].includes(problemOf(error).status));
  const accessLost = Boolean(readLoss || [403, 404].includes(problemOf(commandError).status));
  const stale =
    conflictScope === versionScope || [409, 412].includes(problemOf(commandError).status);
  const run = lastRun?.scope === baseScope ? lastRun.run : undefined;
  const entries = detail.isError || accessLost ? [] : (detail.data?.data.entries ?? []);
  const retryPending = entries.some((entry) => entry.outcome === 'RETRY_PENDING');
  const latestRunEvent = !history.isError
    ? history.data?.items.find((event) =>
        ['RUN_FAIL', 'LEASE_RECOVER', 'RUN_COMPLETE'].includes(event.action),
      )
    : undefined;
  const recentFailure =
    latestRunEvent?.action === 'RUN_FAIL' || latestRunEvent?.action === 'LEASE_RECOVER';
  const canRetry =
    retryPending ||
    recentFailure ||
    run?.status === 'FAILED' ||
    run?.status === 'INTERRUPTED' ||
    [503, 429].includes(problemOf(commandError).status);
  const nextRetry = entries
    .filter((entry) => entry.outcome === 'RETRY_PENDING' && entry.nextEligibleAt)
    .map((entry) => entry.nextEligibleAt!)
    .sort()[0];
  const backoff = Boolean(nextRetry && new Date(nextRetry).getTime() > clock);
  const activeRun = detail.isError ? undefined : detail.data?.data.activeRun;
  useEffect(() => {
    if (!nextRetry) return;
    const delay = Math.max(0, new Date(nextRetry).getTime() - Date.now());
    const timer = window.setTimeout(
      () => setClock(Date.now()),
      Math.min(delay + 50, 2_147_483_647),
    );
    return () => window.clearTimeout(timer);
  }, [nextRetry]);

  async function refresh() {
    setConflictScope(null);
    setCommandErrorState(null);
    setFixtureState(null);
    setDocumentState(null);
    setDocumentCursor(null);
    setHistoryCursor(null);
    commandKey.current = null;
    await Promise.all([detail.refetch(), capability.refetch()]);
  }
  async function command(kind: CommandKind) {
    if (!mailbox || !detail.data?.etag || !canMutate || busy || stale || accessLost) return;
    if (
      kind === 'enroll' &&
      (!fixture || !selectedDocument || documents.isError || uploaded.isError)
    )
      return;
    const signature = `${baseScope}:${mailbox.rowVersion}:${kind}:${kind === 'enroll' ? `${fixtureKey}:${documentId}` : ''}`;
    const key = commandKey.current?.signature === signature ? commandKey.current.key : randomId();
    commandKey.current = { signature, key };
    setBusyScope(baseScope);
    setCommandErrorState(null);
    try {
      if (kind === 'enable')
        await ops.fiscalMock.setEnabled(tenantId, mailboxId, detail.data.etag, !mailbox.enabled);
      if (kind === 'enroll')
        await ops.fiscalMock.enroll(
          tenantId,
          mailboxId,
          detail.data.etag,
          fixtureKey,
          documentId,
          key,
        );
      if (kind === 'poll' || kind === 'retry') {
        const result = await ops.fiscalMock[kind](tenantId, mailboxId, detail.data.etag, 10, key);
        setLastRun({ scope: baseScope, run: result });
      }
      if (liveScope.current !== baseScope) return;
      commandKey.current = null;
      setFixtureState(null);
      setDocumentState(null);
      await Promise.all([
        client.invalidateQueries({ queryKey: ['fiscal-mock-detail', tenantId] }),
        client.invalidateQueries({ queryKey: ['fiscal-mock-history', tenantId] }),
        client.invalidateQueries({ queryKey: ['fiscal-mock-list', tenantId] }),
      ]);
    } catch (error) {
      if (liveScope.current !== baseScope) return;
      setCommandErrorState({ scope: baseScope, error });
      const status = problemOf(error).status;
      if ([403, 404, 409, 412, 422, 429, 503].includes(status)) commandKey.current = null;
      if (status === 412) setConflictScope(versionScope);
      if ([429, 503].includes(status)) {
        await Promise.all([
          client.invalidateQueries({ queryKey: ['fiscal-mock-detail', tenantId] }),
          client.invalidateQueries({ queryKey: ['fiscal-mock-history', tenantId] }),
        ]);
      }
    } finally {
      setBusyScope((current) => (current === baseScope ? null : current));
    }
  }

  async function downloadFixture() {
    if (!fixture || downloadBusy) return;
    setDownloadBusyScope(baseScope);
    setUploadErrorState(null);
    try {
      const xml = await ops.fiscalMock.fixture(tenantId, fixture.key);
      const url = URL.createObjectURL(new Blob([xml], { type: 'application/xml' }));
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = `${fixture.key}.xml`;
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
    } catch (error) {
      if (liveScope.current === baseScope) setUploadErrorState({ scope: baseScope, error });
    } finally {
      setDownloadBusyScope((current) => (current === baseScope ? null : current));
    }
  }

  async function uploadFixture() {
    if (!mailbox || !fixture || !file || !canUploadDocument || uploadBusy) return;
    if (!/\.xml$/i.test(file.name) || file.size > MAX_XML_BYTES) {
      setUploadErrorState({ scope: baseScope, error: new Error(t('fiscalMock.invalidFile')) });
      return;
    }
    setUploadBusyScope(baseScope);
    setUploadErrorState(null);
    try {
      const bytes =
        typeof file.arrayBuffer === 'function'
          ? await file.arrayBuffer()
          : await new Promise<ArrayBuffer>((resolve, reject) => {
              const reader = new FileReader();
              reader.onload = () => resolve(reader.result as ArrayBuffer);
              reader.onerror = () => reject(reader.error ?? new Error('read failed'));
              reader.readAsArrayBuffer(file);
            });
      const digest = await crypto.subtle.digest('SHA-256', bytes);
      const sha256 = Array.from(new Uint8Array(digest), (byte) =>
        byte.toString(16).padStart(2, '0'),
      ).join('');
      if (sha256 !== fixture.sha256) throw new Error(t('fiscalMock.hashMismatch'));
      if (liveScope.current !== baseScope) return;
      const reserved = await ops.documents.createUpload(tenantId, {
        originalFilename: file.name,
        contentType: file.type || 'application/xml',
        byteSize: file.size,
        classification: 'INTERNAL',
        ownerOrganizationId: mailbox.providerOrganizationId,
      });
      if (reserved.upload) {
        const target = reserved.upload;
        const response = await fetch(target.url, {
          method: target.method,
          credentials: 'same-origin',
          body: file,
          headers: target.url.startsWith('/api/v1/documents/')
            ? {
                ...target.headers,
                'X-Tenant-ID': tenantId,
                'X-Kapsora-App': 'backoffice',
                'X-CSRF-Token': sessionStore.getState().csrfToken ?? '',
              }
            : target.headers,
        });
        if (!response.ok) throw new Error(t('fiscalMock.uploadFailed'));
      }
      const result = await ops.documents.completeUpload(tenantId, reserved.document.id, {
        byteSize: file.size,
        sha256,
      });
      if (liveScope.current !== baseScope) return;
      setUploadedState({ scope: versionScope, id: result.data.id, startedAt: Date.now() });
      setDocumentState({ scope: `${versionScope}:${fixtureKey}`, id: result.data.id });
      setFile(null);
      await client.invalidateQueries({ queryKey: ['fiscal-mock-documents', tenantId] });
    } catch (error) {
      if (liveScope.current === baseScope) setUploadErrorState({ scope: baseScope, error });
    } finally {
      setUploadBusyScope((current) => (current === baseScope ? null : current));
    }
  }

  if (detail.isPending) return <Spinner />;
  if (detail.isError || !mailbox)
    return (
      <div className="grid gap-3">
        <Link to="/fiscal/mock-mailboxes">{t('fiscalMock.title')}</Link>
        <ProblemAlert
          problem={problemOf(detail.error)}
          actions={
            <Button variant="secondary" onClick={() => void detail.refetch()}>
              {t('fiscalMock.reload')}
            </Button>
          }
        />
      </div>
    );
  if (accessLost)
    return (
      <div className="grid gap-3">
        <Link to="/fiscal/mock-mailboxes">{t('fiscalMock.title')}</Link>
        <ProblemAlert
          problem={problemOf(readLoss || commandError)}
          actions={
            <Button variant="secondary" onClick={() => void refresh()}>
              {t('fiscalMock.reload')}
            </Button>
          }
        />
      </div>
    );
  return (
    <div className="grid min-w-0 gap-4">
      <Link className="text-sm underline" to="/fiscal/mock-mailboxes">
        {t('fiscalMock.title')}
      </Link>
      <PageHeader
        title={t('fiscalMock.detailTitle')}
        description={t('fiscalMock.providerMailbox')}
      />
      <p role="note" className="border-warning/30 bg-warning-soft rounded-lg border p-3 text-sm">
        {t('fiscalMock.syntheticNotice')}
      </p>
      <section className="border-line bg-surface-raised grid gap-2 rounded-xl border p-4 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={mailbox.enabled ? 'success' : 'warning'}>
            {t(mailbox.enabled ? 'fiscalMock.enabled' : 'fiscalMock.disabled')}
          </Badge>
        </div>
        <p>{t('fiscalMock.sequence', { count: mailbox.committedSequence })}</p>
        {activeRun ? (
          <p>
            {t('fiscalMock.activeRun', { status: t(`fiscalMock.runStatus.${activeRun.status}`) })}
          </p>
        ) : null}
        <details className="text-fg-muted text-xs break-all">
          <summary className="cursor-pointer">{t('fiscalMock.technicalIds')}</summary>
          <p>
            {t('fiscalMock.providerId')}: {mailbox.providerOrganizationId}
          </p>
          <p>
            {t('fiscalMock.fixtureVersion', {
              set: mailbox.fixtureSet,
              version: mailbox.fixtureVersion,
            })}
          </p>
        </details>
        {canMutate ? (
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            disabled={busy || stale || Boolean(activeRun)}
            onClick={() => void command('enable')}
          >
            {t(mailbox.enabled ? 'fiscalMock.disable' : 'fiscalMock.enable')}
          </Button>
        ) : null}
      </section>
      {accessLost ? <ProblemAlert problem={problemOf(commandError)} /> : null}
      {stale ? (
        <div role="alert" className="grid gap-2">
          <p>{t('fiscalMock.stale')}</p>
          <Button variant="secondary" className="justify-self-start" onClick={() => void refresh()}>
            {t('fiscalMock.reload')}
          </Button>
        </div>
      ) : null}
      {commandError && !accessLost && !stale ? (
        <ProblemAlert problem={problemOf(commandError)} />
      ) : null}
      {canMutate && !accessLost ? (
        <section className="border-line bg-surface-raised grid min-w-0 gap-3 rounded-xl border p-4">
          <h2 className="font-semibold">{t('fiscalMock.enrollTitle')}</h2>
          <p className="text-fg-muted text-sm">{t('fiscalMock.enrollGuide')}</p>
          {capability.isError ? <ProblemAlert problem={problemOf(capability.error)} /> : null}
          <Select
            aria-label={t('fiscalMock.fixture')}
            value={fixtureKey}
            placeholder={t('fiscalMock.chooseFixture')}
            options={fixtures.map((entry, index) => ({
              value: entry.key,
              label: t('fiscalMock.fixtureName', { number: index + 1 }),
            }))}
            onChange={(event) => {
              setFixtureState({ scope: versionScope, key: event.target.value });
              setDocumentState(null);
              setFile(null);
              setUploadErrorState(null);
            }}
          />
          {fixture ? (
            <>
              <p className="text-fg-muted text-xs break-all">
                {t('fiscalMock.expectedHash')}: {fixture.sha256}
              </p>
              <p className="text-fg-muted text-xs">
                {t('fiscalMock.syntheticReceivedAt', {
                  date: formatDateTime(fixture.syntheticReceivedAt),
                })}
              </p>
              <Button
                variant="secondary"
                size="sm"
                className="justify-self-start"
                disabled={downloadBusy}
                onClick={() => void downloadFixture()}
              >
                {t('fiscalMock.downloadFixture')}
              </Button>
              {canUploadDocument ? (
                <>
                  <label className="text-sm">
                    {t('fiscalMock.uploadLabel')}
                    <input
                      className="mt-1 block max-w-full"
                      type="file"
                      accept=".xml,application/xml,text/xml"
                      onChange={(event) => setFile(event.target.files?.[0] ?? null)}
                    />
                  </label>
                  <Button
                    variant="secondary"
                    size="sm"
                    className="justify-self-start"
                    disabled={!file || uploadBusy}
                    onClick={() => void uploadFixture()}
                  >
                    {uploadBusy ? t('fiscalMock.uploading') : t('fiscalMock.upload')}
                  </Button>
                </>
              ) : (
                <p className="text-fg-muted text-sm">{t('fiscalMock.uploadPermission')}</p>
              )}
            </>
          ) : null}
          {uploadError ? <ProblemAlert problem={problemOf(uploadError)} /> : null}
          {uploadedId && uploaded.data?.data ? (
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span>{t('fiscalMock.scanStatus', { status: uploaded.data.data.scanStatus })}</span>
              <Button variant="secondary" size="sm" onClick={() => void uploaded.refetch()}>
                {t('fiscalMock.refreshScan')}
              </Button>
            </div>
          ) : null}
          {fixture && canReadDocument ? (
            <>
              <Select
                aria-label={t('fiscalMock.document')}
                value={documentId}
                placeholder={t('fiscalMock.chooseDocument')}
                options={matchingDocuments.map((document: Document) => ({
                  value: document.id,
                  label: `${document.originalFilename} · ${document.id}`,
                }))}
                onChange={(event) =>
                  setDocumentState({
                    scope: `${versionScope}:${fixtureKey}`,
                    id: event.target.value,
                  })
                }
              />
              {documents.isPending ? <Spinner /> : null}
              {documents.isError ? <ProblemAlert problem={problemOf(documents.error)} /> : null}
              {uploaded.isError ? <ProblemAlert problem={problemOf(uploaded.error)} /> : null}
              {documents.data?.nextCursor ? (
                <Button
                  variant="secondary"
                  size="sm"
                  className="justify-self-start"
                  onClick={() =>
                    setDocumentCursor({ scope: versionScope, cursor: documents.data!.nextCursor! })
                  }
                >
                  {t('fiscalInbox.next')}
                </Button>
              ) : null}
            </>
          ) : null}
          {fixture && !canReadDocument ? (
            <p className="text-fg-muted text-sm">{t('fiscalMock.documentPermission')}</p>
          ) : null}
          <Button
            className="justify-self-start"
            disabled={
              !mailbox.enabled ||
              !selectedDocument ||
              !fixture ||
              busy ||
              stale ||
              Boolean(activeRun)
            }
            onClick={() => void command('enroll')}
          >
            {t('fiscalMock.enroll')}
          </Button>
        </section>
      ) : null}
      <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
        <h2 className="font-semibold">{t('fiscalMock.runTitle')}</h2>
        {run ? (
          <p role="status" className="text-sm">
            {t('fiscalMock.runResult', {
              status: t(`fiscalMock.runStatus.${run.status}`),
              from: run.startingSequence,
              to: run.endingSequence ?? run.startingSequence,
            })}
            {run.safeErrorCode ? ` · ${run.safeErrorCode}` : ''}
          </p>
        ) : null}
        {backoff && nextRetry ? (
          <p className="text-fg-muted text-sm">
            {t('fiscalMock.backoff', { date: formatDateTime(nextRetry) })}
          </p>
        ) : null}
        <div className="flex flex-wrap gap-2">
          {canMutate ? (
            <>
              <Button
                disabled={
                  !mailbox.enabled || busy || stale || Boolean(activeRun) || Boolean(canRetry)
                }
                onClick={() => void command('poll')}
              >
                {t('fiscalMock.poll')}
              </Button>
              <Button
                variant="secondary"
                disabled={
                  !mailbox.enabled || busy || stale || Boolean(activeRun) || !canRetry || backoff
                }
                onClick={() => void command('retry')}
              >
                {t('fiscalMock.retry')}
              </Button>
            </>
          ) : (
            <p>{t('fiscalMock.mutationPermission')}</p>
          )}
        </div>
      </section>
      <MockMailboxClockSection mailboxId={mailboxId} entries={entries} />
      <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
        <h2 className="font-semibold">{t('fiscalMock.entriesTitle')}</h2>
        {entries.length === 0 ? (
          <p className="text-fg-muted text-sm">{t('fiscalMock.noEntries')}</p>
        ) : null}
        <ul className="grid gap-2">
          {entries.map((entry) => (
            <li key={entry.id} className="border-line min-w-0 rounded-lg border p-3 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <Badge
                  tone={
                    entry.outcome === 'IMPORTED'
                      ? 'success'
                      : entry.outcome === 'CONFLICT'
                        ? 'danger'
                        : 'warning'
                  }
                >
                  {t(`fiscalMock.outcome.${entry.outcome}`)}
                </Badge>
                <span>{t('fiscalMock.entryNumber', { count: entry.sequence })}</span>
              </div>
              <p className="text-fg-muted mt-1">
                {t('fiscalMock.syntheticReceivedAt', {
                  date: formatDateTime(entry.syntheticReceivedAt),
                })}
              </p>
              {entry.safeErrorCode ? (
                <p className="text-danger mt-1 break-all">{entry.safeErrorCode}</p>
              ) : null}
              {entry.nextEligibleAt ? (
                <p className="text-fg-muted mt-1">
                  {t('fiscalMock.nextEligibleAt', { date: formatDateTime(entry.nextEligibleAt) })}
                </p>
              ) : null}
              {entry.inboxId ? (
                <Link
                  className="mt-1 block underline"
                  to="/fiscal/inbox/$inboxId"
                  params={{ inboxId: entry.inboxId }}
                >
                  {t('fiscalMock.openInbox')}
                </Link>
              ) : null}
            </li>
          ))}
        </ul>
      </section>
      <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
        <h2 className="font-semibold">{t('fiscalMock.historyTitle')}</h2>
        {history.isPending ? <Spinner /> : null}
        {history.isError ? <ProblemAlert problem={problemOf(history.error)} /> : null}
        {!history.isPending && !history.isError && !history.data?.items.length ? (
          <p className="text-fg-muted text-sm">{t('fiscalMock.noHistory')}</p>
        ) : null}
        {!history.isError ? (
          <ol className="grid gap-2">
            {history.data?.items.map((event) => (
              <li key={event.id} className="border-line border-b pb-2 text-sm">
                <span className="font-medium">{event.action}</span> ·{' '}
                {event.newState || event.priorState || '—'}
                <p className="text-fg-muted">
                  {t('fiscalMock.observedAt', { date: formatDateTime(event.observedAt) })}
                </p>
                {event.syntheticReceivedAt ? (
                  <p className="text-fg-muted">
                    {t('fiscalMock.syntheticReceivedAt', {
                      date: formatDateTime(event.syntheticReceivedAt),
                    })}
                  </p>
                ) : null}
              </li>
            ))}
          </ol>
        ) : null}
        {history.data?.nextCursor && !history.isError ? (
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            onClick={() =>
              setHistoryCursor({ scope: versionScope, cursor: history.data!.nextCursor! })
            }
          >
            {t('fiscalInbox.next')}
          </Button>
        ) : null}
      </section>
    </div>
  );
}
