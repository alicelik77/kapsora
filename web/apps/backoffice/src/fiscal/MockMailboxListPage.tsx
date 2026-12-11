import { randomId } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { Button, PageHeader, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

export function MockMailboxListPage() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canManage = usePermission('fiscal.mock.manage');
  const canImport = usePermission('fiscal.edocument.import');
  const canProviderRead = usePermission('provider.read');
  const canCreate = canManage && canImport && canProviderRead;
  const client = useQueryClient();
  const navigate = useNavigate();
  const [providerId, setProviderId] = useState('');
  const [cursorState, setCursorState] = useState<{ context: string; cursor: string } | null>(null);
  const cursor = cursorState?.context === context ? cursorState.cursor : undefined;
  const scope = `${tenantId}:${context}`;
  const liveScope = useRef(scope);
  useEffect(() => {
    liveScope.current = scope;
  }, [scope]);
  const [busyScope, setBusyScope] = useState<string | null>(null);
  const busy = busyScope === scope;
  const [errorState, setErrorState] = useState<{ scope: string; error: unknown } | null>(null);
  const error = errorState?.scope === scope ? errorState.error : null;
  const keyRef = useRef<{ providerId: string; key: string } | null>(null);
  const capability = useQuery({
    queryKey: ['fiscal-mock-capability', tenantId, context],
    queryFn: () => ops.fiscalMock.capability(tenantId),
    enabled: canManage,
    retry: false,
  });
  const available = canManage && !capability.isError && capability.data?.enabled === true;
  const mailboxes = useQuery({
    queryKey: ['fiscal-mock-list', tenantId, context, cursor],
    queryFn: () => ops.fiscalMock.list(tenantId, { limit: 20, ...(cursor ? { cursor } : {}) }),
    enabled: available,
    retry: false,
  });
  const providers = useQuery({
    queryKey: ['fiscal-mock-providers', tenantId, context],
    queryFn: () => ops.providers.list(tenantId, { limit: 100 }),
    enabled: available && canCreate,
    retry: false,
  });
  const providerOptions = (providers.isError ? [] : (providers.data?.items ?? [])).filter(
    (provider) => provider.status === 'ACTIVE',
  );
  const selectedProvider = providerOptions.find(
    (provider) => provider.tenantOrganizationId === providerId,
  );
  const rows = available && !mailboxes.isError ? (mailboxes.data?.items ?? []) : [];

  async function createMailbox() {
    if (!canCreate || !available || !selectedProvider || busy) return;
    const key = keyRef.current?.providerId === providerId ? keyRef.current.key : randomId();
    keyRef.current = { providerId, key };
    setBusyScope(scope);
    setErrorState(null);
    try {
      const mailbox = await ops.fiscalMock.create(tenantId, providerId, key);
      if (liveScope.current !== scope) return;
      keyRef.current = null;
      await client.invalidateQueries({ queryKey: ['fiscal-mock-list', tenantId] });
      void navigate({ to: '/fiscal/mock-mailboxes/$mailboxId', params: { mailboxId: mailbox.id } });
    } catch (reason) {
      if (liveScope.current !== scope) return;
      setErrorState({ scope, error: reason });
      if ([403, 404, 409, 412, 422].includes(problemOf(reason).status)) keyRef.current = null;
    } finally {
      setBusyScope((current) => (current === scope ? null : current));
    }
  }

  return (
    <div className="grid min-w-0 gap-4">
      <PageHeader title={t('fiscalMock.title')} description={t('fiscalMock.intro')} />
      <p className="border-warning/30 bg-warning-soft rounded-lg border p-3 text-sm" role="note">
        {t('fiscalMock.syntheticNotice')}
      </p>
      <Link className="text-sm underline" to="/fiscal/inbox">
        {t('fiscalInbox.title')}
      </Link>
      {capability.isPending && canManage ? <Spinner /> : null}
      {!canManage ? <p>{t('fiscalMock.permissionRequired')}</p> : null}
      {capability.isError ? <ProblemAlert problem={problemOf(capability.error)} /> : null}
      {capability.data && !capability.data.enabled ? <p>{t('fiscalMock.unavailable')}</p> : null}
      {available ? (
        <>
          <p className="text-fg-muted text-sm">
            {t('fiscalMock.fixtureVersion', {
              set: capability.data!.fixtureSet,
              version: capability.data!.fixtureVersion,
            })}
          </p>
          {canCreate ? (
            <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
              <h2 className="font-semibold">{t('fiscalMock.createTitle')}</h2>
              <Select
                value={providerId}
                onChange={(event) => {
                  setProviderId(event.target.value);
                  keyRef.current = null;
                  setErrorState(null);
                }}
                aria-label={t('fiscalMock.provider')}
                placeholder={t('fiscalMock.chooseProvider')}
                options={providerOptions.map((provider) => ({
                  value: provider.tenantOrganizationId,
                  label: provider.organizationName,
                }))}
              />
              {providers.isError ? <ProblemAlert problem={problemOf(providers.error)} /> : null}
              {error ? <ProblemAlert problem={problemOf(error)} /> : null}
              <Button
                className="justify-self-start"
                disabled={busy || !selectedProvider || providers.isPending || providers.isError}
                onClick={() => void createMailbox()}
              >
                {busy ? t('fiscalMock.creating') : t('fiscalMock.create')}
              </Button>
            </section>
          ) : (
            <p className="text-fg-muted text-sm">{t('fiscalMock.createPermission')}</p>
          )}
          <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
            <h2 className="font-semibold">{t('fiscalMock.listTitle')}</h2>
            {mailboxes.isPending ? <Spinner /> : null}
            {mailboxes.isError ? <ProblemAlert problem={problemOf(mailboxes.error)} /> : null}
            {!mailboxes.isPending && !mailboxes.isError && rows.length === 0 ? (
              <p>{t('fiscalMock.noMailboxes')}</p>
            ) : null}
            <ul className="grid gap-2">
              {rows.map((mailbox) => (
                <li key={mailbox.id} className="border-line rounded-lg border p-3 text-sm">
                  <Link
                    className="font-medium underline"
                    to="/fiscal/mock-mailboxes/$mailboxId"
                    params={{ mailboxId: mailbox.id }}
                  >
                    {mailbox.providerOrganizationId}
                  </Link>
                  <span className="text-fg-muted ml-2">
                    {t(mailbox.enabled ? 'fiscalMock.enabled' : 'fiscalMock.disabled')} ·{' '}
                    {t('fiscalMock.sequence', { count: mailbox.committedSequence })}
                  </span>
                </li>
              ))}
            </ul>
            {mailboxes.data?.nextCursor && !mailboxes.isError ? (
              <Button
                variant="secondary"
                size="sm"
                className="justify-self-start"
                onClick={() => setCursorState({ context, cursor: mailboxes.data!.nextCursor! })}
              >
                {t('fiscalInbox.next')}
              </Button>
            ) : null}
          </section>
        </>
      ) : null}
    </div>
  );
}
