import { ApiError, type HealthAccessEvent } from '@kapsora/api-client';
import { useSession } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  ProblemAlert,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  useMinWidth,
} from '@kapsora/ui';

import { directoryContextKey } from '../api';
import { problemOf } from '../problems';
import { useActorLabel } from '../worklist/queries';
import { usePersonAccessLog } from './accessLogQuery';

/** Discard accumulated history as soon as the person or authorization context changes. */
export function AccessLogTab({ personId }: { personId: string }) {
  const { t } = useTranslation();
  const context = useSession(directoryContextKey);
  const canAudit = useSession(
    (s) =>
      s.status === 'authenticated' && (s.activeTenant?.permissions.includes('audit.read') ?? false),
  );
  if (!canAudit) return <p>{t('problems.PERMISSION_DENIED')}</p>;
  return <PersonAccessLog key={`${context}:${personId}`} personId={personId} />;
}

function PersonAccessLog({ personId }: { personId: string }) {
  const { t } = useTranslation();
  const wide = useMinWidth(768);
  const actorLabel = useActorLabel();
  const query = usePersonAccessLog(personId);
  const lastCursor = query.data?.pages.at(-1)?.nextCursor;
  const stalled = !!lastCursor && !query.hasNextPage;
  const denied =
    query.error instanceof ApiError && (query.error.status === 401 || query.error.status === 403);
  const rows: HealthAccessEvent[] = [];
  const seen = new Set<string>();
  if (!denied)
    for (const page of query.data?.pages ?? [])
      for (const event of page.items) {
        if (seen.has(event.id)) continue;
        seen.add(event.id);
        rows.push(event);
      }
  const outcome = (event: HealthAccessEvent) => (
    <Badge tone={event.outcome === 'DENIED' ? 'danger' : 'success'}>
      {t(`people.accessLog.outcome.${event.outcome}`)}
    </Badge>
  );
  const purpose = (event: HealthAccessEvent) =>
    event.purposeCode
      ? t(`review.purpose.codes.${event.purposeCode}`, { defaultValue: event.purposeCode })
      : '—';

  if (denied) return <p>{t('problems.PERMISSION_DENIED')}</p>;
  if (query.isPending)
    return (
      <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
        <Spinner /> {t('common.loading')}
      </div>
    );
  if (query.isError && rows.length === 0)
    return (
      <div className="grid justify-items-start gap-2">
        <ProblemAlert problem={problemOf(query.error)} />
        <Button type="button" variant="secondary" onClick={() => void query.refetch()}>
          {t('people.accessLog.retry')}
        </Button>
      </div>
    );

  return (
    <div className="grid gap-3" data-testid="access-log-tab">
      <p className="text-fg-muted text-sm">{t('people.accessLog.intro')}</p>
      {rows.length === 0 ? (
        <p className="text-fg-muted text-sm">{t('people.accessLog.empty')}</p>
      ) : wide ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="access-log">
            <THead>
              <TR>
                <TH>{t('people.accessLog.columns.at')}</TH>
                <TH>{t('people.accessLog.columns.outcome')}</TH>
                <TH>{t('people.accessLog.columns.actor')}</TH>
                <TH>{t('people.accessLog.columns.resource')}</TH>
                <TH>{t('people.accessLog.columns.access')}</TH>
                <TH>{t('people.accessLog.columns.purpose')}</TH>
                <TH>{t('people.accessLog.columns.reason')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((event) => (
                <TR key={event.id} data-testid="access-log-row" data-outcome={event.outcome}>
                  <TD className="whitespace-nowrap">{formatDateTime(event.occurredAt)}</TD>
                  <TD>{outcome(event)}</TD>
                  <TD>{actorLabel(event.actorId)}</TD>
                  <TD className="font-mono">{event.resourceType}</TD>
                  <TD>{t(`people.accessLog.access.${event.accessType}`)}</TD>
                  <TD>{purpose(event)}</TD>
                  <TD className="break-words">{event.reasonText ?? '—'}</TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      ) : (
        <ul className="grid gap-2">
          {rows.map((event) => (
            <li
              key={event.id}
              data-testid="access-log-row"
              data-outcome={event.outcome}
              className="bg-surface-raised border-line grid gap-2 rounded-lg border p-3 text-sm"
            >
              <div className="flex items-baseline justify-between gap-2">
                <span>{formatDateTime(event.occurredAt)}</span>
                {outcome(event)}
              </div>
              <p>
                {t('people.accessLog.columns.actor')}: {actorLabel(event.actorId)}
              </p>
              <p className="min-w-0 break-all">
                {t('people.accessLog.columns.resource')}: {event.resourceType}
              </p>
              <p>
                {t('people.accessLog.columns.access')}:{' '}
                {t(`people.accessLog.access.${event.accessType}`)}
              </p>
              <p>
                {t('people.accessLog.columns.purpose')}: {purpose(event)}
              </p>
              <p className="min-w-0 break-all">
                {t('people.accessLog.columns.reason')}: {event.reasonText ?? '—'}
              </p>
            </li>
          ))}
        </ul>
      )}
      {query.isFetchNextPageError && (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(query.error)} />
          <Button
            type="button"
            variant="secondary"
            onClick={() => void query.fetchNextPage()}
            data-testid="access-log-retry"
          >
            {t('people.accessLog.retry')}
          </Button>
        </div>
      )}
      {query.isRefetchError && !query.isFetchNextPageError && (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(query.error)} />
          <Button
            type="button"
            variant="secondary"
            onClick={() => void query.refetch()}
            data-testid="access-log-retry"
          >
            {t('people.accessLog.retry')}
          </Button>
        </div>
      )}
      {stalled && !query.isError && (
        <div className="grid justify-items-start gap-2">
          <p className="text-fg-muted text-sm">{t('people.accessLog.stalled')}</p>
          <Button
            type="button"
            variant="secondary"
            onClick={() => void query.refetch()}
            data-testid="access-log-retry"
          >
            {t('people.accessLog.retry')}
          </Button>
        </div>
      )}
      {query.hasNextPage && !query.isError ? (
        <Button
          type="button"
          variant="secondary"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
          data-testid="access-log-load-older"
        >
          {query.isFetchingNextPage ? t('common.loading') : t('people.accessLog.loadOlder')}
        </Button>
      ) : !query.isError && !stalled ? (
        <p className="text-fg-muted text-sm" data-testid="access-log-end">
          {t('people.accessLog.end')}
        </p>
      ) : null}
    </div>
  );
}
