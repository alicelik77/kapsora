import { etagOf, type CreateMedicalReportRequirement } from '@kapsora/api-client';
import { useStepUp, useTenantId } from '@kapsora/auth';
import { Button, FormField, Input, ProblemAlert, Select, StepUpDialog } from '@kapsora/ui';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useOps } from '../api';
import { problemOf } from '../problems';

export function ReportRequirementsPanel() {
  const tenantId = useTenantId();
  return <ReportRequirementsContent key={tenantId} tenantId={tenantId} />;
}

function ReportRequirementsContent({ tenantId }: { tenantId: string }) {
  const ops = useOps();
  const cache = useQueryClient();
  const stepUp = useStepUp();
  const [programId, setProgramId] = useState('');
  const [serviceDefinitionId, setServiceDefinitionId] = useState('');
  const [schemaVersion, setSchemaVersion] = useState('');
  const [required, setRequired] = useState(true);
  const [reportType, setReportType] = useState('');
  const [reportSubtype, setReportSubtype] = useState('');
  const [effectiveFrom, setEffectiveFrom] = useState('');
  const [effectiveTo, setEffectiveTo] = useState('');
  const [sourceRef, setSourceRef] = useState('');
  const [supersedesRequirementId, setSupersedesRequirementId] = useState('');
  const programs = useInfiniteQuery({
    queryKey: ['report-requirement-programs', tenantId],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      ops.benefit.listPrograms(tenantId, {
        limit: 200,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor ?? undefined,
  });
  const services = useInfiniteQuery({
    queryKey: ['report-requirement-services', tenantId],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      ops.catalog.listDefinitions(tenantId, {
        domain: 'HEALTH',
        active: true,
        limit: 200,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor ?? undefined,
  });
  const requirements = useQuery({
    queryKey: ['report-requirements', tenantId],
    queryFn: () => ops.reportRequirements.list(tenantId, { includeInactive: true }),
    retry: false,
  });
  const create = useMutation({
    mutationFn: (body: CreateMedicalReportRequirement) =>
      stepUp.run(() => ops.reportRequirements.create(tenantId, body)),
    onSuccess: () => void cache.invalidateQueries({ queryKey: ['report-requirements', tenantId] }),
  });
  const activate = useMutation({
    mutationFn: ({ id, version }: { id: string; version: number }) =>
      stepUp.run(() => ops.reportRequirements.activate(tenantId, id, etagOf(version))),
    onSuccess: () => void cache.invalidateQueries({ queryKey: ['report-requirements', tenantId] }),
  });
  const programOptions = programs.data?.pages.flatMap((page) => page.items) ?? [];
  const serviceOptions = services.data?.pages.flatMap((page) => page.items) ?? [];
  const records = requirements.data?.items ?? [];
  const activePredecessors = new Set(
    records.filter((record) => record.status === 'ACTIVE').map((r) => r.supersedesRequirementId),
  );
  const predecessorOptions = records.filter(
    (record) =>
      record.status === 'ACTIVE' &&
      record.programId === programId &&
      record.serviceDefinitionId === serviceDefinitionId &&
      !activePredecessors.has(record.id),
  );
  const selectedPredecessor = predecessorOptions.find(
    (record) => record.id === supersedesRequirementId,
  );
  function submit(event: FormEvent) {
    event.preventDefault();
    const body: CreateMedicalReportRequirement = {
      programId,
      serviceDefinitionId,
      schemaVersion: schemaVersion.trim(),
      required,
      reportType: reportType.trim().toUpperCase(),
      reportSubtype: reportSubtype.trim().toUpperCase() || null,
      effectiveFrom,
      effectiveTo: effectiveTo || null,
      sourceRef: sourceRef.trim(),
      supersedesRequirementId: selectedPredecessor?.id ?? null,
    };
    void create.mutateAsync(body).catch(() => undefined);
  }
  return (
    <section className="space-y-4 border-t pt-6" data-testid="report-requirements-panel">
      <h2 className="text-lg font-semibold">Hizmet raporu gereklilikleri</h2>
      <p className="text-sm">
        Program ve hizmet için onaylı rapor türünü, geçerlilik dönemini ve kaynak referansını
        tanımlayın. Taslağı başka bir yönetici etkinleştirir.
      </p>
      <form onSubmit={submit} className="grid gap-3 md:grid-cols-2">
        <FormField
          label="Program"
          trailing={
            programs.hasNextPage ? (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                loading={programs.isFetchingNextPage}
                onClick={() => void programs.fetchNextPage()}
              >
                Daha fazla program yükle
              </Button>
            ) : null
          }
        >
          <Select
            value={programId}
            onChange={(e) => {
              setProgramId(e.target.value);
              setSupersedesRequirementId('');
            }}
            placeholder="Program seçin"
            options={programOptions.map((p) => ({ value: p.id, label: p.name }))}
            required
          />
        </FormField>
        <FormField
          label="Hizmet"
          trailing={
            services.hasNextPage ? (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                loading={services.isFetchingNextPage}
                onClick={() => void services.fetchNextPage()}
              >
                Daha fazla hizmet yükle
              </Button>
            ) : null
          }
        >
          <Select
            value={serviceDefinitionId}
            onChange={(e) => {
              setServiceDefinitionId(e.target.value);
              setSupersedesRequirementId('');
            }}
            placeholder="Hizmet seçin"
            options={serviceOptions.map((s) => ({
              value: s.id,
              label: `${s.code} · ${s.name}`,
            }))}
            required
          />
        </FormField>
        <FormField label="Sürüm">
          <Input
            value={schemaVersion}
            onChange={(e) => setSchemaVersion(e.target.value)}
            required
          />
        </FormField>
        <FormField label="Rapor türü">
          <Input value={reportType} onChange={(e) => setReportType(e.target.value)} required />
        </FormField>
        <FormField label="Rapor alt türü">
          <Input value={reportSubtype} onChange={(e) => setReportSubtype(e.target.value)} />
        </FormField>
        <FormField label="Başlangıç">
          <Input
            type="date"
            value={effectiveFrom}
            onChange={(e) => setEffectiveFrom(e.target.value)}
            required
          />
        </FormField>
        <FormField label="Bitiş">
          <Input
            type="date"
            min={effectiveFrom || undefined}
            value={effectiveTo}
            onChange={(e) => setEffectiveTo(e.target.value)}
          />
        </FormField>
        <FormField label="Kaynak referansı">
          <Input value={sourceRef} onChange={(e) => setSourceRef(e.target.value)} required />
        </FormField>
        <FormField
          label="Önceki etkin sürüm"
          hint="Mevcut gerekliliği bu başlangıç tarihinde değiştirmek için seçin"
        >
          <Select
            value={selectedPredecessor?.id ?? ''}
            onChange={(e) => setSupersedesRequirementId(e.target.value)}
            placeholder="Yeni gereklilik"
            options={predecessorOptions.map((r) => ({
              value: r.id,
              label: `${r.schemaVersion} · ${r.effectiveFrom}`,
            }))}
          />
        </FormField>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={required}
            onChange={(e) => setRequired(e.target.checked)}
          />{' '}
          Onaylı rapor zorunlu
        </label>
        <div className="md:col-span-2">
          <ProblemAlert problem={create.error ? problemOf(create.error) : null} />
          <Button
            type="submit"
            loading={create.isPending}
            disabled={!programId || !serviceDefinitionId}
          >
            Taslak oluştur
          </Button>
        </div>
      </form>
      <ProblemAlert
        problem={
          programs.error
            ? problemOf(programs.error)
            : services.error
              ? problemOf(services.error)
              : requirements.error
                ? problemOf(requirements.error)
                : activate.error
                  ? problemOf(activate.error)
                  : null
        }
      />
      <div className="space-y-2">
        {records.map((r) => (
          <div key={r.id} className="rounded border p-3 text-sm">
            <strong>
              {programOptions.find((p) => p.id === r.programId)?.name ?? r.programId} ·{' '}
              {serviceOptions.find((s) => s.id === r.serviceDefinitionId)?.name ??
                r.serviceDefinitionId}
            </strong>
            <p>
              {r.required ? 'Rapor zorunlu' : 'Rapor zorunlu değil'} · {r.reportType}
              {r.reportSubtype ? ` / ${r.reportSubtype}` : ''} · {r.schemaVersion} · {r.status} ·{' '}
              {r.effectiveFrom}
              {r.effectiveTo ? ` – ${r.effectiveTo}` : ''}
            </p>
            {activePredecessors.has(r.id) ? (
              <p>Bu sürüm, sonraki etkin sürümün başlangıcında sonlanır.</p>
            ) : null}
            <p>{r.sourceRef}</p>
            {r.status === 'DRAFT' ? (
              <Button
                size="sm"
                loading={activate.isPending}
                onClick={() =>
                  void activate
                    .mutateAsync({ id: r.id, version: r.rowVersion })
                    .catch(() => undefined)
                }
              >
                Etkinleştir
              </Button>
            ) : null}
          </div>
        ))}
      </div>
      <StepUpDialog
        open={stepUp.required}
        action="Hizmet raporu gerekliliği"
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
