import {
  etagOf,
  ApiError,
  type Problem,
  type WorkItem,
  type WorkItemListQuery,
} from '@kapsora/api-client';
import { usePermission, useSession } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  FormField,
  HelpHint,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  Textarea,
  useMinWidth,
  useToast,
  type BadgeTone,
} from '@kapsora/ui';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';

import { problemOf } from '../problems';
import { worklistCopy } from './copy';
import { useActorLabel, useWorkItemCommands, useWorkItems, useWorkQueues } from './queries';

export type WorklistView = 'mine' | 'unassigned' | 'overdue' | 'all';
export interface WorklistSearch {
  view?: WorklistView;
  queueId?: string;
  cursor?: string;
}

const PAGE_SIZE = 50;
const VIEWS: WorklistView[] = ['mine', 'unassigned', 'overdue', 'all'];
/**
 * Who won the claim, read from the refusal's RFC 9457 extension members (WP-I5-05 section
 * 2.6). It used to be scraped out of the Turkish detail sentence with a uuid pattern,
 * which named the winner by id and broke the day the sentence changed.
 */
function claimWinner(problem: Problem): { actorId: string | null; displayName: string | null } {
  const extended = problem as unknown as Record<string, unknown>;
  const actorId = typeof extended.assigneeActorId === 'string' ? extended.assigneeActorId : null;
  const displayName =
    typeof extended.assigneeDisplayName === 'string' ? extended.assigneeDisplayName : null;
  return { actorId, displayName };
}

function itemTone(status: WorkItem['status']): BadgeTone {
  switch (status) {
    case 'CLAIMED':
      return 'info';
    case 'COMPLETED':
      return 'success';
    case 'ESCALATED':
      return 'warning';
    case 'CANCELLED':
      return 'neutral';
    default:
      return 'neutral';
  }
}

function queryFor(view: WorklistView, queueId?: string, cursor?: string): WorkItemListQuery {
  const q: WorkItemListQuery = { limit: PAGE_SIZE };
  if (queueId) q.queueId = queueId;
  if (cursor) q.cursor = cursor;
  switch (view) {
    case 'mine':
      q.assignedToMe = true;
      break;
    case 'unassigned':
      q.status = 'OPEN';
      break;
    case 'overdue':
      q.overdue = true;
      break;
    default:
      break;
  }
  return q;
}

/** Open the underlying record without mutating the work item. */
function AggregateLink({
  item,
  label,
  canReadRequest,
  canReadClaim,
  canReadReport,
  canReadBatch,
  canReadReimbursement,
  canReadReconciliation,
  canReadFiscal,
}: {
  item: WorkItem;
  label: string;
  canReadRequest: boolean;
  canReadClaim: boolean;
  canReadReport: boolean;
  canReadBatch: boolean;
  canReadReimbursement: boolean;
  canReadReconciliation: boolean;
  canReadFiscal: boolean;
}) {
  const className = 'text-primary text-sm font-medium underline-offset-2 hover:underline';
  if (item.aggregateType === 'FISCAL_MOCK_RESPONSE' && canReadFiscal) {
    return (
      <Link
        to="/fiscal/inbox/$inboxId"
        params={{ inboxId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'SERVICE_REQUEST') {
    if (!canReadRequest) return null;
    return (
      <Link
        to="/requests/$requestId"
        params={{ requestId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'CLAIM') {
    if (!canReadClaim) return null;
    return (
      <Link
        to="/claims/$claimId"
        params={{ claimId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'MEDICAL_REPORT') {
    if (!canReadReport) return null;
    return (
      <Link
        to="/medical-reports/$reportId"
        params={{ reportId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'BATCH' && canReadBatch) {
    return (
      <Link
        to="/billing/batches/$batchId"
        params={{ batchId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'REIMBURSEMENT' && canReadReimbursement) {
    return (
      <Link
        to="/billing/reimbursements/$reimbursementId"
        params={{ reimbursementId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  if (item.aggregateType === 'RECONCILIATION_RUN' && canReadReconciliation) {
    return (
      <Link
        to="/billing/reconciliation/$runId"
        params={{ runId: item.aggregateId }}
        className={className}
        data-testid="work-item-open"
      >
        {label}
      </Link>
    );
  }
  return null;
}

/**
 * The list an operator opens in the morning: what is waiting, what is mine, what is late.
 * Dense and boring on purpose — it is read for hours (DESIGN.md). Claiming is one click,
 * and a claim somebody else won says who has it rather than failing silently. Lateness is
 * judged by the item's own `dueAt`, never recomputed from the queue's SLA today.
 */
export function WorklistPage() {
  const { t, i18n } = useTranslation();
  const copy = worklistCopy(i18n.resolvedLanguage ?? i18n.language);
  const wide = useMinWidth(1024);
  const toast = useToast();
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/worklist' });
  const view: WorklistView = search.view ?? 'mine';
  const canClaim = usePermission('worklist.claim');
  const canReassign = usePermission('worklist.reassign');
  const canReadRequest = usePermission('service_request.read');
  const canReadClaim = usePermission('claim.read');
  const canReadReport = usePermission('health.medical_report.review');
  const canReadBatch = usePermission('invoice.read');
  const canReadReimbursement = usePermission('claim.financial.review');
  const canReadReconciliation = usePermission('report.read');
  const canReadFiscalDocument = usePermission('fiscal.edocument.read');
  const canManageFiscalMock = usePermission('fiscal.mock.manage');
  const canReadSettlement = usePermission('settlement.read');
  const myActorId = useSession((session) => session.me?.actorId);
  const label = useActorLabel();
  const [trail, setTrail] = useState<string[]>([]);
  const [lost, setLost] = useState<{ id: string; assignee: string } | null>(null);
  const [completing, setCompleting] = useState<WorkItem | null>(null);
  const [reassigning, setReassigning] = useState<WorkItem | null>(null);
  const [recovering, setRecovering] = useState<WorkItem | null>(null);
  const [acknowledging, setAcknowledging] = useState<WorkItem | null>(null);
  const [outcome, setOutcome] = useState('');
  const [comment, setComment] = useState('');
  const [assignee, setAssignee] = useState('');
  const [reasonCode, setReasonCode] = useState('');
  const [reasonText, setReasonText] = useState('');

  const queues = useWorkQueues();
  const items = useWorkItems(queryFor(view, search.queueId, search.cursor));
  const commands = useWorkItemCommands();
  // Read once per mount: lateness is a fact about the row, and a re-render must not move it.
  const [now] = useState(() => Date.now());

  const queueName = (id: string) => queues.data?.find((q) => q.id === id)?.name ?? id;

  function setView(next: WorklistView) {
    setTrail([]);
    setLost(null);
    void navigate({
      to: '/worklist',
      search: { view: next, ...(search.queueId ? { queueId: search.queueId } : {}) },
    });
  }

  function setQueue(queueId: string) {
    setTrail([]);
    void navigate({ to: '/worklist', search: { view, ...(queueId ? { queueId } : {}) } });
  }

  async function claim(item: WorkItem, etag: string) {
    setLost(null);
    try {
      await commands.claim.mutateAsync({ id: item.id, etag });
      toast.notify({ tone: 'success', title: t('worklist.status.CLAIMED') });
    } catch (err) {
      const problem = problemOf(err);
      if (err instanceof ApiError && problem.code === 'WORK_ITEM_ALREADY_CLAIMED') {
        // The server names the holder in the refusal; the screen owes the operator that.
        const winner = claimWinner(problem);
        setLost({ id: item.id, assignee: label(winner.actorId, winner.displayName) });
      }
    }
  }

  async function submitComplete(event: FormEvent) {
    event.preventDefault();
    if (!completing || !outcome.trim()) return;
    await commands.complete.mutateAsync({
      id: completing.id,
      etag: etagOf(completing.rowVersion),
      body: { outcomeCode: outcome.trim(), ...(comment.trim() ? { comment: comment.trim() } : {}) },
    });
    setCompleting(null);
    setOutcome('');
    setComment('');
  }

  async function submitReassign(event: FormEvent) {
    event.preventDefault();
    if (!reassigning || !assignee.trim()) return;
    await commands.reassign.mutateAsync({
      id: reassigning.id,
      etag: etagOf(reassigning.rowVersion),
      body: { assigneeActorId: assignee.trim() },
    });
    setReassigning(null);
    setAssignee('');
  }

  async function submitRecover(event: FormEvent) {
    event.preventDefault();
    if (!recovering || !assignee.trim() || !reasonCode.trim()) return;
    try {
      await commands.recover.mutateAsync({
        id: recovering.id,
        etag: etagOf(recovering.rowVersion),
        body: {
          assigneeActorId: assignee.trim(),
          reasonCode: reasonCode.trim().toUpperCase(),
          ...(reasonText.trim() ? { reasonText: reasonText.trim() } : {}),
        },
      });
      setRecovering(null);
      setAssignee('');
      setReasonCode('');
      setReasonText('');
      toast.notify({ tone: 'success', title: copy.recovered });
    } catch {
      /* The dialog keeps the server problem and entered evidence visible. */
    }
  }

  async function submitAcknowledge(event: FormEvent) {
    event.preventDefault();
    if (!acknowledging || !reasonCode.trim() || !reasonText.trim()) return;
    try {
      await commands.acknowledgeReconciliation.mutateAsync({
        id: acknowledging.id,
        etag: etagOf(acknowledging.rowVersion),
        body: { reasonCode: reasonCode.trim().toUpperCase(), reasonText: reasonText.trim() },
      });
      setAcknowledging(null);
      setReasonCode('');
      setReasonText('');
      toast.notify({ tone: 'success', title: copy.acknowledged });
    } catch {
      /* The dialog keeps the server problem and entered evidence visible. */
    }
  }

  const rows: WorkItem[] = items.data?.items ?? [];

  const knownAssignees = recovering
    ? Array.from(
        new Map(
          [
            ...(myActorId ? [{ actorId: myActorId, displayName: t('worklist.me') }] : []),
            ...rows
              .filter((item) => item.queueId === recovering.queueId && item.assigneeActorId)
              .map((item) => ({
                actorId: item.assigneeActorId!,
                displayName: label(item.assigneeActorId, item.assigneeDisplayName),
              })),
          ].map((actor) => [actor.actorId, actor]),
        ).values(),
      )
    : [];

  function inspectLink(item: WorkItem) {
    return (
      <AggregateLink
        item={item}
        label={copy.inspect}
        canReadRequest={canReadRequest}
        canReadClaim={canReadClaim}
        canReadReport={canReadReport}
        canReadBatch={canReadBatch}
        canReadReimbursement={canReadReimbursement}
        canReadReconciliation={canReadReconciliation}
        canReadFiscal={canReadFiscalDocument && canManageFiscalMock}
      />
    );
  }

  function itemActions(item: WorkItem) {
    const open = item.status === 'OPEN';
    const canReassignItem = item.status === 'OPEN' || item.status === 'CLAIMED';
    const mine =
      item.status === 'CLAIMED' &&
      label(item.assigneeActorId, item.assigneeDisplayName) === t('worklist.me');
    return (
      <div className="flex flex-wrap items-center gap-1.5">
        {inspectLink(item)}
        {item.status === 'ESCALATED' ? (
          <span className="text-fg-muted text-xs">{copy.escalatedActionsUnavailable}</span>
        ) : null}
        {canClaim && open ? (
          <Button
            size="sm"
            onClick={() => void claim(item, etagOf(item.rowVersion))}
            loading={commands.claim.isPending && commands.claim.variables?.id === item.id}
          >
            {t('worklist.claim')}
          </Button>
        ) : null}
        {canClaim && mine ? (
          <>
            <Button
              size="sm"
              variant="secondary"
              onClick={() =>
                commands.release.mutate({ id: item.id, etag: etagOf(item.rowVersion) })
              }
            >
              {t('worklist.release')}
            </Button>
            {!['BATCH', 'REIMBURSEMENT', 'MEDICAL_REPORT', 'RECONCILIATION_RUN'].includes(
              item.aggregateType,
            ) ? (
              <Button size="sm" variant="secondary" onClick={() => setCompleting(item)}>
                {t('worklist.complete')}
              </Button>
            ) : null}
          </>
        ) : null}
        {canReassign && canReassignItem ? (
          <Button size="sm" variant="ghost" onClick={() => setReassigning(item)}>
            {t('worklist.reassign')}
          </Button>
        ) : null}
        {canReassign && item.status === 'ESCALATED' ? (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              setAssignee(myActorId ?? '');
              setReasonCode('');
              setReasonText('');
              setRecovering(item);
            }}
          >
            {copy.recover}
          </Button>
        ) : null}
        {canReassign &&
        canReadReconciliation &&
        canReadSettlement &&
        item.aggregateType === 'RECONCILIATION_RUN' &&
        (item.status === 'OPEN' || item.status === 'CLAIMED' || item.status === 'ESCALATED') ? (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              setReasonCode('');
              setReasonText('');
              setAcknowledging(item);
            }}
          >
            {copy.acknowledge}
          </Button>
        ) : null}
      </div>
    );
  }

  function itemLate(item: WorkItem) {
    return (
      Boolean(item.dueAt) &&
      (item.clockKind === 'SYNTHETIC_MAILBOX'
        ? item.syntheticOverdue === true
        : new Date(item.dueAt!).getTime() < now) &&
      (item.status === 'OPEN' || item.status === 'CLAIMED' || item.status === 'ESCALATED')
    );
  }

  function dueLabel(item: WorkItem) {
    const late = itemLate(item);
    return item.dueAt ? (
      <span className={late ? 'text-danger font-medium' : undefined}>
        {formatDateTime(item.dueAt)}
        {item.clockKind === 'SYNTHETIC_MAILBOX' ? ` · ${copy.simulatorClock}` : ''}
        {late ? ` · ${t('worklist.overdue')}` : ''}
      </span>
    ) : (
      <span className="text-fg-muted">{t('common.none')}</span>
    );
  }

  function taskSummary(item: WorkItem) {
    return (
      <div className="min-w-0">
        <p className="text-fg font-medium break-words">{item.title}</p>
        <p className="text-fg-muted mt-1 text-xs break-words">
          {queueName(item.queueId)} · {copy.priority} {item.priority}
        </p>
        {item.escalatedFromQueueId ? (
          <p className="text-fg-muted mt-0.5 text-xs break-words">
            {t('worklist.escalatedFrom', { queue: queueName(item.escalatedFromQueueId) })}
          </p>
        ) : null}
      </div>
    );
  }

  return (
    <>
      <PageHeader title={t('worklist.title')} description={t('worklist.intro')} />

      <p className="text-fg-muted mb-3 text-sm">{copy.viewHint}</p>
      <div className="mb-4 flex min-w-0 flex-wrap items-end gap-3">
        <nav
          aria-label={t('worklist.title')}
          className="border-line flex max-w-full flex-wrap border-b"
        >
          {VIEWS.map((v) => (
            <button
              key={v}
              type="button"
              onClick={() => setView(v)}
              aria-current={view === v ? 'page' : undefined}
              className={
                view === v
                  ? 'border-primary text-fg -mb-px border-b-2 px-3 py-2 text-sm font-medium'
                  : 'text-fg-muted hover:text-fg -mb-px border-b-2 border-transparent px-3 py-2 text-sm'
              }
            >
              {t(`worklist.tabs.${v}`)}
            </button>
          ))}
        </nav>
        <label className="grid w-full gap-1 text-sm sm:ml-auto sm:w-auto">
          <span className="font-medium">{copy.queueFilter}</span>
          <Select
            name="queueId"
            value={search.queueId ?? ''}
            onChange={(e) => setQueue(e.target.value)}
            placeholder={t('requests.filters.all')}
            options={(queues.data ?? []).map((q) => ({ value: q.id, label: q.name }))}
            className="w-full sm:w-56"
          />
        </label>
      </div>

      <ProblemAlert
        page
        problem={items.error ? problemOf(items.error) : null}
        className="mb-4"
        actions={
          <Button size="sm" variant="secondary" onClick={() => void items.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
      <ProblemAlert
        problem={
          commands.claim.error && !(lost && commands.claim.error instanceof ApiError)
            ? problemOf(commands.claim.error)
            : null
        }
        className="mb-4"
      />
      <ProblemAlert
        problem={commands.release.error ? problemOf(commands.release.error) : null}
        className="mb-4"
      />
      {lost ? (
        <p role="status" className="bg-info-soft border-info/40 mb-4 rounded-md border p-3 text-sm">
          {t('worklist.lostClaim', { assignee: lost.assignee })}
        </p>
      ) : null}

      {items.isPending && !items.isPlaceholderData ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : items.isError ? null : rows.length === 0 && !items.isPlaceholderData ? (
        <div className="border-line bg-surface-raised rounded-xl border p-5">
          <EmptyState
            title={
              search.queueId
                ? t('worklist.empty')
                : view === 'mine'
                  ? copy.emptyMine
                  : view === 'unassigned'
                    ? copy.emptyUnassigned
                    : view === 'overdue'
                      ? copy.emptyOverdue
                      : copy.emptyAll
            }
          />
          <div className="mt-3 flex flex-wrap justify-center gap-2">
            {view === 'mine' && canClaim ? (
              <Button size="sm" variant="secondary" onClick={() => setView('unassigned')}>
                {copy.showUnassigned}
              </Button>
            ) : null}
            {search.queueId ? (
              <Button size="sm" variant="secondary" onClick={() => setQueue('')}>
                {copy.clearQueue}
              </Button>
            ) : null}
          </div>
        </div>
      ) : (
        <>
          {wide ? (
            <Table aria-busy={items.isFetching || undefined} data-testid="worklist-table">
              <THead>
                <TR>
                  <TH>{t('worklist.columns.title')}</TH>
                  <TH>{t('worklist.columns.status')}</TH>
                  <TH>
                    <span className="inline-flex items-center gap-1.5">
                      {t('worklist.columns.dueAt')}
                      <HelpHint term="sla" />
                    </span>
                  </TH>
                  <TH>{t('worklist.columns.assignee')}</TH>
                  <TH>{t('common.actions')}</TH>
                </TR>
              </THead>
              <TBody>
                {!items.isPlaceholderData &&
                  rows.map((item) => (
                    <TR
                      key={item.id}
                      data-work-id={item.id}
                      data-late={itemLate(item) || undefined}
                      data-testid="worklist-row"
                    >
                      <TD className="min-w-0 max-w-72">{taskSummary(item)}</TD>
                      <TD>
                        <Badge tone={itemTone(item.status)}>
                          {t(`worklist.status.${item.status}`)}
                        </Badge>
                      </TD>
                      <TD>{dueLabel(item)}</TD>
                      <TD>
                        {item.assigneeActorId ? (
                          label(item.assigneeActorId, item.assigneeDisplayName)
                        ) : (
                          <span className="text-fg-muted">{t('worklist.unassigned')}</span>
                        )}
                      </TD>
                      <TD>{itemActions(item)}</TD>
                    </TR>
                  ))}
              </TBody>
            </Table>
          ) : (
            <ul className="grid min-w-0 gap-3" data-testid="worklist-cards">
              {!items.isPlaceholderData &&
                rows.map((item) => (
                  <li
                    key={item.id}
                    className="border-line bg-surface-raised min-w-0 rounded-xl border p-4"
                    data-work-id={item.id}
                    data-late={itemLate(item) || undefined}
                    data-testid="worklist-card"
                  >
                    <div className="flex min-w-0 items-start justify-between gap-2">
                      {taskSummary(item)}
                      <Badge tone={itemTone(item.status)}>
                        {t(`worklist.status.${item.status}`)}
                      </Badge>
                    </div>
                    <dl className="mt-3 grid min-w-0 gap-2 text-sm">
                      <div className="flex min-w-0 justify-between gap-2">
                        <dt className="text-fg-muted">{t('worklist.columns.dueAt')}</dt>
                        <dd className="min-w-0 text-right break-words">{dueLabel(item)}</dd>
                      </div>
                      <div className="flex min-w-0 justify-between gap-2">
                        <dt className="text-fg-muted">{t('worklist.columns.assignee')}</dt>
                        <dd className="min-w-0 text-right break-words">
                          {item.assigneeActorId
                            ? label(item.assigneeActorId, item.assigneeDisplayName)
                            : t('worklist.unassigned')}
                        </dd>
                      </div>
                    </dl>
                    <div className="border-line mt-3 border-t pt-3">{itemActions(item)}</div>
                  </li>
                ))}
            </ul>
          )}
          {items.isPlaceholderData ? (
            <div className="text-fg-muted flex items-center gap-2 p-4 text-sm" aria-busy="true">
              <Spinner /> {t('common.loading')}
            </div>
          ) : (
            <nav className="mt-3 flex items-center justify-between text-sm" aria-label="Sayfalama">
              <span className="text-fg-muted">
                {t('organizations.page', { n: trail.length + 1 })}
              </span>
              <div className="flex gap-2">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={trail.length === 0}
                  onClick={() => {
                    const previous = trail[trail.length - 1];
                    setTrail((rest) => rest.slice(0, -1));
                    const { cursor: _cursor, ...others } = search;
                    void navigate({
                      to: '/worklist',
                      search: previous ? { ...others, cursor: previous } : others,
                    });
                  }}
                >
                  {t('organizations.prevPage')}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={!items.data?.nextCursor}
                  onClick={() => {
                    const next = items.data?.nextCursor;
                    if (!next) return;
                    setTrail((previous) => [...previous, search.cursor ?? '']);
                    void navigate({ to: '/worklist', search: { ...search, cursor: next } });
                  }}
                >
                  {t('organizations.nextPage')}
                </Button>
              </div>
            </nav>
          )}
        </>
      )}

      <Dialog
        open={completing !== null}
        onOpenChange={(open) => {
          if (!open) setCompleting(null);
        }}
        title={t('worklist.complete')}
        description={completing?.title}
      >
        <form onSubmit={submitComplete} className="grid gap-4" noValidate>
          <ProblemAlert
            problem={commands.complete.error ? problemOf(commands.complete.error) : null}
          />
          <FormField
            label={t('requests.reasonCode')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              name="outcomeCode"
              value={outcome}
              onChange={(e) => setOutcome(e.target.value.toUpperCase())}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
            />
          </FormField>
          <FormField label={t('worklist.comments.add')}>
            <Textarea
              name="comment"
              rows={3}
              value={comment}
              onChange={(e) => setComment(e.target.value)}
            />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setCompleting(null)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" loading={commands.complete.isPending} disabled={!outcome.trim()}>
              {t('worklist.complete')}
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog
        open={reassigning !== null}
        onOpenChange={(open) => {
          if (!open) setReassigning(null);
        }}
        title={t('worklist.reassign')}
        description={reassigning?.title}
      >
        <form onSubmit={submitReassign} className="grid gap-4" noValidate>
          <ProblemAlert
            problem={commands.reassign.error ? problemOf(commands.reassign.error) : null}
          />
          <FormField
            label={t('worklist.columns.assignee')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              name="assigneeActorId"
              value={assignee}
              onChange={(e) => setAssignee(e.target.value)}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
            />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setReassigning(null)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" loading={commands.reassign.isPending} disabled={!assignee.trim()}>
              {t('worklist.reassign')}
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog
        open={recovering !== null}
        onOpenChange={(open) => {
          if (!open) setRecovering(null);
        }}
        title={copy.recover}
        description={recovering?.title}
      >
        <form onSubmit={submitRecover} className="grid gap-4" noValidate>
          <p className="text-fg-muted text-sm">{copy.recoverHint}</p>
          <ProblemAlert
            problem={commands.recover.error ? problemOf(commands.recover.error) : null}
          />
          <FormField label={copy.knownAssignee} required requiredLabel={t('common.requiredMark')}>
            <Select
              name="knownAssignee"
              value={knownAssignees.some((actor) => actor.actorId === assignee) ? assignee : ''}
              onChange={(event) => setAssignee(event.target.value)}
              options={knownAssignees.map((actor) => ({
                value: actor.actorId,
                label: actor.displayName,
              }))}
              placeholder={copy.otherAssignee}
            />
          </FormField>
          {!knownAssignees.some((actor) => actor.actorId === assignee) ? (
            <FormField
              label={copy.assigneeActorId}
              required
              requiredLabel={t('common.requiredMark')}
            >
              <Input
                name="assigneeActorId"
                value={assignee}
                onChange={(e) => setAssignee(e.target.value)}
                autoComplete="off"
              />
            </FormField>
          ) : null}
          <FormField label={copy.reasonCode} required requiredLabel={t('common.requiredMark')}>
            <Input
              name="reasonCode"
              value={reasonCode}
              onChange={(e) => setReasonCode(e.target.value.toUpperCase())}
              autoComplete="off"
            />
          </FormField>
          <FormField label={copy.reasonText}>
            <Textarea
              name="reasonText"
              rows={3}
              value={reasonText}
              onChange={(e) => setReasonText(e.target.value)}
            />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setRecovering(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              loading={commands.recover.isPending}
              disabled={!assignee.trim() || !reasonCode.trim()}
            >
              {copy.recover}
            </Button>
          </div>
        </form>
      </Dialog>

      <Dialog
        open={acknowledging !== null}
        onOpenChange={(open) => {
          if (!open) setAcknowledging(null);
        }}
        title={copy.acknowledge}
        description={acknowledging?.title}
      >
        <form onSubmit={submitAcknowledge} className="grid gap-4" noValidate>
          <p className="text-fg-muted text-sm">{copy.acknowledgeHint}</p>
          <ProblemAlert
            problem={
              commands.acknowledgeReconciliation.error
                ? problemOf(commands.acknowledgeReconciliation.error)
                : null
            }
          />
          <FormField label={copy.reasonCode} required requiredLabel={t('common.requiredMark')}>
            <Input
              name="reasonCode"
              value={reasonCode}
              onChange={(e) => setReasonCode(e.target.value.toUpperCase())}
              autoComplete="off"
            />
          </FormField>
          <FormField label={copy.reasonText} required requiredLabel={t('common.requiredMark')}>
            <Textarea
              name="reasonText"
              rows={3}
              value={reasonText}
              onChange={(e) => setReasonText(e.target.value)}
            />
          </FormField>
          <div className="flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={() => setAcknowledging(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              loading={commands.acknowledgeReconciliation.isPending}
              disabled={!reasonCode.trim() || !reasonText.trim()}
            >
              {copy.acknowledge}
            </Button>
          </div>
        </form>
      </Dialog>
    </>
  );
}
