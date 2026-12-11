import { etagOf, type CreateMedicalReportDetailSchema } from '@kapsora/api-client';
import { useSession, useStepUp, useTenantId } from '@kapsora/auth';
import {
  Button,
  EmptyState,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  StepUpDialog,
  Textarea,
} from '@kapsora/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { ReportRequirementsPanel } from './ReportRequirementsPanel';

const detailKeys = [
  'attemptCount',
  'factorCode',
  'femaleDiagnosisCode',
  'maleDiagnosisCode',
  'sharedChild',
  'stemCellTreatment',
  'diagnosisExplanation',
  'selectedServiceDefinitionId',
  'plannedAdmissionDate',
] as const;

function SchemaContent() {
  const ops = useOps();
  const tenantId = useTenantId();
  const queryClient = useQueryClient();
  const stepUp = useStepUp();
  const [reportType, setReportType] = useState('');
  const [reportSubtype, setReportSubtype] = useState('');
  const [version, setVersion] = useState('');
  const [effectiveFrom, setEffectiveFrom] = useState('');
  const [sourceRef, setSourceRef] = useState('');
  const [allowedKeys, setAllowedKeys] = useState<string[]>([]);
  const [serviceIDs, setServiceIDs] = useState('');
  const [preparationTypes, setPreparationTypes] = useState('');
  const list = useQuery({
    queryKey: ['admin-report-detail-schemas', tenantId],
    queryFn: () => ops.reportDetailSchemas.list(tenantId, { includeInactive: true }),
    retry: false,
  });
  const create = useMutation({
    mutationFn: (body: CreateMedicalReportDetailSchema) =>
      stepUp.run(() => ops.reportDetailSchemas.create(tenantId, body)),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['admin-report-detail-schemas', tenantId] }),
  });
  const activate = useMutation({
    mutationFn: ({ id, rowVersion }: { id: string; rowVersion: number }) =>
      stepUp.run(() => ops.reportDetailSchemas.activate(tenantId, id, etagOf(rowVersion))),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['admin-report-detail-schemas', tenantId] }),
  });
  function submit(event: FormEvent) {
    event.preventDefault();
    const body: CreateMedicalReportDetailSchema = {
      reportType: reportType.trim().toUpperCase(),
      reportSubtype: reportSubtype.trim().toUpperCase() || null,
      schemaVersion: version.trim(),
      allowedDetailKeys: allowedKeys as CreateMedicalReportDetailSchema['allowedDetailKeys'],
      allowedServiceDefinitionIds: serviceIDs
        .split(/[\s,]+/)
        .map((id) => id.trim())
        .filter(Boolean),
      preparationTypes: preparationTypes
        .split(/[\s,]+/)
        .map((code) => code.trim().toUpperCase())
        .filter(Boolean),
      sourceRef: sourceRef.trim(),
      effectiveFrom,
    };
    void create.mutateAsync(body).catch(() => undefined);
  }
  return (
    <section className="space-y-6" data-testid="report-detail-schemas-page">
      <PageHeader
        title="Rapor ayrıntı şemaları"
        description="Rapor türüne göre alanları ve izinli hizmetleri tanımlayın. Etkinleştirmeyi taslağı oluşturan kişiden farklı bir yönetici yapar."
      />
      <form onSubmit={submit} className="grid gap-3 md:grid-cols-2">
        <FormField label="Rapor türü">
          <Input value={reportType} onChange={(e) => setReportType(e.target.value)} required />
        </FormField>
        <FormField label="Alt tür">
          <Input value={reportSubtype} onChange={(e) => setReportSubtype(e.target.value)} />
        </FormField>
        <FormField label="Şema sürümü">
          <Input value={version} onChange={(e) => setVersion(e.target.value)} required />
        </FormField>
        <FormField label="Geçerlilik başlangıcı">
          <Input
            type="date"
            value={effectiveFrom}
            onChange={(e) => setEffectiveFrom(e.target.value)}
            required
          />
        </FormField>
        <div className="md:col-span-2">
          <FormField label="Kaynak referansı">
            <Input value={sourceRef} onChange={(e) => setSourceRef(e.target.value)} required />
          </FormField>
        </div>
        <div className="md:col-span-2">
          <fieldset>
            <legend className="text-sm font-medium">İzinli ayrıntı alanları</legend>
            <div className="mt-2 flex flex-wrap gap-3">
              {detailKeys.map((key) => (
                <label key={key} className="text-sm">
                  <input
                    type="checkbox"
                    checked={allowedKeys.includes(key)}
                    onChange={(e) =>
                      setAllowedKeys((values) =>
                        e.target.checked
                          ? [...values, key]
                          : values.filter((value) => value !== key),
                      )
                    }
                  />{' '}
                  {key}
                </label>
              ))}
            </div>
          </fieldset>
        </div>
        <FormField label="İzinli hizmet tanımı kimlikleri" hint="UUID değerlerini virgülle ayırın">
          <Textarea value={serviceIDs} onChange={(e) => setServiceIDs(e.target.value)} rows={2} />
        </FormField>
        <FormField label="Hazırlanma türü kodları" hint="Kodları virgülle ayırın">
          <Textarea
            value={preparationTypes}
            onChange={(e) => setPreparationTypes(e.target.value)}
            rows={2}
          />
        </FormField>
        <div className="md:col-span-2">
          <ProblemAlert problem={create.error ? problemOf(create.error) : null} />
          <Button type="submit" loading={create.isPending}>
            Taslak oluştur
          </Button>
        </div>
      </form>
      <ProblemAlert problem={list.error ? problemOf(list.error) : null} />
      <ProblemAlert problem={activate.error ? problemOf(activate.error) : null} />
      <div className="space-y-2">
        {list.data?.items.map((schema) => (
          <div key={schema.id} className="rounded border p-3 text-sm">
            <strong>
              {schema.reportType}
              {schema.reportSubtype ? ` / ${schema.reportSubtype}` : ''} · {schema.schemaVersion}
            </strong>
            <span className="ml-2">
              {schema.status} · {schema.effectiveFrom}
            </span>
            <p className="mt-1">{schema.sourceRef}</p>
            <p className="mt-1">
              Alanlar: {schema.allowedDetailKeys.join(', ') || '—'}; hizmetler:{' '}
              {schema.allowedServiceDefinitionIds.length}
            </p>
            {schema.status === 'DRAFT' && (
              <Button
                size="sm"
                className="mt-2"
                loading={activate.isPending}
                onClick={() =>
                  void activate
                    .mutateAsync({ id: schema.id, rowVersion: schema.rowVersion })
                    .catch(() => undefined)
                }
              >
                Etkinleştir
              </Button>
            )}
          </div>
        ))}
      </div>
      <ReportRequirementsPanel />
      <StepUpDialog
        open={stepUp.required}
        action="Rapor ayrıntı şeması"
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}

export function ReportDetailSchemasPage() {
  const context = useSession(directoryContextKey);
  const allowed = useSession(
    (s) =>
      s.activeTenant?.canManageTenantSettings === true &&
      s.activeTenant?.permissions.includes('program.manage') === true,
  );
  if (!allowed) return <EmptyState title="Yetki yok" />;
  return <SchemaContent key={context} />;
}
