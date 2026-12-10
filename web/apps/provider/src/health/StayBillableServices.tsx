import {
  randomId,
  type AccessContext,
  type InpatientStay,
  type StayBillableService,
  type StayBillableServiceInput,
  type StayQuantityProfileChoice,
} from '@kapsora/api-client';
import { usePermission, useSession, useSessionStore, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import { Button, Card, FormField, Input, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';

import { problemOf } from '../problems';
import { sessionFingerprint, useOps } from '../services';

interface RowDraft {
  serviceDefinitionId: string;
  basis: 'EXPLICIT_QUANTITY' | 'INCLUSIVE_CIVIL_DAYS' | '';
  startDate: string;
  endDate: string;
  explicitQuantity: string;
  authorizationId: string;
}

function fromSaved(item: StayBillableService): RowDraft {
  return {
    serviceDefinitionId: item.serviceDefinitionId,
    basis: item.basis,
    startDate: item.basis === 'INCLUSIVE_CIVIL_DAYS' ? (item.startDate ?? '') : '',
    endDate: item.basis === 'INCLUSIVE_CIVIL_DAYS' ? (item.endDate ?? '') : '',
    explicitQuantity: item.basis === 'EXPLICIT_QUANTITY' ? item.billingQuantity : '',
    authorizationId: item.authorizationId ?? '',
  };
}

function stayLocalDate(instant: string, zone: string): string {
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date(instant));
  const value = (part: string) => parts.find((item) => item.type === part)?.value ?? '';
  return `${value('year')}-${value('month')}-${value('day')}`;
}

function inclusiveDays(from: string, to: string): number | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to) || to < from)
    return null;
  const first = Date.parse(`${from}T00:00:00Z`);
  const last = Date.parse(`${to}T00:00:00Z`);
  return Number.isFinite(first) && Number.isFinite(last)
    ? Math.round((last - first) / 86400000) + 1
    : null;
}

export function StayBillableServices({
  stay,
  access,
}: {
  stay: InpatientStay;
  access: AccessContext | undefined;
}) {
  const ops = useOps();
  const tenantId = useTenantId();
  const context = useSession((state) => sessionFingerprint(state));
  const canManage = usePermission('health.case.manage');
  const page = useQuery({
    queryKey: ['provider', tenantId, context, 'stay-billable-services', stay.id, access],
    queryFn: () => ops.stays.getBillableServices(tenantId, stay.id, access),
    retry: false,
  });
  if (page.isPending)
    return (
      <Card>
        <Spinner />
      </Card>
    );
  if (page.error || !page.data)
    return (
      <Card>
        <ProblemAlert problem={problemOf(page.error)} />
      </Card>
    );
  return (
    <Content
      key={`${context}:${stay.id}:${page.data.stayRowVersion}`}
      stay={stay}
      page={page.data}
      canManage={canManage}
      context={context}
      access={access}
    />
  );
}

function Content({
  stay,
  page,
  canManage,
  context,
  access,
}: {
  stay: InpatientStay;
  page: Awaited<ReturnType<ReturnType<typeof useOps>['stays']['getBillableServices']>>;
  canManage: boolean;
  context: string;
  access: AccessContext | undefined;
}) {
  const { i18n } = useTranslation();
  const tr = i18n.language.startsWith('tr');
  const tenantId = useTenantId();
  const ops = useOps();
  const store = useSessionStore();
  const cache = useQueryClient();
  const [rows, setRows] = useState<RowDraft[]>(() => page.items.map(fromSaved));
  const [saving, setSaving] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  const admissionRequest = useQuery({
    queryKey: ['provider', tenantId, context, 'stay-admission-request', stay.serviceRequestId],
    queryFn: () => ops.requests.get(tenantId, stay.serviceRequestId),
    retry: false,
  });
  const primaryId = admissionRequest.data?.data.items[0]?.serviceDefinitionId;
  const mutable = canManage && (stay.status === 'AUTHORIZED' || stay.status === 'ADMITTED');
  const update = (index: number, patch: Partial<RowDraft>) =>
    setRows((current) => current.map((row, i) => (i === index ? { ...row, ...patch } : row)));
  const set = (items: RowDraft[]) => setRows(items);
  const unique =
    new Set(rows.map((row) => row.serviceDefinitionId).filter(Boolean)).size ===
    rows.filter((row) => row.serviceDefinitionId).length;
  const allReady =
    rows.length === 0
      ? page.items.length > 0
      : Boolean(primaryId) &&
        rows.some((row) => row.serviceDefinitionId === primaryId) &&
        rows.every(
          (row) =>
            row.serviceDefinitionId &&
            (row.basis === 'INCLUSIVE_CIVIL_DAYS'
              ? row.startDate && row.endDate && row.endDate >= row.startDate
              : row.basis === 'EXPLICIT_QUANTITY' &&
                /^[0-9]+(?:\.[0-9]{1,6})?$/.test(row.explicitQuantity)) &&
            (row.serviceDefinitionId === primaryId || row.authorizationId),
        );
  async function save() {
    if (!mutable || !allReady || !unique || saving || page.stayRowVersion !== stay.rowVersion)
      return;
    const items: StayBillableServiceInput[] = rows.map((row) => ({
      serviceDefinitionId: row.serviceDefinitionId,
      ...(row.basis === 'INCLUSIVE_CIVIL_DAYS'
        ? { startDate: row.startDate, endDate: row.endDate }
        : {}),
      ...(row.basis === 'EXPLICIT_QUANTITY' ? { explicitQuantity: row.explicitQuantity } : {}),
      ...(row.authorizationId ? { authorizationId: row.authorizationId } : {}),
    }));
    const snapshot = {
      context,
      tenantId,
      stayId: stay.id,
      version: page.stayRowVersion,
      items,
      key: randomId(),
    };
    setIssue(null);
    setSaving(true);
    try {
      if (sessionFingerprint(store.getState()) !== snapshot.context)
        throw new Error('Authorization context changed');
      await ops.stays.putBillableServices(
        snapshot.tenantId,
        snapshot.stayId,
        snapshot.version,
        { items: snapshot.items },
        snapshot.key,
        access,
      );
      if (sessionFingerprint(store.getState()) !== snapshot.context) return;
      await Promise.all([
        cache.invalidateQueries({
          queryKey: ['provider', tenantId, context, 'stay-billable-services', stay.id, access],
        }),
        cache.invalidateQueries({ queryKey: ['provider', tenantId, 'stay', stay.id] }),
      ]);
    } catch (error) {
      setIssue(error);
    } finally {
      setSaving(false);
    }
  }
  return (
    <Card data-testid="stay-billable-services">
      <h2 className="text-base font-semibold">
        {tr ? 'Faturalandırılacak yatış hizmetleri' : 'Billable stay services'}
      </h2>
      <p className="text-fg-muted mt-1 text-sm">
        {tr
          ? 'Klinik yatış bölümleri ayrı kayıttır. Aşağıdaki miktar fiyatlandırma içindir; hak edişten düşülen miktar ayrıca gösterilir.'
          : 'Clinical occupancy segments are separate. Billing quantity prices the service; entitlement debit is shown separately.'}
      </p>
      {page.items.length === 0 && !mutable ? (
        <p className="text-fg-muted mt-3 text-sm">
          {tr
            ? 'Bu yatış için yapılandırılmış hizmet satırı yok. Eski tek satırlı hesap geçerlidir.'
            : 'No configured service rows. The legacy single-line calculation applies.'}
        </p>
      ) : null}
      <div className="mt-3 grid gap-3">
        {rows.map((row, index) => (
          <BillableRow
            key={index}
            stay={stay}
            row={row}
            index={index}
            admissionRequest={admissionRequest.data?.data}
            primaryId={primaryId}
            mutable={mutable}
            saved={page.items[index]}
            context={context}
            access={access}
            update={(patch) => update(index, patch)}
            remove={() => set(rows.filter((_, i) => i !== index))}
          />
        ))}
      </div>
      {!unique ? (
        <p role="alert" className="text-danger mt-2 text-sm">
          {tr ? 'Aynı hizmet yalnızca bir kez eklenebilir.' : 'Each service can appear only once.'}
        </p>
      ) : null}
      {rows.length > 0 &&
      primaryId &&
      !rows.some((row) => row.serviceDefinitionId === primaryId) ? (
        <p role="status" className="text-fg-muted mt-2 text-sm">
          {tr
            ? 'Kaydetmek için ana yatış hizmetini de ekleyin.'
            : 'Add the primary stay service before saving.'}
        </p>
      ) : null}
      {page.stayRowVersion !== stay.rowVersion ? (
        <p role="status" className="text-fg-muted mt-2 text-sm">
          {tr
            ? 'Yatış değişti. Kaydetmeden önce güncel satırları yükleyin.'
            : 'Stay changed. Reload current rows before saving.'}
        </p>
      ) : null}
      <ProblemAlert
        problem={
          issue
            ? problemOf(issue)
            : admissionRequest.error
              ? problemOf(admissionRequest.error)
              : null
        }
        className="mt-2"
      />
      {mutable ? (
        <div className="mt-3 flex flex-wrap gap-2">
          <Button
            type="button"
            variant="secondary"
            size="sm"
            disabled={rows.length >= 20 || saving}
            onClick={() =>
              set([
                ...rows,
                {
                  serviceDefinitionId: '',
                  basis: '',
                  startDate: '',
                  endDate: '',
                  explicitQuantity: '',
                  authorizationId: '',
                },
              ])
            }
          >
            {tr ? 'Hizmet ekle' : 'Add service'}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={!allReady || !unique || saving || page.stayRowVersion !== stay.rowVersion}
            loading={saving}
            onClick={() => void save()}
          >
            {tr ? 'Hizmetleri kaydet' : 'Save services'}
          </Button>
        </div>
      ) : null}
    </Card>
  );
}

function BillableRow({
  stay,
  row,
  index,
  admissionRequest,
  primaryId,
  mutable,
  saved,
  context,
  access,
  update,
  remove,
}: {
  stay: InpatientStay;
  row: RowDraft;
  index: number;
  admissionRequest:
    Awaited<ReturnType<ReturnType<typeof useOps>['requests']['get']>>['data'] | undefined;
  primaryId: string | undefined;
  mutable: boolean;
  saved: StayBillableService | undefined;
  context: string;
  access: AccessContext | undefined;
  update: (patch: Partial<RowDraft>) => void;
  remove: () => void;
}) {
  const { i18n } = useTranslation();
  const tr = i18n.language.startsWith('tr');
  const tenantId = useTenantId();
  const ops = useOps();
  const choices = useQuery({
    queryKey: [
      'provider',
      tenantId,
      context,
      access,
      'stay-profile-choices',
      stay.id,
      row.basis === 'INCLUSIVE_CIVIL_DAYS' ? row.startDate : '',
    ],
    queryFn: () =>
      ops.stays.quantityProfileChoices(
        tenantId,
        stay.id,
        row.basis === 'INCLUSIVE_CIVIL_DAYS' ? row.startDate || undefined : undefined,
        access,
      ),
    retry: false,
  });
  const historical = useQuery({
    queryKey: ['provider', tenantId, context, 'stay-service-name', row.serviceDefinitionId],
    queryFn: () => ops.catalog.getDefinition(tenantId, row.serviceDefinitionId),
    enabled:
      Boolean(row.serviceDefinitionId) &&
      !choices.data?.items.some((item) => item.serviceDefinitionId === row.serviceDefinitionId),
    retry: false,
  });
  const options = choices.data?.items ?? [];
  const selected: StayQuantityProfileChoice | undefined = options.find(
    (item) => item.serviceDefinitionId === row.serviceDefinitionId,
  );
  const basis = selected?.basis ?? saved?.basis;
  const zone = selected?.tenantZone ?? saved?.tenantZone;
  const admissionDate = zone ? stayLocalDate(stay.admissionAt, zone) : '';
  const dischargeDate = zone && stay.dischargeAt ? stayLocalDate(stay.dischargeAt, zone) : '';
  const days = basis === 'INCLUSIVE_CIVIL_DAYS' ? inclusiveDays(row.startDate, row.endDate) : null;
  const primary = row.serviceDefinitionId === primaryId;
  const auth = useQuery({
    queryKey: [
      'provider',
      tenantId,
      context,
      'stay-ancillary-authorizations',
      stay.id,
      row.serviceDefinitionId,
      admissionRequest?.programId,
    ],
    enabled: Boolean(admissionRequest && row.serviceDefinitionId && !primary),
    retry: false,
    queryFn: async () => {
      if (!admissionRequest) return [];
      const pages = await Promise.all(
        (['ACTIVE', 'PARTIALLY_USED'] as const).map(async (status) => {
          const all: Awaited<ReturnType<typeof ops.authorizations.list>>['items'] = [];
          let cursor: string | undefined;
          do {
            const page = await ops.authorizations.list(tenantId, {
              personId: stay.personId,
              providerOrganizationId: stay.providerOrganizationId,
              status,
              limit: 100,
              ...(cursor ? { cursor } : {}),
            });
            all.push(...page.items.filter((item) => item.status === status));
            cursor = page.nextCursor || undefined;
          } while (cursor && all.length < 1000);
          return all;
        }),
      );
      const candidate = pages
        .flat()
        .filter((item) =>
          item.items.some((line) => line.serviceDefinitionId === row.serviceDefinitionId),
        );
      const requests = await Promise.all(
        candidate.map(async (item) => {
          try {
            return { item, request: (await ops.requests.get(tenantId, item.requestId)).data };
          } catch {
            return null;
          }
        }),
      );
      return requests
        .filter((entry): entry is NonNullable<typeof entry> => !!entry)
        .filter(
          ({ request }) =>
            request.programId === admissionRequest.programId &&
            request.enrollmentId === admissionRequest.enrollmentId &&
            request.personId === stay.personId &&
            request.providerOrganizationId === stay.providerOrganizationId &&
            (request.status === 'APPROVED' || request.status === 'PARTIALLY_APPROVED'),
        )
        .map(({ item }) => ({ id: item.id, label: item.reference }));
    },
  });
  const authOptions = auth.data ?? [];
  const safeAuth =
    !row.authorizationId ||
    authOptions.some((item) => item.id === row.authorizationId) ||
    saved?.authorizationId === row.authorizationId;
  return (
    <div
      className="border-line grid gap-3 rounded-lg border p-3"
      data-testid="billable-service-row"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <strong className="text-sm">
          {tr ? 'Hizmet' : 'Service'} {index + 1}
        </strong>
        {saved ? (
          <span className="text-fg-muted text-xs">
            {saved.state === 'FROZEN'
              ? tr
                ? 'Kesinleşmiş'
                : 'Frozen'
              : tr
                ? 'Geçici'
                : 'Provisional'}{' '}
            · v{saved.profileVersionNo}
          </span>
        ) : null}
        {mutable ? (
          <Button type="button" size="sm" variant="ghost" onClick={remove}>
            {tr ? 'Kaldır' : 'Remove'}
          </Button>
        ) : null}
      </div>
      {mutable ? (
        <>
          <FormField label={tr ? 'Hizmet' : 'Service'}>
            <Select
              value={row.serviceDefinitionId}
              placeholder={
                tr
                  ? 'Yayınlanmış profili olan hizmet seçin'
                  : 'Select a service with a published profile'
              }
              options={options.map((item) => ({
                value: item.serviceDefinitionId,
                label: `${item.serviceName} (${item.serviceCode}) · ${item.basis === 'INCLUSIVE_CIVIL_DAYS' ? (tr ? 'takvim günü' : 'calendar days') : tr ? 'açık miktar' : 'explicit quantity'}`,
              }))}
              onChange={(e) => {
                const choice = options.find((item) => item.serviceDefinitionId === e.target.value);
                const start =
                  choice?.basis === 'INCLUSIVE_CIVIL_DAYS'
                    ? row.basis === 'INCLUSIVE_CIVIL_DAYS' && row.startDate
                      ? row.startDate
                      : stayLocalDate(stay.admissionAt, choice.tenantZone)
                    : '';
                update({
                  serviceDefinitionId: e.target.value,
                  basis: choice?.basis ?? '',
                  startDate: start,
                  endDate:
                    choice?.basis === 'INCLUSIVE_CIVIL_DAYS'
                      ? row.endDate && row.endDate >= start
                        ? row.endDate
                        : start
                      : '',
                  explicitQuantity: '',
                  authorizationId: '',
                });
              }}
            />
          </FormField>
          {choices.isPending ? (
            <Spinner />
          ) : choices.error ? (
            <ProblemAlert problem={problemOf(choices.error)} />
          ) : null}
          {row.serviceDefinitionId && !selected ? (
            <p className="text-fg-muted text-sm">
              {tr
                ? 'Seçilen tarihte bu hizmetin yayınlanmış profili yok. Başka tarih veya hizmet seçin.'
                : 'No published profile for this service on the selected date.'}
            </p>
          ) : null}
          {basis === 'INCLUSIVE_CIVIL_DAYS' ? (
            <div className="flex flex-wrap gap-3">
              <FormField label={tr ? 'Hizmet başlangıç tarihi' : 'Service start date'}>
                <Input
                  type="date"
                  value={row.startDate}
                  min={admissionDate}
                  max={dischargeDate || undefined}
                  onChange={(e) =>
                    update({
                      startDate: e.target.value,
                      serviceDefinitionId: '',
                      authorizationId: '',
                    })
                  }
                />
              </FormField>
              <FormField
                label={tr ? 'Hizmet bitiş tarihi (dahil)' : 'Service end date (inclusive)'}
              >
                <Input
                  type="date"
                  value={row.endDate}
                  min={row.startDate || admissionDate}
                  max={dischargeDate || undefined}
                  onChange={(e) => update({ endDate: e.target.value })}
                />
              </FormField>
            </div>
          ) : basis === 'EXPLICIT_QUANTITY' ? (
            <FormField label={tr ? 'Açık faturalama miktarı' : 'Explicit billing quantity'}>
              <Input
                inputMode="decimal"
                value={row.explicitQuantity}
                onChange={(e) => update({ explicitQuantity: e.target.value })}
              />
            </FormField>
          ) : null}
          {row.serviceDefinitionId && !primary ? (
            <FormField
              label={tr ? 'Bu hizmeti onaylayan yetki' : 'Approved authorization for this service'}
            >
              <Select
                value={row.authorizationId}
                placeholder={tr ? 'Onaylı yetki seçin' : 'Select approved authorization'}
                options={authOptions.map((item) => ({ value: item.id, label: item.label }))}
                onChange={(e) => update({ authorizationId: e.target.value })}
              />
            </FormField>
          ) : primary ? (
            <p className="text-fg-muted text-sm">
              {tr
                ? 'Ana yatış hizmeti mevcut yatış onayına bağlıdır.'
                : 'Primary stay service uses the admission authorization.'}
            </p>
          ) : null}
          {auth.error ? <ProblemAlert problem={problemOf(auth.error)} /> : null}
          {!safeAuth ? (
            <p role="alert" className="text-danger text-sm">
              {tr
                ? 'Seçilen yetki artık uygun değil.'
                : 'Selected authorization is no longer eligible.'}
            </p>
          ) : null}
        </>
      ) : (
        <p className="text-sm">
          {options.find((item) => item.serviceDefinitionId === row.serviceDefinitionId)
            ?.serviceName ??
            historical.data?.data.name ??
            (tr ? 'Hizmet adı yükleniyor' : 'Loading service name')}
        </p>
      )}
      {saved ? (
        <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-sm">
          <dt className="text-fg-muted">{tr ? 'Faturalama miktarı' : 'Billing quantity'}</dt>
          <dd className="font-mono">
            {saved.billingQuantity} {saved.unitType}
          </dd>
          <dt className="text-fg-muted">
            {tr ? 'Hak edişten düşülen miktar' : 'Entitlement debit quantity'}
          </dt>
          <dd className="font-mono">{saved.entitlementQuantity ?? '—'}</dd>
          <dt className="text-fg-muted">{tr ? 'Hizmet tarihi' : 'Service dates'}</dt>
          <dd>
            {saved.startDate ? formatDate(saved.startDate) : '—'}
            {saved.endDate ? ` – ${formatDate(saved.endDate)}` : ''}
          </dd>
          <dt className="text-fg-muted">{tr ? 'Profil' : 'Profile'}</dt>
          <dd>
            v{saved.profileVersionNo} · {saved.tenantZone}
          </dd>
        </dl>
      ) : null}
      {days !== null && mutable ? (
        <p className="text-fg-muted text-sm">
          {tr ? 'Geçici takvim günü önizlemesi' : 'Provisional calendar-day preview'}:{' '}
          <strong>{days}</strong>.{' '}
          {tr ? 'Kesin miktarı sunucu hesaplar.' : 'The server calculates the final quantity.'}
        </p>
      ) : null}
    </div>
  );
}
