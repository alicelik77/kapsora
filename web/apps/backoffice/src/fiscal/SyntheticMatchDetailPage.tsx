import {
  randomId,
  type FiscalSyntheticMatchEnroll,
  type FiscalSyntheticMatchOutcome,
} from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, PageHeader, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useParams } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type Command = 'enroll' | 'seal' | 'run';
const outcomes: FiscalSyntheticMatchOutcome[] = [
  'SYNTHETIC_MATCHED',
  'AMBIGUOUS',
  'UNKNOWN_PROVIDER',
  'UNMATCHED',
  'INVALID_SOURCE',
];

export function SyntheticMatchDetailPage() {
  const { cohortId } = useParams({ from: '/app/fiscal/mock-match-cohorts/$cohortId' });
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const canMock = usePermission('fiscal.mock.manage');
  const canRead = usePermission('fiscal.edocument.read');
  const canMatch = usePermission('fiscal.edocument.match');
  const canDocumentRead = usePermission('document.read');
  const allowed = canMock && canRead && canMatch;
  const scope = `${tenantId}:${context}:${actorId}:${cohortId}`;
  const liveScope = useRef<string | null>(scope);
  useEffect(() => {
    liveScope.current = scope;
    return () => {
      liveScope.current = null;
    };
  }, [scope]);
  const client = useQueryClient();
  const detailKey = ['fiscal-match-detail', tenantId, context, actorId, cohortId];
  const detail = useQuery({
    queryKey: detailKey,
    queryFn: () => ops.fiscalMatching.get(tenantId, cohortId),
    enabled: allowed,
    retry: false,
    staleTime: 0,
  });
  const cohort = !detail.isError ? detail.data?.data : undefined;
  const versionScope = `${scope}:${cohort?.rowVersion ?? ''}`;
  const [sequenceState, setSequenceState] = useState<{ scope: string; value: number } | null>(null);
  const sequence =
    sequenceState?.scope === versionScope ? sequenceState.value : (cohort?.enrolledCount ?? 0);
  const [inboxState, setInboxState] = useState<{ scope: string; id: string } | null>(null);
  const inboxId = inboxState?.scope === versionScope ? inboxState.id : '';
  const [inboxCursorState, setInboxCursorState] = useState<{
    scope: string;
    cursor: string;
  } | null>(null);
  const inboxCursor =
    inboxCursorState?.scope === versionScope ? inboxCursorState.cursor : undefined;
  const [runIdState, setRunIdState] = useState<{ scope: string; id: string } | null>(null);
  const runId = runIdState?.scope === scope ? runIdState.id : (cohort?.latestRunId ?? '');
  const [outcome, setOutcome] = useState<FiscalSyntheticMatchOutcome | ''>('');
  const [traceCursorState, setTraceCursorState] = useState<{
    scope: string;
    cursor: string;
  } | null>(null);
  const traceScope = `${scope}:${runId}:${outcome}`;
  const traceCursor = traceCursorState?.scope === traceScope ? traceCursorState.cursor : undefined;
  const [busy, setBusy] = useState<Command | null>(null);
  const [observedNow, setObservedNow] = useState(() => Date.now());
  const [downloading, setDownloading] = useState(false);
  const [errorState, setErrorState] = useState<{ scope: string; error: unknown } | null>(null);
  const error = errorState?.scope === scope ? errorState.error : null;
  const [staleScope, setStaleScope] = useState<string | null>(null);
  const stale = staleScope === versionScope;
  const pending = useRef<{ signature: string; key: string } | null>(null);
  const inbox = useQuery({
    queryKey: [
      'fiscal-match-inbox',
      tenantId,
      context,
      actorId,
      cohort?.providerOrganizationId,
      inboxCursor,
    ],
    queryFn: () =>
      ops.fiscal.list(tenantId, {
        providerOrganizationId: cohort!.providerOrganizationId,
        limit: 100,
        ...(inboxCursor ? { cursor: inboxCursor } : {}),
      }),
    enabled: allowed && Boolean(cohort) && cohort?.state === 'OPEN',
    retry: false,
  });
  const selectedInbox = !inbox.isError
    ? inbox.data?.items.find((entry) => entry.id === inboxId)
    : undefined;
  const sourceDocument = useQuery({
    queryKey: ['fiscal-match-document', tenantId, context, actorId, selectedInbox?.documentId],
    queryFn: () => ops.documents.get(tenantId, selectedInbox!.documentId),
    enabled: allowed && canDocumentRead && Boolean(selectedInbox),
    retry: false,
  });
  const documentReady = Boolean(
    selectedInbox &&
    !sourceDocument.isError &&
    sourceDocument.data?.data.scanStatus === 'CLEAN' &&
    sourceDocument.data.data.downloadable &&
    sourceDocument.data.data.ownerOrganizationId === cohort?.providerOrganizationId,
  );
  const run = useQuery({
    queryKey: ['fiscal-match-run', tenantId, context, actorId, cohortId, runId],
    queryFn: () => ops.fiscalMatching.getRun(tenantId, runId),
    enabled: allowed && Boolean(runId) && Boolean(cohort),
    retry: false,
    staleTime: 0,
  });
  const traces = useQuery({
    queryKey: [
      'fiscal-match-traces',
      tenantId,
      context,
      actorId,
      cohortId,
      runId,
      outcome,
      traceCursor,
    ],
    queryFn: () =>
      ops.fiscalMatching.traces(tenantId, runId, {
        limit: 25,
        ...(outcome ? { outcome } : {}),
        ...(traceCursor ? { cursor: traceCursor } : {}),
      }),
    enabled: allowed && Boolean(runId) && !run.isError,
    retry: false,
  });
  const leaseActive = Boolean(
    run.data?.leaseUntil && Date.parse(run.data.leaseUntil) > observedNow,
  );
  const accessLost =
    Boolean(error && [403, 404].includes(problemOf(error).status)) ||
    detail.isError ||
    (inbox.isError && [403, 404].includes(problemOf(inbox.error).status)) ||
    (run.isError && [403, 404].includes(problemOf(run.error).status)) ||
    (traces.isError && [403, 404].includes(problemOf(traces.error).status));

  async function command(kind: Command) {
    if (!allowed || !cohort || !detail.data?.etag || busy || stale || accessLost) return;
    if (
      kind === 'enroll' &&
      (!documentReady ||
        !Number.isInteger(sequence) ||
        sequence < 0 ||
        sequence >= cohort.sourceCount)
    )
      return;
    if (kind === 'seal' && (cohort.state !== 'OPEN' || cohort.enrolledCount !== cohort.sourceCount))
      return;
    if (
      kind === 'run' &&
      (cohort.state === 'OPEN' || leaseActive || run.data?.status === 'COMPLETE')
    )
      return;
    const body: FiscalSyntheticMatchEnroll | undefined =
      kind === 'enroll'
        ? { sequence, documentId: selectedInbox!.documentId, inboxId: selectedInbox!.id }
        : undefined;
    const signature = `${versionScope}:${kind}:${JSON.stringify(body ?? {})}`;
    const key = pending.current?.signature === signature ? pending.current.key : randomId();
    pending.current = { signature, key };
    setBusy(kind);
    setErrorState(null);
    try {
      if (kind === 'run') {
        const result = await ops.fiscalMatching.run(tenantId, cohortId, detail.data.etag, key);
        if (liveScope.current !== scope) return;
        pending.current = null;
        setRunIdState({ scope, id: result.id });
        client.setQueryData(
          ['fiscal-match-run', tenantId, context, actorId, cohortId, result.id],
          result,
        );
        void client.invalidateQueries({ queryKey: detailKey });
      } else {
        const result =
          kind === 'enroll'
            ? await ops.fiscalMatching.enroll(tenantId, cohortId, detail.data.etag, key, body!)
            : await ops.fiscalMatching.seal(tenantId, cohortId, detail.data.etag, key);
        if (liveScope.current !== scope) return;
        pending.current = null;
        client.setQueryData(detailKey, result);
        setInboxState(null);
      }
    } catch (cause) {
      if (liveScope.current !== scope) return;
      const status = problemOf(cause).status;
      setErrorState({ scope, error: cause });
      if (status) pending.current = null;
      if ([409, 412].includes(status)) {
        setStaleScope(versionScope);
        void detail.refetch();
      }
    } finally {
      if (liveScope.current === scope) setBusy(null);
    }
  }

  async function downloadFixture() {
    if (
      !cohort ||
      downloading ||
      !Number.isInteger(sequence) ||
      sequence < 0 ||
      sequence >= cohort.sourceCount
    )
      return;
    setDownloading(true);
    setErrorState(null);
    try {
      const xml = await ops.fiscalMatching.fixture(
        tenantId,
        cohort.scenarioKey as 'synthetic-match-small-v1' | 'synthetic-match-1000-v1',
        sequence,
      );
      if (liveScope.current !== scope) return;
      const url = URL.createObjectURL(new Blob([xml], { type: 'application/xml' }));
      const anchor = window.document.createElement('a');
      anchor.href = url;
      anchor.download = `synthetic-match-${sequence}.xml`;
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 0);
    } catch (cause) {
      if (liveScope.current === scope) setErrorState({ scope, error: cause });
    } finally {
      if (liveScope.current === scope) setDownloading(false);
    }
  }

  if (!allowed) return <p>{t('fiscalMatch.permissionRequired')}</p>;
  if (accessLost)
    return (
      <div className="grid gap-3">
        <ProblemAlert
          problem={problemOf(error ?? detail.error ?? inbox.error ?? run.error ?? traces.error)}
        />
        <Button
          variant="secondary"
          onClick={() => {
            setErrorState(null);
            void detail.refetch();
          }}
        >
          {t('fiscalMatch.reload')}
        </Button>
      </div>
    );
  if (detail.isPending || !cohort) return <Spinner />;
  return (
    <div className="grid min-w-0 gap-4">
      <Link className="text-sm underline" to="/fiscal/mock-match-cohorts">
        {t('fiscalMatch.title')}
      </Link>
      <PageHeader
        title={t('fiscalMatch.detailTitle')}
        description={t(
          cohort.sourceCount === 4 ? 'fiscalMatch.smallScenario' : 'fiscalMatch.largeScenario',
          { count: cohort.sourceCount },
        )}
      />
      <p role="note" className="border-warning/30 bg-warning-soft rounded-lg border p-3 text-sm">
        {t('fiscalMatch.syntheticNotice')}
      </p>
      <section className="border-line bg-surface-raised grid gap-2 rounded-xl border p-4 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={cohort.state === 'COMPLETE' ? 'info' : 'warning'}>
            {t(`fiscalMatch.state.${cohort.state}`)}
          </Badge>
          <span>
            {t('fiscalMatch.progress', {
              enrolled: cohort.enrolledCount,
              total: cohort.sourceCount,
            })}
          </span>
        </div>
        <p>{t('fiscalMatch.targets', { count: cohort.targetCount })}</p>
        <details className="text-fg-muted break-all">
          <summary className="cursor-pointer">{t('fiscalMatch.technicalEvidence')}</summary>
          <p>
            {t('fiscalMatch.policy')}: {cohort.policyVersion}
          </p>
          <p>
            {t('fiscalMatch.generator')}: {cohort.generatorVersion}
          </p>
          <p>
            {t('fiscalMatch.manifest')}: {cohort.manifestSha256}
          </p>
          <p>
            {t('fiscalMatch.targetSet')}: {cohort.targetSetSha256}
          </p>
        </details>
      </section>
      {error ? <ProblemAlert problem={problemOf(error)} /> : null}
      {stale ? (
        <div role="alert" className="grid gap-2">
          <p>{t('fiscalMatch.stale')}</p>
          <Button
            size="sm"
            variant="secondary"
            className="justify-self-start"
            onClick={() => {
              setStaleScope(null);
              setErrorState(null);
              void detail.refetch();
            }}
          >
            {t('fiscalMatch.reload')}
          </Button>
        </div>
      ) : null}
      {cohort.state === 'OPEN' ? (
        <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
          <h2 className="font-semibold">{t('fiscalMatch.enrollTitle')}</h2>
          <p className="text-fg-muted text-sm">{t('fiscalMatch.enrollGuide')}</p>
          <label className="grid gap-1 text-sm">
            {t('fiscalMatch.sequence')}
            <input
              type="number"
              min={0}
              max={cohort.sourceCount - 1}
              value={sequence}
              className="border-line bg-surface w-28 rounded border p-2"
              onChange={(event) => {
                setSequenceState({ scope: versionScope, value: Number(event.target.value) });
                setInboxState(null);
              }}
            />
          </label>
          <Button
            size="sm"
            variant="secondary"
            className="justify-self-start"
            disabled={
              downloading ||
              !Number.isInteger(sequence) ||
              sequence < 0 ||
              sequence >= cohort.sourceCount
            }
            onClick={() => void downloadFixture()}
          >
            {downloading ? t('fiscalMatch.downloading') : t('fiscalMatch.download')}
          </Button>
          <Link className="text-sm underline" to="/fiscal/inbox">
            {t('fiscalMatch.openInbox')}
          </Link>
          {inbox.isError ? <ProblemAlert problem={problemOf(inbox.error)} /> : null}
          <Select
            aria-label={t('fiscalMatch.inboxSource')}
            value={inboxId}
            placeholder={t('fiscalMatch.chooseInbox')}
            options={(inbox.data?.items ?? []).map((item) => ({
              value: item.id,
              label: `${item.invoiceNumber} · ${item.issueDate}`,
            }))}
            onChange={(event) => setInboxState({ scope: versionScope, id: event.target.value })}
          />
          {inbox.data?.nextCursor && !inbox.isError ? (
            <Button
              size="sm"
              variant="secondary"
              className="justify-self-start"
              onClick={() => {
                setInboxCursorState({ scope: versionScope, cursor: inbox.data!.nextCursor! });
                setInboxState(null);
              }}
            >
              {t('fiscalMatch.nextInbox')}
            </Button>
          ) : null}
          {sourceDocument.isError ? (
            <ProblemAlert problem={problemOf(sourceDocument.error)} />
          ) : null}
          {selectedInbox && !documentReady && !sourceDocument.isPending ? (
            <p className="text-fg-muted text-sm">{t('fiscalMatch.cleanRequired')}</p>
          ) : null}
          {!canDocumentRead ? (
            <p className="text-fg-muted text-sm">{t('fiscalMatch.documentPermission')}</p>
          ) : null}
          <Button
            className="justify-self-start"
            disabled={
              !documentReady ||
              Boolean(busy) ||
              stale ||
              sequence < 0 ||
              !Number.isInteger(sequence) ||
              sequence >= cohort.sourceCount
            }
            onClick={() => void command('enroll')}
          >
            {busy === 'enroll' ? t('fiscalMatch.enrolling') : t('fiscalMatch.enroll')}
          </Button>
          {cohort.enrolledCount === cohort.sourceCount ? (
            <Button
              className="justify-self-start"
              variant="secondary"
              disabled={Boolean(busy) || stale}
              onClick={() => void command('seal')}
            >
              {t('fiscalMatch.seal')}
            </Button>
          ) : null}
        </section>
      ) : null}
      {cohort.state !== 'OPEN' ? (
        <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
          <h2 className="font-semibold">{t('fiscalMatch.runTitle')}</h2>
          <p className="text-fg-muted text-sm">{t('fiscalMatch.runGuide')}</p>
          {run.isError ? <ProblemAlert problem={problemOf(run.error)} /> : null}
          {run.data ? (
            <>
              <p>
                {t('fiscalMatch.runStatus', {
                  status: t(`fiscalMatch.state.${run.data.status}`),
                  done: run.data.nextSequence,
                  total: cohort.sourceCount,
                })}
              </p>
              <div className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-3">
                <p>
                  {t('fiscalMatch.matched')}: {run.data.matchedCount}
                </p>
                <p>
                  {t('fiscalMatch.ambiguous')}: {run.data.ambiguousCount}
                </p>
                <p>
                  {t('fiscalMatch.unknown')}: {run.data.unknownProviderCount}
                </p>
                <p>
                  {t('fiscalMatch.unmatched')}: {run.data.unmatchedCount}
                </p>
                <p>
                  {t('fiscalMatch.invalid')}: {run.data.invalidSourceCount}
                </p>
              </div>
              {run.data.status !== 'COMPLETE' ? (
                <p className="text-fg-muted text-sm">{t('fiscalMatch.partialNotice')}</p>
              ) : null}
              {leaseActive ? (
                <p className="text-fg-muted text-sm">
                  {t('fiscalMatch.leaseUntil', { date: formatDateTime(run.data.leaseUntil!) })}
                </p>
              ) : null}
            </>
          ) : null}
          {cohort.state !== 'COMPLETE' && run.data?.status !== 'COMPLETE' ? (
            <Button
              className="justify-self-start"
              disabled={Boolean(busy) || stale || leaseActive}
              onClick={() => void command('run')}
            >
              {busy === 'run'
                ? t('fiscalMatch.running')
                : run.data
                  ? t('fiscalMatch.resume')
                  : t('fiscalMatch.run')}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="secondary"
            className="justify-self-start"
            onClick={() => {
              setObservedNow(Date.now());
              void detail.refetch();
              void run.refetch();
              void traces.refetch();
            }}
          >
            {t('fiscalMatch.reload')}
          </Button>
        </section>
      ) : null}
      {runId && !run.isError ? (
        <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
          <h2 className="font-semibold">{t('fiscalMatch.tracesTitle')}</h2>
          <Select
            aria-label={t('fiscalMatch.filter')}
            value={outcome}
            options={[
              { value: '', label: t('fiscalMatch.allOutcomes') },
              ...outcomes.map((value) => ({ value, label: t(`fiscalMatch.outcome.${value}`) })),
            ]}
            onChange={(event) => {
              setOutcome(event.target.value as FiscalSyntheticMatchOutcome | '');
              setTraceCursorState(null);
            }}
          />
          {traces.isPending ? <Spinner /> : null}
          {traces.isError ? <ProblemAlert problem={problemOf(traces.error)} /> : null}
          {!traces.isPending && !traces.isError && !traces.data?.items.length ? (
            <p className="text-fg-muted text-sm">{t('fiscalMatch.noTraces')}</p>
          ) : null}
          <ul className="grid gap-2">
            {(traces.data?.items ?? []).map((trace) => (
              <li
                key={trace.sequence}
                className="border-line grid min-w-0 gap-1 rounded-lg border p-3 text-sm"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={trace.outcome === 'SYNTHETIC_MATCHED' ? 'info' : 'warning'}>
                    {t(`fiscalMatch.outcome.${trace.outcome}`)}
                  </Badge>
                  <span>{t('fiscalMatch.entryNumber', { count: trace.sequence + 1 })}</span>
                </div>
                <p>
                  {t(`fiscalMatch.reason.${trace.reasonCode}`, { defaultValue: trace.reasonCode })}
                </p>
                {trace.targetKey ? (
                  <p className="break-all">
                    {t('fiscalMatch.target')}: {trace.targetKey}
                  </p>
                ) : null}
                <p className="text-fg-muted">{formatDateTime(trace.observedAt)}</p>
                <Link
                  className="underline"
                  to="/fiscal/inbox/$inboxId"
                  params={{ inboxId: trace.inboxId }}
                >
                  {t('fiscalMatch.openSource')}
                </Link>
              </li>
            ))}
          </ul>
          {traces.data?.nextCursor && !traces.isError ? (
            <Button
              size="sm"
              variant="secondary"
              className="justify-self-start"
              onClick={() =>
                setTraceCursorState({ scope: traceScope, cursor: traces.data!.nextCursor! })
              }
            >
              {t('fiscalMatch.next')}
            </Button>
          ) : null}
        </section>
      ) : null}
    </div>
  );
}
