import { randomId, type FiscalMockEntry } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, useTranslation } from '@kapsora/i18n';
import { Button, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

export function MockMailboxClockSection({
  mailboxId,
  entries,
}: {
  mailboxId: string;
  entries: FiscalMockEntry[];
}) {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canManage = usePermission('fiscal.mock.manage');
  const canRead = usePermission('fiscal.edocument.read');
  const canImport = usePermission('fiscal.edocument.import');
  const canAdvance = canManage && canRead && canImport;
  const scope = `${tenantId}:${context}:${mailboxId}`;
  const liveScope = useRef<string | null>(scope);
  useEffect(() => {
    liveScope.current = scope;
    return () => {
      liveScope.current = null;
    };
  }, [scope]);
  const client = useQueryClient();
  const [expanded, setExpanded] = useState(false);
  const [selectedState, setSelectedState] = useState<{ scope: string; id: string } | null>(null);
  const selectedInboxId = selectedState?.scope === scope ? selectedState.id : '';
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [stale, setStale] = useState(false);
  const pending = useRef<{ target: string; key: string } | null>(null);
  const clockKey = ['fiscal-mock-clock', tenantId, context, mailboxId];
  const clock = useQuery({
    queryKey: clockKey,
    queryFn: () => ops.fiscalMock.clock(tenantId, mailboxId),
    enabled: expanded && canManage && canRead,
    retry: false,
    staleTime: 0,
  });
  const timeline = useQuery({
    queryKey: ['fiscal-mock-response-sla', tenantId, context, selectedInboxId],
    queryFn: () => ops.fiscalResponse.timeline(tenantId, selectedInboxId),
    enabled: expanded && canManage && canRead && Boolean(selectedInboxId),
    retry: false,
  });
  const accessLost =
    Boolean(error && [403, 404].includes(problemOf(error).status)) ||
    (clock.isError && [403, 404].includes(problemOf(clock.error).status)) ||
    (timeline.isError && [403, 404].includes(problemOf(timeline.error).status));
  const view = accessLost ? undefined : clock.data?.data;
  const base = view?.advancedTo ?? view?.effectiveAt;
  const advanceable = (to: string | undefined) =>
    Boolean(
      canAdvance &&
      !busy &&
      !stale &&
      !accessLost &&
      clock.data?.etag &&
      view?.rowVersion &&
      to &&
      base &&
      Date.parse(to) > Date.parse(base) &&
      Date.parse(to) <= Date.parse(base) + 30 * 24 * 60 * 60 * 1000,
    );

  async function advance(to: string) {
    if (!advanceable(to) || !clock.data?.etag) return;
    const key = pending.current?.target === to ? pending.current.key : randomId();
    pending.current = { target: to, key };
    setBusy(true);
    setError(null);
    try {
      const result = await ops.fiscalMock.advanceClock(
        tenantId,
        mailboxId,
        clock.data.etag,
        key,
        to,
      );
      if (liveScope.current !== scope) return;
      pending.current = null;
      client.setQueryData(clockKey, result);
      void client.invalidateQueries({ queryKey: ['fiscal-mock-response-sla', tenantId, context] });
    } catch (cause) {
      if (liveScope.current !== scope) return;
      const status = problemOf(cause).status;
      setError(cause);
      if (status) pending.current = null;
      if ([409, 412].includes(status)) {
        setStale(true);
        void clock.refetch();
      }
    } finally {
      if (liveScope.current === scope) setBusy(false);
    }
  }

  if (!canManage || !canRead) return null;
  return (
    <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4 text-sm">
      <Button
        size="sm"
        variant="secondary"
        className="justify-self-start"
        onClick={() => setExpanded((value) => !value)}
      >
        {expanded ? t('fiscalClock.close') : t('fiscalClock.open')}
      </Button>
      {expanded ? (
        <>
          <p className="text-fg-muted">{t('fiscalClock.intro')}</p>
          {clock.isPending ? <Spinner /> : null}
          {clock.isError ? <ProblemAlert problem={problemOf(clock.error)} /> : null}
          {error ? <ProblemAlert problem={problemOf(error)} /> : null}
          {view ? (
            <>
              <p>{t('fiscalClock.wallUtc', { date: formatDateTime(view.currentUtc) })}</p>
              <p>{t('fiscalClock.effectiveAt', { date: formatDateTime(view.effectiveAt) })}</p>
            </>
          ) : null}
          {view?.rowVersion === 0 ? (
            <p className="text-fg-muted">{t('fiscalClock.noCommercialSource')}</p>
          ) : null}
          {stale ? (
            <p role="alert" className="text-danger">
              {t('fiscalClock.stale')}
            </p>
          ) : null}
          {canAdvance && view && view.rowVersion > 0 ? (
            <>
              <Select
                aria-label={t('fiscalClock.source')}
                value={selectedInboxId}
                placeholder={t('fiscalClock.chooseSource')}
                options={entries
                  .filter((entry) => Boolean(entry.inboxId))
                  .map((entry) => ({
                    value: entry.inboxId!,
                    label: t('fiscalClock.sourceNumber', { count: entry.sequence }),
                  }))}
                onChange={(event) => setSelectedState({ scope, id: event.target.value })}
              />
              {timeline.isError ? <ProblemAlert problem={problemOf(timeline.error)} /> : null}
              {timeline.data ? (
                <>
                  <p>
                    {t('fiscalClock.reminder', {
                      date: formatDateTime(timeline.data.data.reminderAt),
                    })}
                  </p>
                  <p>
                    {t('fiscalClock.deadline', { date: formatDateTime(timeline.data.data.dueAt) })}
                  </p>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={!advanceable(timeline.data.data.reminderAt)}
                      onClick={() => void advance(timeline.data!.data.reminderAt)}
                    >
                      {t('fiscalClock.advanceReminder')}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={!advanceable(timeline.data.data.dueAt)}
                      onClick={() => void advance(timeline.data!.data.dueAt)}
                    >
                      {t('fiscalClock.advanceDeadline')}
                    </Button>
                  </div>
                </>
              ) : null}
              {stale ? (
                <Button
                  size="sm"
                  variant="secondary"
                  className="justify-self-start"
                  onClick={() => {
                    setStale(false);
                    setError(null);
                    void clock.refetch();
                    void timeline.refetch();
                  }}
                >
                  {t('fiscalClock.reload')}
                </Button>
              ) : null}
            </>
          ) : !canAdvance ? (
            <p className="text-fg-muted">{t('fiscalClock.readOnly')}</p>
          ) : null}
        </>
      ) : null}
    </section>
  );
}
