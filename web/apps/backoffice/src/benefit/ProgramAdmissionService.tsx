import {
  ApiError,
  randomId,
  type ProgramAdmissionService as AdmissionSetting,
} from '@kapsora/api-client';
import { usePermission, useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import {
  Button,
  Card,
  FormField,
  ProblemAlert,
  Select,
  ServiceLabel,
  Spinner,
  StepUpDialog,
} from '@kapsora/ui';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

/** A program-scoped admission selector. The server checks both tenant grants. */
export function ProgramAdmissionService({ programId }: { programId: string }) {
  const context = useSession(directoryContextKey);
  return (
    <ProgramAdmissionServiceContent
      key={`${context}:${programId}`}
      programId={programId}
      context={context}
    />
  );
}

function ProgramAdmissionServiceContent({
  programId,
  context,
}: {
  programId: string;
  context: string;
}) {
  const ops = useOps();
  const store = useSessionStore();
  const tenantId = useTenantId();
  const stepUp = useStepUp();
  const canManageProgram = usePermission('program.manage');
  const canManageSettings = usePermission('platform.tenant_settings.manage');
  const allowed = canManageProgram && canManageSettings;
  const [choice, setChoice] = useState('');
  const [requireReportAdmissionDate, setRequireReportAdmissionDate] = useState<boolean | null>(
    null,
  );
  const [pending, setPending] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [success, setSuccess] = useState<AdmissionSetting | null>(null);
  const [stale, setStale] = useState(false);
  const setting = useQuery({
    queryKey: ['program-admission-service', context, programId],
    queryFn: () => ops.admin.getProgramAdmissionService(tenantId, programId),
    enabled: allowed,
    retry: false,
  });
  const services = useQuery({
    queryKey: ['program-admission-service-options', context],
    queryFn: () => ops.catalog.listDefinitions(tenantId, { domain: 'HEALTH', limit: 200 }),
    enabled: allowed,
    retry: false,
  });
  if (!allowed) return null;
  const candidates =
    services.data?.items.filter(
      (item) =>
        item.active &&
        item.domain === 'HEALTH' &&
        item.requiresProvider &&
        item.defaultUnitType === 'NIGHT' &&
        item.fulfillmentMode === 'DIRECT',
    ) ?? [];
  const current = success ?? setting.data?.data;
  // The setting carries the code only; the name comes from the catalogue list this panel
  // already reads for its choices, so no extra lookup is made for it.
  const nameOf = (code: string) => services.data?.items.find((item) => item.code === code)?.name;
  const selected = choice || current?.serviceCode || '';
  const reportRequired = requireReportAdmissionDate ?? current?.requireReportAdmissionDate ?? false;
  const canSave =
    !!current && candidates.some((item) => item.code === selected) && !pending && !stale;

  async function save() {
    if (!current || !setting.data || !canSave) return;
    const snapshot = {
      context,
      tenantId,
      programId,
      etag: setting.data.etag,
      code: selected,
      requireReportAdmissionDate: reportRequired,
      csrf: store.getState().csrfToken,
      key: randomId(),
    };
    setPending(true);
    setProblem(null);
    try {
      const result = await stepUp.run(() => {
        const state = store.getState();
        if (
          directoryContextKey(state) !== snapshot.context ||
          state.activeTenant?.tenant.id !== snapshot.tenantId ||
          state.csrfToken !== snapshot.csrf ||
          !state.activeTenant.permissions.includes('program.manage') ||
          !state.activeTenant.permissions.includes('platform.tenant_settings.manage')
        ) {
          throw new Error('Authorization context changed');
        }
        return ops.admin.setProgramAdmissionService(
          snapshot.tenantId,
          snapshot.programId,
          {
            serviceCode: snapshot.code,
            requireReportAdmissionDate: snapshot.requireReportAdmissionDate,
          },
          snapshot.etag,
          snapshot.key,
        );
      });
      if (!result || directoryContextKey(store.getState()) !== snapshot.context) return;
      setSuccess(result.data);
      setChoice(result.data.serviceCode);
      setRequireReportAdmissionDate(result.data.requireReportAdmissionDate);
      await setting.refetch();
      setStale(false);
    } catch (error) {
      if (directoryContextKey(store.getState()) !== snapshot.context) return;
      setProblem(problemOf(error));
      if (error instanceof ApiError && [409, 412, 428].includes(error.status)) setStale(true);
    } finally {
      setPending(false);
    }
  }

  return (
    <Card data-testid="program-admission-service" className="mt-4">
      <h2 className="text-base font-semibold">Yatış hizmeti</h2>
      <p className="text-fg-muted mt-1 text-sm">
        Bu programın yatış talebi için kullanılan hizmeti seçin. Yalnızca aktif sağlık ve gece
        hizmetleri gösterilir.
      </p>
      {setting.isPending || services.isPending ? (
        <p className="mt-3 flex items-center gap-2 text-sm">
          <Spinner /> Yükleniyor
        </p>
      ) : null}
      <ProblemAlert
        problem={
          problem ??
          (setting.error || services.error ? problemOf(setting.error ?? services.error) : null)
        }
        className="mt-3"
      />
      {current ? (
        <p className="mt-3 text-sm">
          Geçerli:{' '}
          <strong>
            <ServiceLabel name={nameOf(current.serviceCode)} code={current.serviceCode} />
          </strong>
          {current.configured ? '' : ' (varsayılan)'}
        </p>
      ) : null}
      {success ? (
        <p className="mt-2 text-sm" role="status">
          Yatış hizmeti kaydedildi:{' '}
          <ServiceLabel name={nameOf(success.serviceCode)} code={success.serviceCode} />
        </p>
      ) : null}
      {stale ? (
        <Button
          variant="secondary"
          className="mt-3"
          onClick={() => {
            void setting.refetch();
            setStale(false);
            setChoice('');
          }}
        >
          Güncel ayarı yükle
        </Button>
      ) : null}
      {current && candidates.length > 0 ? (
        <div className="mt-4 flex flex-wrap items-end gap-3">
          <FormField label="Yatış hizmeti">
            <Select
              name="admissionServiceCode"
              value={selected}
              onChange={(e) => setChoice(e.target.value)}
              options={candidates.map((item) => ({
                value: item.code,
                label: `${item.name} (${item.code})`,
              }))}
            />
          </FormField>
          <Button disabled={!canSave} onClick={() => void save()}>
            Kaydet
          </Button>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={reportRequired}
              onChange={(event) => setRequireReportAdmissionDate(event.target.checked)}
            />
            Yatışta onaylı rapor ve rapordaki planlanan yatış tarihi eşleşmesi gerekli
          </label>
        </div>
      ) : null}
      {current && candidates.length === 0 && !services.isPending ? (
        <p className="mt-3 text-sm">
          Uygun yatış hizmeti bulunamadı. Önce aktif bir sağlık/gece hizmeti tanımlayın.
        </p>
      ) : null}
      <StepUpDialog
        open={stepUp.required}
        action="Yatış hizmetini kaydet"
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </Card>
  );
}
