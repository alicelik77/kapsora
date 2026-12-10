import { randomId, type FiscalMockResponseContent } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Badge, Button, ProblemAlert, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type Action = 'create' | 'edit' | 'submit' | 'return' | 'cancel' | 'approve' | 'retry';

export function MockFiscalResponsePanel({
  inboxId,
  rawSha256,
  inboxEtag,
  onStale,
}: {
  inboxId: string;
  rawSha256: string;
  inboxEtag: string;
  onStale: () => void;
}) {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const canFiscalRead = usePermission('fiscal.edocument.read');
  const canMockManage = usePermission('fiscal.mock.manage');
  const canRead = canFiscalRead && canMockManage;
  const canPrepare = usePermission('fiscal.mock.response.prepare');
  const canApprove = usePermission('fiscal.mock.response.approve');
  const scope = `${tenantId}:${context}:${actorId}:${inboxId}:${rawSha256}`;
  const liveScope = useRef<string | null>(scope);
  useEffect(() => {
    liveScope.current = scope;
    return () => {
      liveScope.current = null;
    };
  }, [scope]);
  const client = useQueryClient();
  const queryKey = ['fiscal-mock-response', tenantId, context, actorId, inboxId, rawSha256];
  const read = useQuery({
    queryKey,
    queryFn: () => ops.fiscalResponse.inspect(tenantId, inboxId),
    enabled: canRead,
    retry: false,
    staleTime: 0,
  });
  const [draft, setDraft] = useState<{
    revision: string;
    decision: 'ACCEPT' | 'REJECT';
    reasonCode: string;
    reasonText: string;
  } | null>(null);
  const [observedNow, setObservedNow] = useState(() => Date.now());
  const [busy, setBusy] = useState<Action | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [stale, setStale] = useState(false);
  const pending = useRef<{ signature: string; key: string } | null>(null);
  const status = error ? problemOf(error).status : 0;
  const hidden = !canRead || read.isError || status === 403 || status === 404;
  const availability = hidden ? undefined : read.data?.data;
  const response = availability?.response ?? null;
  const sourceChanged = Boolean(response && response.sourceSha256 !== rawSha256);
  const visibleResponse = sourceChanged || stale ? null : response;
  const formRevision = visibleResponse
    ? `${visibleResponse.id}:${visibleResponse.contentRevision}`
    : '';
  const fields =
    draft?.revision === formRevision
      ? draft
      : {
          revision: formRevision,
          decision: visibleResponse?.decision ?? 'ACCEPT',
          reasonCode: visibleResponse?.reasonCode ?? '',
          reasonText: visibleResponse?.reasonText ?? '',
        };
  const { decision, reasonCode, reasonText } = fields;
  const responseEtag = read.data?.etag;
  const history = useQuery({
    queryKey: [
      'fiscal-mock-response-history',
      tenantId,
      context,
      actorId,
      inboxId,
      visibleResponse?.id,
    ],
    queryFn: () => ops.fiscalResponse.history(tenantId, inboxId, visibleResponse!.id),
    enabled: canRead && Boolean(visibleResponse) && !hidden,
    retry: false,
  });
  const timeline = useQuery({
    queryKey: ['fiscal-mock-response-sla', tenantId, context, actorId, inboxId, rawSha256],
    queryFn: () => ops.fiscalResponse.timeline(tenantId, inboxId),
    enabled: canRead && availability?.eligible === true && !hidden,
    retry: false,
  });
  const clock = useQuery({
    queryKey: ['fiscal-mock-clock', tenantId, context, actorId, visibleResponse?.mailboxId],
    queryFn: () => ops.fiscalMock.clock(tenantId, visibleResponse!.mailboxId),
    enabled: canRead && Boolean(visibleResponse) && !hidden,
    retry: false,
  });
  const deadlineReached = Boolean(
    timeline.data &&
    clock.data &&
    Date.parse(clock.data.data.effectiveAt) >= Date.parse(timeline.data.data.dueAt),
  );
  const content: FiscalMockResponseContent = {
    decision,
    ...(decision === 'REJECT'
      ? { reasonCode: reasonCode.trim(), reasonText: reasonText.trim() }
      : {}),
  };
  const changed = Boolean(
    visibleResponse &&
    (visibleResponse.decision !== content.decision ||
      (visibleResponse.reasonCode ?? '') !== (content.reasonCode ?? '') ||
      (visibleResponse.reasonText ?? '') !== (content.reasonText ?? '')),
  );
  const separation = Boolean(
    visibleResponse && [visibleResponse.creatorId, visibleResponse.submitterId].includes(actorId),
  );
  const futureRetry = Boolean(
    visibleResponse?.nextEligibleAt && Date.parse(visibleResponse.nextEligibleAt) > observedNow,
  );

  async function run(action: Action) {
    if (
      !canRead ||
      busy ||
      stale ||
      sourceChanged ||
      hidden ||
      (deadlineReached && ['submit', 'approve', 'retry'].includes(action))
    )
      return;
    const current = visibleResponse;
    const etag = action === 'create' ? inboxEtag : responseEtag;
    if (!etag || (action !== 'create' && !current)) return;
    const body = content;
    const signature = `${scope}:${action}:${etag}:${JSON.stringify(body)}`;
    const key = pending.current?.signature === signature ? pending.current.key : randomId();
    pending.current = { signature, key };
    setBusy(action);
    setError(null);
    try {
      const result =
        action === 'create'
          ? await ops.fiscalResponse.create(tenantId, inboxId, etag, key, body)
          : action === 'edit'
            ? await ops.fiscalResponse.edit(tenantId, inboxId, current!.id, etag, key, body)
            : await ops.fiscalResponse.act(tenantId, inboxId, current!.id, etag, key, action);
      if (liveScope.current !== scope) return;
      pending.current = null;
      if (result.data.sourceSha256 !== rawSha256) {
        setStale(true);
        onStale();
        return;
      }
      client.setQueryData(queryKey, {
        data: { eligible: true, response: result.data },
        etag: result.etag,
      });
      void client.invalidateQueries({
        queryKey: ['fiscal-mock-response-history', tenantId, context, actorId, inboxId],
      });
    } catch (cause) {
      if (liveScope.current !== scope) return;
      const code = problemOf(cause).status;
      setError(cause);
      if (code && code !== 0) pending.current = null;
      if (code === 412 || code === 409) {
        setStale(true);
        void read.refetch();
        onStale();
      }
    } finally {
      if (liveScope.current === scope) setBusy(null);
    }
  }

  if (!canRead) return null;
  if (read.isError && problemOf(read.error).status === 404) return null;
  if (history.isError && [403, 404].includes(problemOf(history.error).status)) {
    return (
      <section className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5">
        <ProblemAlert problem={problemOf(history.error)} />
      </section>
    );
  }
  if (
    (timeline.isError && [403, 404].includes(problemOf(timeline.error).status)) ||
    (clock.isError && [403, 404].includes(problemOf(clock.error).status))
  ) {
    return (
      <section className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5">
        <ProblemAlert problem={problemOf(timeline.error ?? clock.error)} />
      </section>
    );
  }
  return (
    <section
      className="border-line bg-surface-raised min-w-0 rounded-xl border p-4 sm:p-5"
      aria-labelledby="fiscal-response-title"
    >
      <h2 id="fiscal-response-title" className="text-lg font-semibold">
        {t('fiscalResponse.title')}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">{t('fiscalResponse.syntheticNotice')}</p>
      {timeline.data ? (
        <div className="mt-3 grid gap-1 text-sm" data-testid="fiscal-response-timeline">
          <p className="font-medium">{t('fiscalResponse.timelineTitle')}</p>
          <p>
            {t('fiscalResponse.receivedAt', {
              date: formatDateTime(timeline.data.data.receivedAt),
            })}
          </p>
          <p>
            {t('fiscalResponse.reminderAt', {
              date: formatDateTime(timeline.data.data.reminderAt),
            })}
          </p>
          <p>{t('fiscalResponse.dueAt', { date: formatDateTime(timeline.data.data.dueAt) })}</p>
          {timeline.data.data.remindedAt ? (
            <p>
              {t('fiscalResponse.remindedAt', {
                date: formatDateTime(timeline.data.data.remindedAt),
              })}
            </p>
          ) : null}
          {timeline.data.data.overdueAt ? (
            <p className="text-danger">
              {t('fiscalResponse.overdueAt', {
                date: formatDateTime(timeline.data.data.overdueAt),
              })}
            </p>
          ) : null}
          {timeline.data.data.closedAt ? (
            <p>
              {t('fiscalResponse.closedAt', { date: formatDateTime(timeline.data.data.closedAt) })}
            </p>
          ) : null}
          <p className="text-fg-muted">
            {t('fiscalResponse.testPolicy', { version: timeline.data.data.policyVersion })}
          </p>
        </div>
      ) : null}
      {clock.data ? (
        <p className="text-fg-muted mt-2 text-sm">
          {t('fiscalResponse.effectiveAt', { date: formatDateTime(clock.data.data.effectiveAt) })}
        </p>
      ) : null}
      {deadlineReached ? (
        <p role="status" className="text-danger mt-2 text-sm">
          {t('fiscalResponse.deadlineReached')}
        </p>
      ) : null}
      {error && problemOf(error).code === 'FISCAL_MOCK_RESPONSE_DEADLINE' ? (
        <p role="alert" className="text-danger mt-2 text-sm">
          {t('fiscalResponse.deadlineError')}
        </p>
      ) : null}
      {read.isPending ? (
        <p className="mt-3 flex items-center gap-2 text-sm">
          <Spinner />
          {t('fiscalResponse.loading')}
        </p>
      ) : null}
      {read.isError ? (
        <div className="mt-3">
          <ProblemAlert
            problem={problemOf(read.error)}
            actions={
              <Button size="sm" variant="secondary" onClick={() => void read.refetch()}>
                {t('fiscalResponse.reload')}
              </Button>
            }
          />
        </div>
      ) : null}
      {error ? (
        <div className="mt-3">
          <ProblemAlert problem={problemOf(error)} />
        </div>
      ) : null}
      {sourceChanged || stale ? (
        <p role="alert" className="text-danger mt-3 text-sm">
          {t('fiscalResponse.stale')}
        </p>
      ) : null}
      {stale ? (
        <Button
          className="mt-2"
          size="sm"
          variant="secondary"
          onClick={() => {
            setStale(false);
            setObservedNow(Date.now());
            setError(null);
            void read.refetch();
            onStale();
          }}
        >
          {t('fiscalResponse.reload')}
        </Button>
      ) : null}
      {availability && !availability.eligible && !visibleResponse ? (
        <p className="text-fg-muted mt-3 text-sm">
          {t(`fiscalResponse.reason.${availability.reasonCode ?? 'NOT_CATALOGUED'}`)}
        </p>
      ) : null}
      {availability?.eligible && !visibleResponse && !stale && !sourceChanged ? (
        <p className="text-fg-muted mt-3 text-sm">{t('fiscalResponse.noResponse')}</p>
      ) : null}
      {visibleResponse ? (
        <div className="mt-3 grid gap-2 text-sm" data-testid="fiscal-response-view">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium">{t('fiscalResponse.statusLabel')}</span>
            <Badge
              tone={
                visibleResponse.status === 'ACKNOWLEDGED'
                  ? 'info'
                  : visibleResponse.status === 'CANCELLED'
                    ? 'warning'
                    : 'neutral'
              }
            >
              {t(`fiscalResponse.status.${visibleResponse.status}`)}
            </Badge>
          </div>
          <p>
            <span className="font-medium">{t('fiscalResponse.decisionLabel')}: </span>
            {t(`fiscalResponse.decision.${visibleResponse.decision}`)}
          </p>
          {visibleResponse.decision === 'REJECT' ? (
            <p className="break-words">
              <span className="font-medium">{t('fiscalResponse.reasonLabel')}: </span>
              {visibleResponse.reasonText || visibleResponse.reasonCode}
            </p>
          ) : null}
          <p>
            {t('fiscalResponse.creator')}:{' '}
            {t(
              visibleResponse.creatorId === actorId
                ? 'fiscalResponse.actorYou'
                : 'fiscalResponse.actorOther',
            )}
          </p>
          {visibleResponse.submitterId ? (
            <p>
              {t('fiscalResponse.submitter')}:{' '}
              {t(
                visibleResponse.submitterId === actorId
                  ? 'fiscalResponse.actorYou'
                  : 'fiscalResponse.actorOther',
              )}
            </p>
          ) : null}
          {visibleResponse.checkerId ? (
            <p>
              {t('fiscalResponse.checker')}:{' '}
              {t(
                visibleResponse.checkerId === actorId
                  ? 'fiscalResponse.actorYou'
                  : 'fiscalResponse.actorOther',
              )}
            </p>
          ) : null}
          {visibleResponse.submittedRevision ? (
            <p>
              {t('fiscalResponse.submittedRevision', {
                revision: visibleResponse.submittedRevision,
              })}
            </p>
          ) : null}
          {visibleResponse.receiptId ? <p>{t('fiscalResponse.receiptRecorded')}</p> : null}
          {visibleResponse.acknowledgedAt ? (
            <p>
              {t('fiscalResponse.acknowledgedAt', {
                date: formatDateTime(visibleResponse.acknowledgedAt),
              })}
            </p>
          ) : null}
          {visibleResponse.safeErrorCode ? (
            <p>{t('fiscalResponse.deliveryNeedsAttention')}</p>
          ) : null}
          {visibleResponse.nextEligibleAt ? (
            <p>
              {t('fiscalResponse.nextEligibleAt', {
                date: formatDateTime(visibleResponse.nextEligibleAt),
              })}
            </p>
          ) : null}
          <details className="text-fg-muted break-all">
            <summary className="cursor-pointer">{t('fiscalResponse.technicalRecord')}</summary>
            <div className="mt-2 grid gap-1">
              <p>
                {t('fiscalResponse.sourceHash')}: {visibleResponse.sourceSha256}
              </p>
              <p>{t('fiscalResponse.revision', { revision: visibleResponse.contentRevision })}</p>
              <p>
                {t('fiscalResponse.creator')}: {visibleResponse.creatorId}
              </p>
              {visibleResponse.submitterId ? (
                <p>
                  {t('fiscalResponse.submitter')}: {visibleResponse.submitterId}
                </p>
              ) : null}
              {visibleResponse.checkerId ? (
                <p>
                  {t('fiscalResponse.checker')}: {visibleResponse.checkerId}
                </p>
              ) : null}
              {visibleResponse.reasonCode ? (
                <p>
                  {t('fiscalResponse.reasonCode')}: {visibleResponse.reasonCode}
                </p>
              ) : null}
              {visibleResponse.receiptId ? (
                <p>
                  {t('fiscalResponse.receipt')}: {visibleResponse.receiptId}
                </p>
              ) : null}
              {visibleResponse.safeErrorCode ? (
                <p>
                  {t('fiscalResponse.deliveryError')}: {visibleResponse.safeErrorCode}
                </p>
              ) : null}
              <p>{t('fiscalResponse.deliveryAttempts', { count: visibleResponse.attemptCount })}</p>
            </div>
          </details>
        </div>
      ) : null}
      {canPrepare &&
      availability?.eligible &&
      (!visibleResponse || visibleResponse.status === 'DRAFT') &&
      !stale &&
      !sourceChanged ? (
        <div className="mt-4 grid gap-3 text-sm">
          <label className="grid gap-1">
            {t('fiscalResponse.decisionLabel')}
            <select
              className="border-line bg-surface rounded border p-2"
              value={decision}
              onChange={(event) =>
                setDraft({ ...fields, decision: event.target.value as 'ACCEPT' | 'REJECT' })
              }
            >
              <option value="ACCEPT">{t('fiscalResponse.decision.ACCEPT')}</option>
              <option value="REJECT">{t('fiscalResponse.decision.REJECT')}</option>
            </select>
          </label>
          {decision === 'REJECT' ? (
            <>
              <label className="grid gap-1">
                {t('fiscalResponse.reasonCode')}
                <input
                  className="border-line bg-surface rounded border p-2"
                  maxLength={64}
                  value={reasonCode}
                  onChange={(event) => setDraft({ ...fields, reasonCode: event.target.value })}
                />
              </label>
              <label className="grid gap-1">
                {t('fiscalResponse.reasonText')}
                <textarea
                  className="border-line bg-surface rounded border p-2"
                  maxLength={500}
                  value={reasonText}
                  onChange={(event) => setDraft({ ...fields, reasonText: event.target.value })}
                />
              </label>
            </>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              disabled={
                Boolean(busy) ||
                (decision === 'REJECT' && (!reasonCode.trim() || !reasonText.trim())) ||
                Boolean(visibleResponse && !changed)
              }
              onClick={() => void run(visibleResponse ? 'edit' : 'create')}
            >
              {t(visibleResponse ? 'fiscalResponse.save' : 'fiscalResponse.create')}
            </Button>
            {visibleResponse ? (
              <Button
                size="sm"
                variant="secondary"
                disabled={Boolean(busy) || changed || deadlineReached}
                onClick={() => void run('submit')}
              >
                {t('fiscalResponse.submit')}
              </Button>
            ) : null}
            {visibleResponse ? (
              <Button
                size="sm"
                variant="secondary"
                disabled={Boolean(busy)}
                onClick={() => void run('cancel')}
              >
                {t('fiscalResponse.cancel')}
              </Button>
            ) : null}
          </div>
          {visibleResponse && changed ? (
            <p className="text-fg-muted">{t('fiscalResponse.saveFirst')}</p>
          ) : null}
        </div>
      ) : null}
      {visibleResponse?.status === 'PENDING_APPROVAL' &&
      availability?.eligible &&
      canApprove &&
      !stale ? (
        <div className="mt-3 flex flex-wrap gap-2">
          <Button
            size="sm"
            disabled={Boolean(busy) || separation || deadlineReached}
            onClick={() => void run('approve')}
          >
            {t('fiscalResponse.approve')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={Boolean(busy)}
            onClick={() => void run('return')}
          >
            {t('fiscalResponse.return')}
          </Button>
          {separation ? (
            <span className="text-fg-muted text-sm">{t('fiscalResponse.separation')}</span>
          ) : null}
        </div>
      ) : null}
      {visibleResponse?.status === 'APPROVED' && availability?.eligible && canApprove && !stale ? (
        <div className="mt-3">
          <Button
            size="sm"
            variant="secondary"
            disabled={Boolean(busy) || futureRetry || deadlineReached}
            onClick={() => void run('retry')}
          >
            {t('fiscalResponse.retry')}
          </Button>
        </div>
      ) : null}
      {visibleResponse ? (
        <div className="mt-4">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-semibold">{t('fiscalResponse.historyTitle')}</h3>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                void read.refetch();
                void history.refetch();
              }}
            >
              {t('fiscalResponse.reload')}
            </Button>
          </div>
          {history.isError ? <ProblemAlert problem={problemOf(history.error)} /> : null}
          {!history.isError && history.data?.items.length ? (
            <ol className="mt-2 grid gap-1 text-sm">
              {history.data.items.map((event) => (
                <li key={event.id}>
                  {t(`fiscalResponse.action.${event.action}`)} · {formatDateTime(event.occurredAt)}{' '}
                  · {t('fiscalResponse.revision', { revision: event.contentRevision })}
                </li>
              ))}
            </ol>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
