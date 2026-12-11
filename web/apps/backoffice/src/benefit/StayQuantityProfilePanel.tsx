import { randomId, type CreateStayQuantityProfile } from '@kapsora/api-client';
import { usePermission, useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import { Button, Card, FormField, Input, ProblemAlert, Select, StepUpDialog } from '@kapsora/ui';
import { useInfiniteQuery, useQueries, useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type Basis = CreateStayQuantityProfile['basis'];

/** Versioned quantity policy setup; publication requires a different operator on the server. */
export function StayQuantityProfilePanel({ programId }: { programId: string }) {
  const context = useSession(directoryContextKey);
  return <Content key={`${context}:${programId}`} programId={programId} context={context} />;
}

function Content({ programId, context }: { programId: string; context: string }) {
  const { i18n } = useTranslation();
  const tr = i18n.language.startsWith('tr');
  const ops = useOps();
  const tenantId = useTenantId();
  const tenantZone = useSession((state) => state.activeTenant?.tenant.defaultTimeZone ?? '');
  const store = useSessionStore();
  const stepUp = useStepUp();
  const canManageProgram = usePermission('program.manage');
  const canManageSettings = usePermission('platform.tenant_settings.manage');
  const canManage = canManageProgram && canManageSettings;
  const [serviceQ, setServiceQ] = useState('');
  const [service, setService] = useState<{ id: string; name: string; code: string } | null>(null);
  const [basis, setBasis] = useState<Basis>('INCLUSIVE_CIVIL_DAYS');
  const [zone, setZone] = useState(tenantZone);
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [source, setSource] = useState('');
  const [supersedes, setSupersedes] = useState('');
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  const profiles = useQuery({
    queryKey: ['stay-quantity-profiles', context, programId],
    queryFn: () => ops.stayQuantity.list(tenantId, { programId }),
    enabled: canManage,
    retry: false,
  });
  const services = useInfiniteQuery({
    queryKey: ['stay-quantity-service-options', context, serviceQ],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      ops.catalog.listDefinitions(tenantId, {
        domain: 'HEALTH',
        active: true,
        q: serviceQ.trim(),
        limit: 100,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor || undefined,
    enabled: canManage,
    retry: false,
  });
  const options =
    services.data?.pages.flatMap((page) => page.items).filter((item) => item.active) ?? [];
  const chosen =
    service && !options.some((item) => item.id === service.id) ? [service, ...options] : options;
  const missingIDs = [
    ...new Set((profiles.data?.items ?? []).map((row) => row.serviceDefinitionId)),
  ].filter((id) => !chosen.some((item) => item.id === id));
  const missingServices = useQueries({
    queries: missingIDs.map((id) => ({
      queryKey: ['stay-quantity-service-name', context, id],
      queryFn: () => ops.catalog.getDefinition(tenantId, id),
      retry: false,
    })),
  });
  const valid = service && from && (!to || to >= from) && source.trim() && zone.trim();
  async function create() {
    if (!valid || busy) return;
    const snapshot = {
      context,
      tenantId,
      serviceId: service.id,
      basis,
      zone: zone.trim(),
      from,
      to,
      source: source.trim(),
      supersedes,
      key: randomId(),
    };
    setIssue(null);
    setBusy(true);
    try {
      await stepUp.run(() => {
        if (directoryContextKey(store.getState()) !== snapshot.context)
          throw new Error('Authorization context changed');
        return ops.stayQuantity.create(
          snapshot.tenantId,
          {
            programId,
            serviceDefinitionId: snapshot.serviceId,
            basis: snapshot.basis,
            tenantZone: snapshot.zone,
            sourceReference: snapshot.source,
            effectiveFrom: snapshot.from,
            ...(snapshot.to ? { effectiveTo: snapshot.to } : {}),
            ...(snapshot.supersedes ? { supersedesProfileId: snapshot.supersedes } : {}),
          },
          snapshot.key,
        );
      });
      if (directoryContextKey(store.getState()) !== snapshot.context) return;
      setSource('');
      setSupersedes('');
      await profiles.refetch();
    } catch (error) {
      setIssue(error);
    } finally {
      setBusy(false);
    }
  }
  async function publish(id: string, version: number) {
    if (busy) return;
    const snapshot = { context, tenantId, id, version, key: randomId() };
    setIssue(null);
    setBusy(true);
    try {
      await stepUp.run(() => {
        if (directoryContextKey(store.getState()) !== snapshot.context)
          throw new Error('Authorization context changed');
        return ops.stayQuantity.publish(
          snapshot.tenantId,
          snapshot.id,
          snapshot.version,
          snapshot.key,
        );
      });
      if (directoryContextKey(store.getState()) === snapshot.context) await profiles.refetch();
    } catch (error) {
      setIssue(error);
    } finally {
      setBusy(false);
    }
  }
  if (!canManage) return null;
  const byID = new Map(chosen.map((item) => [item.id, `${item.name} (${item.code})`]));
  missingIDs.forEach((id, index) => {
    const item = missingServices[index]?.data?.data;
    if (item) byID.set(id, `${item.name} (${item.code})`);
  });
  return (
    <Card data-testid="stay-quantity-profiles" className="mt-4">
      <h2 className="text-base font-semibold">
        {tr ? 'Yatış hizmet miktarı profilleri' : 'Stay service quantity profiles'}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">
        {tr
          ? 'Fiyatlandırılan hizmet miktarını belirleyen tarihli kural. Hak edişten düşülen miktar ayrıca korunur. Yayın için farklı bir yetkili gerekir.'
          : 'Dated rule for priced service quantity. Entitlement debit remains separate. A different operator publishes the draft.'}
      </p>
      <ProblemAlert
        problem={
          issue
            ? problemOf(issue)
            : profiles.error
              ? problemOf(profiles.error)
              : services.error
                ? problemOf(services.error)
                : null
        }
        className="mt-2"
      />
      <div className="mt-3 grid gap-2">
        {profiles.data?.items.map((row) => (
          <div key={row.id} className="flex flex-wrap items-center gap-3 border-b py-2 text-sm">
            <strong>
              {byID.get(row.serviceDefinitionId) ??
                (tr ? 'Hizmet adı yükleniyor' : 'Loading service name')}
            </strong>
            <span>
              {row.basis === 'INCLUSIVE_CIVIL_DAYS'
                ? tr
                  ? 'Başlangıç ve bitiş dahil takvim günü'
                  : 'Inclusive calendar days'
                : tr
                  ? 'Açık miktar'
                  : 'Explicit quantity'}
            </span>
            <span>
              {formatDate(row.effectiveFrom)} –{' '}
              {row.effectiveTo ? formatDate(row.effectiveTo) : '∞'}
            </span>
            <span>{row.tenantZone}</span>
            <span>
              {row.status} · v{row.versionNo}
            </span>
            <span>{row.sourceReference}</span>
            {row.status === 'DRAFT' ? (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                disabled={busy}
                onClick={() => void publish(row.id, row.rowVersion)}
              >
                {tr ? 'Yayınla' : 'Publish'}
              </Button>
            ) : null}
          </div>
        ))}
        {profiles.isSuccess && profiles.data.items.length === 0 ? (
          <p className="text-fg-muted text-sm">
            {tr
              ? 'Henüz profil yok. Mevcut yatışlar eski tek satırlı hesapla devam eder.'
              : 'No profiles yet. Existing stays retain the legacy single-line calculation.'}
          </p>
        ) : null}
      </div>
      <div className="mt-4 grid max-w-2xl gap-3 border-t pt-4">
        <FormField label={tr ? 'Hizmet ara' : 'Search service'}>
          <Input value={serviceQ} maxLength={120} onChange={(e) => setServiceQ(e.target.value)} />
        </FormField>
        <FormField label={tr ? 'Hizmet' : 'Service'}>
          <Select
            name="quantityService"
            value={service?.id ?? ''}
            placeholder={tr ? 'Seçin' : 'Select'}
            options={chosen.map((item) => ({
              value: item.id,
              label: `${item.name} (${item.code})`,
            }))}
            onChange={(e) => {
              const item = chosen.find((candidate) => candidate.id === e.target.value);
              setService(item ? { id: item.id, name: item.name, code: item.code } : null);
            }}
          />
        </FormField>
        {services.hasNextPage ? (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            disabled={services.isFetchingNextPage}
            onClick={() => void services.fetchNextPage()}
          >
            {tr ? 'Daha fazla hizmet' : 'More services'}
          </Button>
        ) : null}
        <FormField label={tr ? 'Miktar hesabı' : 'Quantity basis'}>
          <Select
            name="quantityBasis"
            value={basis}
            onChange={(e) => setBasis(e.target.value as Basis)}
            options={[
              {
                value: 'INCLUSIVE_CIVIL_DAYS',
                label: tr ? 'Başlangıç ve bitiş dahil takvim günü' : 'Inclusive calendar days',
              },
              { value: 'EXPLICIT_QUANTITY', label: tr ? 'Açık miktar' : 'Explicit quantity' },
            ]}
          />
        </FormField>
        <FormField label={tr ? 'IANA saat dilimi' : 'IANA time zone'}>
          <Input
            value={zone}
            maxLength={100}
            placeholder="Europe/Istanbul"
            onChange={(e) => setZone(e.target.value)}
          />
        </FormField>
        <div className="flex flex-wrap gap-3">
          <FormField label={tr ? 'Geçerli başlangıç' : 'Effective from'}>
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </FormField>
          <FormField label={tr ? 'Geçerli bitiş (isteğe bağlı)' : 'Effective to (optional)'}>
            <Input type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} />
          </FormField>
        </div>
        <FormField
          label={tr ? 'Kaynak belge / karar referansı' : 'Source document / decision reference'}
        >
          <Input value={source} maxLength={400} onChange={(e) => setSource(e.target.value)} />
        </FormField>
        <FormField
          label={tr ? 'Yerine geçtiği profil (isteğe bağlı)' : 'Superseded profile (optional)'}
        >
          <Select
            value={supersedes}
            onChange={(e) => setSupersedes(e.target.value)}
            placeholder={tr ? 'Yok' : 'None'}
            options={(profiles.data?.items ?? [])
              .filter(
                (row) => row.serviceDefinitionId === service?.id && row.status === 'PUBLISHED',
              )
              .map((row) => ({
                value: row.id,
                label: `v${row.versionNo} · ${row.sourceReference}`,
              }))}
          />
        </FormField>
        <Button
          type="button"
          disabled={!valid || busy}
          loading={busy}
          onClick={() => void create()}
        >
          {tr ? 'Taslak oluştur' : 'Create draft'}
        </Button>
      </div>
      <StepUpDialog
        open={stepUp.required}
        action={tr ? 'Yatış miktar profili' : 'Stay quantity profile'}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </Card>
  );
}
