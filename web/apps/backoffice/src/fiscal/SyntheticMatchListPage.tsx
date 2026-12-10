import { randomId, type FiscalSyntheticMatchCreate } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { Button, PageHeader, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

export function SyntheticMatchListPage() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const canMock = usePermission('fiscal.mock.manage');
  const canRead = usePermission('fiscal.edocument.read');
  const canMatch = usePermission('fiscal.edocument.match');
  const canProviderRead = usePermission('provider.read');
  const allowed = canMock && canRead && canMatch;
  const navigate = useNavigate();
  const scope = `${tenantId}:${context}`;
  const liveScope = useRef<string | null>(scope);
  useEffect(() => {
    liveScope.current = scope;
    return () => {
      liveScope.current = null;
    };
  }, [scope]);
  const [providerId, setProviderId] = useState('');
  const [scenarioKey, setScenarioKey] = useState<FiscalSyntheticMatchCreate['scenarioKey']>(
    'synthetic-match-small-v1',
  );
  const [cursorState, setCursorState] = useState<{ scope: string; cursor: string } | null>(null);
  const cursor = cursorState?.scope === `${scope}:${providerId}` ? cursorState.cursor : undefined;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const keyRef = useRef<{ signature: string; key: string } | null>(null);
  const catalog = useQuery({
    queryKey: ['fiscal-match-catalog', tenantId, context],
    queryFn: () => ops.fiscalMatching.catalog(tenantId),
    enabled: allowed,
    retry: false,
  });
  const providers = useQuery({
    queryKey: ['fiscal-match-providers', tenantId, context],
    queryFn: () => ops.providers.list(tenantId, { limit: 100 }),
    enabled: allowed && canProviderRead,
    retry: false,
  });
  const list = useQuery({
    queryKey: ['fiscal-match-list', tenantId, context, providerId, cursor],
    queryFn: () =>
      ops.fiscalMatching.list(tenantId, providerId, { limit: 20, ...(cursor ? { cursor } : {}) }),
    enabled: allowed && Boolean(providerId) && !catalog.isError,
    retry: false,
  });
  const selectedScenario = catalog.data?.items.find((entry) => entry.key === scenarioKey);
  const selectedProvider = providers.data?.items.find(
    (entry) => entry.tenantOrganizationId === providerId && entry.status === 'ACTIVE',
  );
  const rows = !allowed || list.isError ? [] : (list.data?.items ?? []);

  async function create() {
    if (!allowed || !selectedProvider || !selectedScenario || busy) return;
    const signature = `${scope}:${providerId}:${scenarioKey}`;
    const key = keyRef.current?.signature === signature ? keyRef.current.key : randomId();
    keyRef.current = { signature, key };
    setBusy(true);
    setError(null);
    try {
      const result = await ops.fiscalMatching.create(
        tenantId,
        { providerOrganizationId: providerId, scenarioKey },
        key,
      );
      if (liveScope.current !== scope) return;
      keyRef.current = null;
      void navigate({
        to: '/fiscal/mock-match-cohorts/$cohortId',
        params: { cohortId: result.data.id },
      });
    } catch (cause) {
      if (liveScope.current !== scope) return;
      setError(cause);
      if (problemOf(cause).status) keyRef.current = null;
    } finally {
      if (liveScope.current === scope) setBusy(false);
    }
  }

  return (
    <div className="grid min-w-0 gap-4">
      <PageHeader title={t('fiscalMatch.title')} description={t('fiscalMatch.intro')} />
      <p role="note" className="border-warning/30 bg-warning-soft rounded-lg border p-3 text-sm">
        {t('fiscalMatch.syntheticNotice')}
      </p>
      <Link className="text-sm underline" to="/fiscal/inbox">
        {t('fiscalInbox.title')}
      </Link>
      {!allowed ? <p>{t('fiscalMatch.permissionRequired')}</p> : null}
      {catalog.isPending && allowed ? <Spinner /> : null}
      {catalog.isError ? <ProblemAlert problem={problemOf(catalog.error)} /> : null}
      {allowed && !catalog.isError && catalog.data ? (
        <>
          <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
            <h2 className="font-semibold">{t('fiscalMatch.createTitle')}</h2>
            <Select
              aria-label={t('fiscalMatch.provider')}
              value={providerId}
              placeholder={t('fiscalMatch.chooseProvider')}
              options={(providers.data?.items ?? [])
                .filter((provider) => provider.status === 'ACTIVE')
                .map((provider) => ({
                  value: provider.tenantOrganizationId,
                  label: provider.organizationName,
                }))}
              onChange={(event) => {
                setProviderId(event.target.value);
                setCursorState(null);
                keyRef.current = null;
              }}
            />
            {providers.isError ? <ProblemAlert problem={problemOf(providers.error)} /> : null}
            {!canProviderRead ? (
              <p className="text-fg-muted text-sm">{t('fiscalMatch.providerReadRequired')}</p>
            ) : null}
            <Select
              aria-label={t('fiscalMatch.scenario')}
              value={scenarioKey}
              options={catalog.data.items.map((scenario) => ({
                value: scenario.key,
                label: t(
                  scenario.sourceCount === 4
                    ? 'fiscalMatch.smallScenario'
                    : 'fiscalMatch.largeScenario',
                  { count: scenario.sourceCount },
                ),
              }))}
              onChange={(event) => {
                setScenarioKey(event.target.value as FiscalSyntheticMatchCreate['scenarioKey']);
                keyRef.current = null;
              }}
            />
            {selectedScenario ? (
              <p className="text-fg-muted text-sm">
                {t('fiscalMatch.scenarioSummary', {
                  sources: selectedScenario.sourceCount,
                  targets: selectedScenario.targetCount,
                })}
              </p>
            ) : null}
            {selectedScenario?.sourceCount === 1000 ? (
              <p className="text-fg-muted text-sm">{t('fiscalMatch.largeGuidance')}</p>
            ) : null}
            {error ? <ProblemAlert problem={problemOf(error)} /> : null}
            <Button
              className="justify-self-start"
              disabled={!selectedProvider || !selectedScenario || busy}
              onClick={() => void create()}
            >
              {busy ? t('fiscalMatch.creating') : t('fiscalMatch.create')}
            </Button>
          </section>
          {providerId ? (
            <section className="border-line bg-surface-raised grid gap-3 rounded-xl border p-4">
              <h2 className="font-semibold">{t('fiscalMatch.cohortsTitle')}</h2>
              {list.isPending ? <Spinner /> : null}
              {list.isError ? <ProblemAlert problem={problemOf(list.error)} /> : null}
              {!list.isPending && rows.length === 0 ? (
                <p className="text-fg-muted text-sm">{t('fiscalMatch.noCohorts')}</p>
              ) : null}
              <ul className="grid gap-2">
                {rows.map((cohort) => (
                  <li key={cohort.id} className="border-line rounded-lg border p-3 text-sm">
                    <Link
                      className="font-medium underline"
                      to="/fiscal/mock-match-cohorts/$cohortId"
                      params={{ cohortId: cohort.id }}
                    >
                      {t(
                        cohort.sourceCount === 4
                          ? 'fiscalMatch.smallScenario'
                          : 'fiscalMatch.largeScenario',
                        { count: cohort.sourceCount },
                      )}
                    </Link>
                    <span className="text-fg-muted ml-2">
                      {t(`fiscalMatch.state.${cohort.state}`)} ·{' '}
                      {t('fiscalMatch.progress', {
                        enrolled: cohort.enrolledCount,
                        total: cohort.sourceCount,
                      })}
                    </span>
                  </li>
                ))}
              </ul>
              {list.data?.nextCursor && !list.isError ? (
                <Button
                  size="sm"
                  variant="secondary"
                  className="justify-self-start"
                  onClick={() =>
                    setCursorState({
                      scope: `${scope}:${providerId}`,
                      cursor: list.data!.nextCursor!,
                    })
                  }
                >
                  {t('fiscalMatch.next')}
                </Button>
              ) : null}
            </section>
          ) : null}
        </>
      ) : null}
    </div>
  );
}
