import {
  ApiError,
  MONTHLY_ORDINARY_STATUSES,
  randomId,
  type BatchEligibilityRuleInput,
  type MonthlyCountExceptionInput,
  type MonthlyInvoiceStatus,
} from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  Dialog,
  FormField,
  Input,
  ProblemAlert,
  Select,
  Spinner,
  StepUpDialog,
} from '@kapsora/ui';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import {
  validCivil,
  validateBatchEligibilityRules,
  canonicalMonthlyStatuses,
  completeMonthlyCountException,
  emptyMonthlyCountException,
  type MonthlyCountExceptionDraft,
  type RuleDraft,
} from './batchEligibilityValidation';
import {
  SourceEvidenceEditor,
  SourceEvidenceSummary,
  completeSourceEvidence,
  sourceCoverage,
  validateSourceEvidence,
  type SourceEvidenceEntry,
} from './SourceEvidence';

type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type ReviewRule = {
  scope: string;
  effectiveFrom: string;
  effectiveTo: string | null;
  grouping: 'NONE' | 'HEALTH_CASE_TYPE';
  carryOvers: { sourceFrom: string; sourceTo: string; targetFrom: string; targetTo: string }[];
  monthlyCountException?: MonthlyCountExceptionInput | null;
  sourceEvidence: SourceEvidenceEntry[];
};
type ReviewDetails = {
  rules: ReviewRule[];
  reasonCode: Reason;
  authorId?: string;
  expectedHeadId?: string | null;
  publicationId?: string;
  scheduleId?: string;
  ruleCount?: number;
  groupingEnabledCount?: number;
  acknowledgementCode?: string;
};
type PendingCommand = {
  kind: 'create' | 'publish' | 'activate';
  key: string;
  context: string;
  actorId: string;
  tenantId: string;
  body: object;
  reviewDetails: ReviewDetails;
  etag: string;
  scheduleId?: string;
};
const ACK = 'enforce_batch_period_and_configured_grouping_v1';
type EvidenceRuleDraft = RuleDraft & { ruleId: string; sourceEvidence: SourceEvidenceEntry[] };
const emptyRule = (): EvidenceRuleDraft => ({
  ruleId: randomId(),
  sourceEvidence: [],
  payerId: '',
  effectiveFrom: '',
  effectiveTo: '',
  grouping: 'NONE',
  carryOvers: [],
  monthlyCountException: null,
});
const emptyRange = () => ({ sourceFrom: '', sourceTo: '', targetFrom: '', targetTo: '' });
const monthlyStatusLabels: Record<MonthlyInvoiceStatus, string> = {
  SUBMITTED: 'Gönderilmiş',
  IN_BATCH: 'İcmalde',
  RETURNED: 'İade',
  APPROVED: 'Onaylı',
  PARTIALLY_APPROVED: 'Kısmi onay',
  REJECTED: 'Ret',
  SETTLED: 'Ödenmiş',
  DRAFT: 'Taslak',
  CANCELLED: 'İptal',
};
const reasonOptions = [
  { value: 'OPERATING_REQUIREMENT', label: 'İşletim gereksinimi' },
  { value: 'CORRECT_CONFIGURATION', label: 'Yapılandırma düzeltmesi' },
];
const failureIsUncertain = (error: unknown) =>
  !(error instanceof ApiError) ||
  error.status === 0 ||
  error.status === 408 ||
  error.status === 429 ||
  error.status >= 500 ||
  error.problem.code === 'IDEMPOTENCY_IN_PROGRESS';

export function MonthlyExceptionSummary({ value }: { value: MonthlyCountExceptionInput }) {
  return (
    <div className="bg-surface-2 rounded p-2 space-y-1 text-sm">
      <p>
        Önceki takvim ayındaki fatura satırı sayısı &lt; {value.thresholdExclusive}:{' '}
        {value.waive === 'BOTH'
          ? 'alt ve üst sınır'
          : value.waive === 'MINIMUM'
            ? 'alt sınır'
            : 'üst sınır'}{' '}
        kaldırılır.
      </p>
      <p>
        Tarih:{' '}
        {value.dateBasis === 'INVOICE_DATE'
          ? 'fatura tarihi'
          : 'oluşturma zamanının kurum yerel tarihi'}{' '}
        · Kapsam:{' '}
        {value.cohort === 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY'
          ? 'aynı tesis, ödeyen, alan ve para birimi'
          : 'kurum içindeki tüm tesisler; aynı ödeyen, alan ve para birimi'}
        .
      </p>
      <p>
        Gruplama: {value.populationGrouping === 'NONE' ? 'yok' : 'sağlık vaka türü'} · Durumlar:{' '}
        {canonicalMonthlyStatuses(value.statuses)
          .map((status) => monthlyStatusLabels[status])
          .join(', ')}
        .
      </p>
      <p>
        Sayım: ayrı fatura satırları; ikame faturalar ayrı sayılır. Durumlar komut anındaki
        değerleridir. Seçilen tüm üyeler önceki ayda olmalıdır.
      </p>
      <p>
        Hedef icmal aynı takvim ayında olmalı; farklı kaynak aylarından seçilen üyeler istisnayı
        kullanamaz. Önceki icmale girmiş faturalar, seçilen durumları sağlıyorsa kaynak ay havuzunda
        sayılır; hedef icmale tekrar eklenmeleri ayrı üyelik denetimiyle engellenir. Sayım komut anı
        verisidir, tarihsel ay kapanışı kanıtı değildir.
      </p>
    </div>
  );
}

function MonthlyExceptionEditor({
  value,
  onChange,
  errors,
}: {
  value: MonthlyCountExceptionDraft;
  onChange: (next: MonthlyCountExceptionDraft) => void;
  errors: Record<string, string>;
}) {
  const patch = (change: Partial<MonthlyCountExceptionDraft>) => onChange({ ...value, ...change });
  return (
    <div className="border-line rounded border p-3 space-y-2">
      <h4 className="font-medium">Aylık fatura sayısı istisnası</h4>
      <p className="text-fg-muted text-sm">
        Aylık fatura sayımının koşulunu ve istisnanın etkisini seçin. Tüm tesisler seçeneği bu
        kuruma kayıtlı tesisleri kapsar.
      </p>
      <div className="grid gap-2 sm:grid-cols-2">
        <FormField label="Sayım tarihi">
          <Select
            value={value.dateBasis}
            placeholder="Seçin"
            onChange={(e) =>
              patch({ dateBasis: e.target.value as MonthlyCountExceptionDraft['dateBasis'] })
            }
            options={[
              { value: 'INVOICE_DATE', label: 'Fatura tarihi' },
              { value: 'CREATED_LOCAL_DATE', label: 'Kurum yerel oluşturma tarihi' },
            ]}
          />
        </FormField>
        <FormField label="Sayım havuzu">
          <Select
            value={value.cohort}
            placeholder="Seçin"
            onChange={(e) =>
              patch({ cohort: e.target.value as MonthlyCountExceptionDraft['cohort'] })
            }
            options={[
              { value: 'SAME_PROVIDER_PAYER_DOMAIN_CURRENCY', label: 'Aynı tesis' },
              {
                value: 'PAYER_DOMAIN_CURRENCY_ALL_PROVIDERS',
                label: 'Kurum içindeki tüm tesisler',
              },
            ]}
          />
        </FormField>
        <FormField label="Sayım gruplaması">
          <Select
            value={value.populationGrouping}
            placeholder="Seçin"
            onChange={(e) =>
              patch({
                populationGrouping: e.target
                  .value as MonthlyCountExceptionDraft['populationGrouping'],
              })
            }
            options={[
              { value: 'NONE', label: 'Yok' },
              { value: 'HEALTH_CASE_TYPE', label: 'Sağlık vaka türü' },
            ]}
          />
        </FormField>
        <FormField label="Hariç eşik (sayı bundan küçük olmalı)">
          <Input
            type="number"
            min={1}
            max={5000}
            step={1}
            value={value.thresholdExclusive || ''}
            onChange={(e) => patch({ thresholdExclusive: Number(e.target.value) })}
          />
        </FormField>
        <FormField label="Kaldırılacak sınır">
          <Select
            value={value.waive}
            placeholder="Seçin"
            onChange={(e) =>
              patch({ waive: e.target.value as MonthlyCountExceptionDraft['waive'] })
            }
            options={[
              { value: 'MINIMUM', label: 'Alt sınır' },
              { value: 'MAXIMUM', label: 'Üst sınır' },
              { value: 'BOTH', label: 'Her iki sınır' },
            ]}
          />
        </FormField>
      </div>
      <fieldset className="space-y-1">
        <legend className="font-medium text-sm">Sayılacak durumlar</legend>
        <p className="text-fg-muted text-xs">
          Yedi olağan başvuru, inceleme ve ödeme durumu zorunludur. Taslak ve iptal ayrıca seçilir.
          İkame satırlar ayrı sayılır.
        </p>
        <p className="text-sm">
          Zorunlu:{' '}
          {MONTHLY_ORDINARY_STATUSES.map((status) => monthlyStatusLabels[status]).join(', ')}
        </p>
        {(['DRAFT', 'CANCELLED'] as const).map((status) => (
          <label key={status} className="mr-4 inline-flex items-center gap-1 text-sm">
            <input
              type="checkbox"
              checked={value.statuses.includes(status)}
              onChange={(e) =>
                patch({
                  statuses: canonicalMonthlyStatuses(
                    e.target.checked
                      ? [...value.statuses, status]
                      : value.statuses.filter((s) => s !== status),
                  ),
                })
              }
            />
            {monthlyStatusLabels[status]}
          </label>
        ))}
      </fieldset>
      <p className="text-fg-muted text-xs">
        Bu kural türünün kapsamı: ayrı fatura satırları, komut anındaki sayım havuzundaki faturalar,
        hedef aydan önceki tam takvim ayı ve tüm üyelerin kaynak ayda olması. Sağlık vaka türü
        bilinmeyen veya karışık adaylar gruplu sayımı engeller. Aktarım izni ayrıca gereklidir.
      </p>
      {Object.values(errors).map((message, i) => (
        <p key={i} role="alert" className="text-danger text-sm">
          {message}
        </p>
      ))}
    </div>
  );
}

export function BatchEligibilitySection() {
  const { t } = useTranslation();
  const ops = useOps();
  const store = useSessionStore();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const canDraft = useSession((s) => s.activeTenant?.canDraftHealthFinancePolicy === true);
  const canPublish = useSession((s) => s.activeTenant?.canPublishHealthFinancePolicy === true);
  const stepUp = useStepUp();
  const queryClient = useQueryClient();
  const base = ['admin-health-finance-policy', context, 'batch-eligibility'] as const;
  const head = useQuery({
    queryKey: [...base, 'head'],
    queryFn: () => ops.batchEligibility.head(tenantId),
    retry: false,
  });
  const schedules = useInfiniteQuery({
    queryKey: [...base, 'schedules'],
    initialPageParam: '' as string,
    queryFn: ({ pageParam }) =>
      ops.batchEligibility.schedules(tenantId, {
        limit: 50,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor || undefined,
    retry: false,
  });
  const activation = useQuery({
    queryKey: [...base, 'activation'],
    queryFn: () => ops.batchEligibility.activation(tenantId),
    retry: false,
  });
  const payers = useInfiniteQuery({
    queryKey: ['admin-health-finance-policy', context, 'payers'],
    initialPageParam: '' as string,
    queryFn: ({ pageParam }) =>
      ops.healthFinancePolicy.payers(tenantId, {
        limit: 100,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor || undefined,
    retry: false,
  });
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const detail = useQuery({
    queryKey: [...base, 'schedule', selectedId],
    queryFn: () => ops.batchEligibility.schedule(tenantId, selectedId!),
    enabled: !!selectedId,
    retry: false,
  });
  const publishedSchedule = useQuery({
    queryKey: [...base, 'schedule', head.data?.data.scheduleId],
    queryFn: () => ops.batchEligibility.schedule(tenantId, head.data!.data.scheduleId!),
    enabled: !!head.data?.data.scheduleId,
    retry: false,
  });
  const [rules, setRules] = useState<EvidenceRuleDraft[]>([]);
  const [reason, setReason] = useState<Reason | ''>('');
  const [publishReason, setPublishReason] = useState<Reason | ''>('');
  const [activationReason, setActivationReason] = useState<Reason | ''>('');
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [previewDates, setPreviewDates] = useState({
    payerId: '',
    batchPeriodFrom: '',
    batchPeriodTo: '',
    invoiceDate: '',
    domainCode: 'HEALTH',
  });
  const [preview, setPreview] = useState<Awaited<
    ReturnType<typeof ops.batchEligibility.preview>
  > | null>(null);
  const [readiness, setReadiness] = useState<Awaited<
    ReturnType<typeof ops.batchEligibility.previewActivation>
  > | null>(null);
  const [readinessHeadEtag, setReadinessHeadEtag] = useState('');
  const [acknowledged, setAcknowledged] = useState(false);
  const [review, setReview] = useState<PendingCommand | null>(null);
  const [pending, setPending] = useState<PendingCommand | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [notice, setNotice] = useState('');
  const [stale, setStale] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const currentHead = head.data?.data;
  const headEtag = head.data?.etag ?? '';
  const supportedSchedule = (
    schedule: Awaited<ReturnType<typeof ops.batchEligibility.schedule>> | undefined,
  ) =>
    !!schedule &&
    [1, 2].includes(schedule.schemaVersion) &&
    ['UNREFERENCED', 'REFERENCED', 'INTERPRETATION_PRESENT'].includes(schedule.sourceCoverage) &&
    schedule.sourceCoverage === sourceCoverage(schedule.sourceEvidence) &&
    schedule.sourceEvidence.length <= 16 &&
    schedule.sourceEvidence.every(
      (entry) => !!entry.ruleId && schedule.rules.some((rule) => rule.ruleId === entry.ruleId),
    ) &&
    schedule.rules.every(
      (rule) =>
        (!rule.monthlyCountException ||
          rule.monthlyCountException.definitionVersion === 'monthly-invoice-count-v1') &&
        !validateSourceEvidence(
          schedule.sourceEvidence.filter((entry) => entry.ruleId === rule.ruleId),
        ),
    );
  const detailSupported = supportedSchedule(detail.data);
  const visibleReadiness = readinessHeadEtag === headEtag ? readiness : null;
  const visibleReview =
    review?.etag === headEtag &&
    (review.kind !== 'publish' || (review.scheduleId === selectedId && detailSupported))
      ? review
      : null;
  const rows = schedules.data?.pages.flatMap((p) => p.items) ?? [];
  const payerOptions = payers.data?.pages.flatMap((p) => p.items) ?? [];

  async function refresh() {
    try {
      const fresh = await ops.batchEligibility.head(tenantId);
      if (directoryContextKey(store.getState()) !== context) return;
      queryClient.setQueryData([...base, 'head'], fresh);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: [...base, 'schedules'] }),
        queryClient.invalidateQueries({ queryKey: [...base, 'activation'] }),
        queryClient.invalidateQueries({ queryKey: [...base, 'schedule'] }),
      ]);
      setStale(false);
    } catch (error) {
      setProblem(problemOf(error));
    }
  }

  function latestHead() {
    return queryClient.getQueryData<Awaited<ReturnType<typeof ops.batchEligibility.head>>>([
      ...base,
      'head',
    ]);
  }

  function reviewRules(
    rules: BatchEligibilityRuleInput[],
    evidence: SourceEvidenceEntry[][] = [],
  ): ReviewRule[] {
    return rules.map((rule, index) => ({
      scope: rule.payerId
        ? `Ödeyen: ${payerOptions.find((payer) => payer.payerId === rule.payerId)?.displayName ?? rule.payerId}`
        : 'Kurum geneli',
      effectiveFrom: rule.effectiveFrom,
      effectiveTo: rule.effectiveTo,
      grouping: rule.grouping,
      carryOvers: rule.carryOvers.map((range) => ({
        sourceFrom: range.sourceFrom,
        sourceTo: range.sourceTo,
        targetFrom: range.targetFrom,
        targetTo: range.targetTo,
      })),
      monthlyCountException: rule.monthlyCountException ?? null,
      sourceEvidence: evidence[index] ?? [],
    }));
  }

  function freeze(
    kind: PendingCommand['kind'],
    body: object,
    etag: string,
    reviewDetails: ReviewDetails,
    scheduleId?: string,
  ) {
    const command = {
      kind,
      body: structuredClone(body),
      reviewDetails: structuredClone(reviewDetails),
      etag,
      ...(scheduleId ? { scheduleId } : {}),
      key: randomId(),
      context,
      actorId,
      tenantId,
    };
    setReview(command);
  }

  function stillAuthorized(command: PendingCommand) {
    const state = store.getState();
    return (
      state.status === 'authenticated' &&
      directoryContextKey(state) === command.context &&
      state.session?.actorId === command.actorId &&
      state.activeTenant?.tenant.id === command.tenantId &&
      state.activeTenant.canReadHealthFinancePolicy === true &&
      (command.kind === 'create'
        ? state.activeTenant.canDraftHealthFinancePolicy === true
        : state.activeTenant.canPublishHealthFinancePolicy === true)
    );
  }

  async function execute(command: PendingCommand) {
    if (busy || !stillAuthorized(command)) return;
    const retrying = uncertain && pending?.key === command.key;
    if (!retrying && latestHead()?.etag !== command.etag) {
      setStale(true);
      setReview(null);
      return;
    }
    if ((command.kind === 'create' && !canDraft) || (command.kind !== 'create' && !canPublish))
      return;
    setReview(null);
    setPending(command);
    setBusy(true);
    setProblem(null);
    setNotice('');
    try {
      const run = async () => {
        if (!stillAuthorized(command)) throw new Error('Authorization context changed');
        if (!retrying && latestHead()?.etag !== command.etag) {
          setStale(true);
          setPending(null);
          return undefined;
        }
        if (command.kind === 'create')
          return ops.batchEligibility.createSchedule(
            tenantId,
            command.body as Parameters<typeof ops.batchEligibility.createSchedule>[1],
            command.etag,
            command.key,
          );
        if (command.kind === 'publish')
          return ops.batchEligibility.publishSchedule(
            tenantId,
            command.scheduleId!,
            command.body as Parameters<typeof ops.batchEligibility.publishSchedule>[2],
            command.etag,
            command.key,
          );
        return ops.batchEligibility.activate(
          tenantId,
          command.body as Parameters<typeof ops.batchEligibility.activate>[1],
          command.etag,
          command.key,
        );
      };
      const result = await stepUp.run(run);
      if (!result) {
        setPending(null);
        return;
      }
      if (!stillAuthorized(command)) return;
      if (command.kind === 'create') {
        setSelectedId((result as { scheduleId: string }).scheduleId);
        setRules([]);
        setReason('');
      }
      setPending(null);
      setUncertain(false);
      setReadiness(null);
      setReadinessHeadEtag('');
      setAcknowledged(false);
      setNotice(
        command.kind === 'create'
          ? 'Tam öneri kaydedildi. Yayımlama ayrı yetkili kişi tarafından yapılır.'
          : command.kind === 'publish'
            ? 'Yeni kural takvimi yayımlandı.'
            : 'Yeni uygunluk kuralları etkinleştirildi.',
      );
      await refresh();
    } catch (error) {
      if (!stillAuthorized(command)) return;
      setProblem(problemOf(error));
      setUncertain(failureIsUncertain(error));
      if (!failureIsUncertain(error)) setPending(null);
      if (error instanceof ApiError && [409, 412].includes(error.status)) setStale(true);
    } finally {
      setBusy(false);
    }
  }

  function updateRule(index: number, patch: Partial<EvidenceRuleDraft>) {
    setRules((old) => old.map((r, i) => (i === index ? { ...r, ...patch } : r)));
    setFieldErrors({});
  }

  function saveProposal() {
    const errors = validateBatchEligibilityRules(rules);
    const evidenceCount = rules.reduce((total, rule) => total + rule.sourceEvidence.length, 0);
    if (evidenceCount > 16) errors.sourceEvidence = t('healthFinancePolicy.sourceEvidence.limit');
    rules.forEach((rule, index) => {
      const error = validateSourceEvidence(rule.sourceEvidence);
      if (error)
        errors[`rules.${index}.sourceEvidence`] = t(`healthFinancePolicy.sourceEvidence.${error}`);
    });
    setFieldErrors(errors);
    if (Object.keys(errors).length || !reason || !headEtag || !canDraft || stale) return;
    const complete: BatchEligibilityRuleInput[] = rules.map((r) => ({
      ruleId: r.ruleId,
      payerId: r.payerId || null,
      effectiveFrom: r.effectiveFrom,
      effectiveTo: r.effectiveTo || null,
      grouping: r.grouping,
      carryOvers: r.carryOvers,
      monthlyCountException: r.monthlyCountException
        ? completeMonthlyCountException({
            ...r.monthlyCountException,
            statuses: canonicalMonthlyStatuses(r.monthlyCountException.statuses),
          })
        : null,
    }));
    const evidence = rules.flatMap((rule) =>
      rule.sourceEvidence.map((entry) => ({
        ...completeSourceEvidence(entry),
        ruleId: rule.ruleId,
      })),
    );
    freeze(
      'create',
      {
        expectedHeadId: currentHead?.publicationId ?? null,
        reasonCode: reason,
        rules: complete,
        ...(evidence.length ? { sourceEvidence: evidence } : {}),
        supportedSourceEvidenceVersion: 1,
        supportedSchemaVersion: 2,
        supportedMonthlyCountExceptionDefinitionVersion: 'monthly-invoice-count-v1',
      },
      headEtag,
      {
        rules: reviewRules(
          complete,
          rules.map((rule) => rule.sourceEvidence),
        ),
        reasonCode: reason,
        expectedHeadId: currentHead?.publicationId ?? null,
      },
    );
  }

  function copyPublished() {
    if (!publishedSchedule.data) return;
    if (!supportedSchedule(publishedSchedule.data)) {
      setFieldErrors({ sourceEvidence: t('healthFinancePolicy.sourceEvidence.unknownVersion') });
      return;
    }
    setRules(
      publishedSchedule.data.rules.map((r) => ({
        ruleId: randomId(),
        sourceEvidence: publishedSchedule.data.sourceEvidence
          .filter((entry) => entry.ruleId === r.ruleId)
          .map(({ ruleId: _ruleId, ...entry }) => ({
            ...entry,
            note: entry.note ?? '',
            url: entry.url ?? '',
          })),
        payerId: r.payerId ?? '',
        effectiveFrom: r.effectiveFrom,
        effectiveTo: r.effectiveTo ?? '',
        grouping: r.grouping,
        carryOvers: r.carryOvers.map((c) => ({
          sourceFrom: c.sourceFrom,
          sourceTo: c.sourceTo,
          targetFrom: c.targetFrom,
          targetTo: c.targetTo,
        })),
        monthlyCountException: r.monthlyCountException ?? null,
      })),
    );
    setFieldErrors({});
  }

  async function checkReadiness() {
    if (!currentHead?.publicationId || !canPublish) return;
    setReadiness(null);
    setReadinessHeadEtag('');
    setAcknowledged(false);
    setProblem(null);
    try {
      const checkedEtag = headEtag;
      const value = await ops.batchEligibility.previewActivation(tenantId, {
        expectedPublicationId: currentHead.publicationId,
      });
      if (latestHead()?.etag !== checkedEtag || directoryContextKey(store.getState()) !== context)
        return;
      setReadiness(value);
      setReadinessHeadEtag(checkedEtag);
    } catch (error) {
      setProblem(problemOf(error));
    }
  }

  async function checkSavedPreview() {
    if (
      !selectedId ||
      !validCivil(previewDates.batchPeriodFrom) ||
      !validCivil(previewDates.batchPeriodTo) ||
      !validCivil(previewDates.invoiceDate) ||
      previewDates.batchPeriodFrom > previewDates.batchPeriodTo
    )
      return;
    setProblem(null);
    try {
      setPreview(
        await ops.batchEligibility.preview(tenantId, {
          scheduleId: selectedId,
          payerId: previewDates.payerId || null,
          batchPeriodFrom: previewDates.batchPeriodFrom,
          batchPeriodTo: previewDates.batchPeriodTo,
          domainCode: previewDates.domainCode,
          invoices: [{ invoiceDate: previewDates.invoiceDate, classificationKnown: false }],
        }),
      );
    } catch (error) {
      setProblem(problemOf(error));
    }
  }

  return (
    <section
      aria-label="İcmal uygunluğu"
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-5"
      data-testid="batch-eligibility-section"
    >
      <div>
        <h2 className="text-lg font-semibold">İcmal dönem ve gruplama kuralları</h2>
        <p className="text-fg-muted mt-1 text-sm">
          Bu ayrı takvim etkinleştirilince fatura tarihi icmal döneminde veya açıkça tanımlanmış bir
          aktarım aralığında olmalıdır. Sağlık icmallerinde isteğe bağlı olarak tüm faturaların aynı
          sağlık vaka türüne ait olması aranır.
        </p>
        <p className="text-fg-muted text-sm">
          Mevcut dokuz mali ayarın yürürlük takviminden bağımsızdır. Boş takvim dönem içi kabulü
          uygular; aktarım ve gruplama içermez.
        </p>
      </div>
      {head.isPending ? (
        <Spinner />
      ) : head.isError ? (
        <ProblemAlert problem={problemOf(head.error)} />
      ) : (
        <div className="flex flex-wrap gap-2 text-sm">
          <Badge tone={currentHead?.active ? 'success' : 'neutral'}>
            {currentHead?.active ? 'Etkin' : 'Etkin değil'}
          </Badge>
          <span>Yayın: {currentHead?.publicationId ?? 'Henüz yok'}</span>
          <span>Takvim: {currentHead?.scheduleId ?? 'Henüz yok'}</span>
        </div>
      )}
      {stale && (
        <div role="alert" className="text-danger text-sm">
          Kural başı değişti. Güncel başı yükleyip işlemi yeniden inceleyin.{' '}
          <Button size="sm" variant="secondary" onClick={() => void refresh()}>
            Yenile
          </Button>
        </div>
      )}
      {notice && (
        <p role="status" className="text-success text-sm">
          {notice}
        </p>
      )}
      {problem && <ProblemAlert problem={problem} />}
      {payers.isError && (
        <div className="text-sm">
          <ProblemAlert problem={problemOf(payers.error)} />
          <Button size="sm" variant="secondary" onClick={() => void payers.refetch()}>
            Ödeyenleri yeniden yükle
          </Button>
        </div>
      )}
      {payers.hasNextPage && (
        <Button
          size="sm"
          variant="secondary"
          loading={payers.isFetchingNextPage}
          onClick={() => void payers.fetchNextPage()}
        >
          Daha fazla ödeyen yükle
        </Button>
      )}
      {payers.isFetchNextPageError && (
        <Button size="sm" variant="secondary" onClick={() => void payers.fetchNextPage()}>
          Ödeyen sayfasını yeniden dene
        </Button>
      )}
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
        <div className="space-y-2">
          <h3 className="font-medium">Kaydedilmiş öneriler</h3>
          {schedules.isPending && <Spinner />}
          {schedules.isError && (
            <>
              <ProblemAlert problem={problemOf(schedules.error)} />
              <Button size="sm" variant="secondary" onClick={() => void schedules.refetch()}>
                Yeniden dene
              </Button>
            </>
          )}
          {rows.length === 0 && !schedules.isPending && !schedules.isError && (
            <p className="text-fg-muted text-sm">Henüz öneri yok.</p>
          )}
          {rows.map((row) => (
            <button
              key={row.id}
              type="button"
              onClick={() => {
                setSelectedId(row.id);
                setPreview(null);
              }}
              className="border-line hover:bg-surface-2 block w-full rounded border p-2 text-left text-sm"
              aria-pressed={selectedId === row.id}
            >
              <span className="font-mono text-xs break-all">{row.id}</span>
              <span className="block">
                {row.ruleCount} kural · {row.published ? 'Yayımlandı' : 'Yayımlanmadı'}
              </span>
            </button>
          ))}
          {schedules.hasNextPage && (
            <Button
              size="sm"
              variant="secondary"
              loading={schedules.isFetchingNextPage}
              onClick={() => void schedules.fetchNextPage()}
            >
              Daha fazla yükle
            </Button>
          )}
          {schedules.isFetchNextPageError && (
            <Button size="sm" variant="secondary" onClick={() => void schedules.fetchNextPage()}>
              Sayfayı yeniden dene
            </Button>
          )}
        </div>
        <div className="space-y-3">
          <h3 className="font-medium">Öneri ayrıntısı ve kayıtlı önizleme</h3>
          {detail.isPending && selectedId && <Spinner />}
          {detail.isError && (
            <>
              <ProblemAlert problem={problemOf(detail.error)} />
              <Button size="sm" variant="secondary" onClick={() => void detail.refetch()}>
                Yeniden dene
              </Button>
            </>
          )}
          {detail.data && (
            <>
              <p className="text-sm">
                Yazar: {detail.data.authorId} · Temel yayın:{' '}
                {detail.data.basePublicationId ?? 'İlk yayın'} ·{' '}
                {detail.data.published ? 'Yayımlandı' : 'Yayımlanmadı'}
              </p>
              {detail.data.rules.length === 0 && (
                <p className="text-sm">Boş takvim: yalnızca icmal dönemi uygulanır.</p>
              )}
              {!detailSupported && (
                <p role="alert" className="text-danger text-sm">
                  {t('healthFinancePolicy.sourceEvidence.unknownVersion')}
                </p>
              )}
              <SourceEvidenceSummary
                entries={detail.data.sourceEvidence}
                coverage={detail.data.sourceCoverage}
              />
              {detail.data.rules.map((rule) => (
                <div key={rule.ruleId} className="border-line rounded border p-3 text-sm">
                  <p>
                    {rule.payerId ? `Ödeyen ${rule.payerId}` : 'Kurum genelinde'} · [
                    {rule.effectiveFrom}, {rule.effectiveTo ?? 'süresiz'}) ·{' '}
                    {rule.grouping === 'NONE' ? 'Gruplama yok' : 'Sağlık vaka türüne göre gruplama'}
                  </p>
                  {rule.carryOvers.map((range) => (
                    <p key={range.exceptionId} className="text-fg-muted">
                      Kaynak {range.sourceFrom}–{range.sourceTo} → hedef {range.targetFrom}–
                      {range.targetTo}
                    </p>
                  ))}
                  {rule.monthlyCountException && (
                    <MonthlyExceptionSummary value={rule.monthlyCountException} />
                  )}
                  <SourceEvidenceSummary
                    entries={detail.data.sourceEvidence.filter(
                      (entry) => entry.ruleId === rule.ruleId,
                    )}
                  />
                </div>
              ))}
              <p className="text-fg-muted text-xs">
                Önizleme kayıtlı takvimi kullanır; gerçek fatura veya klinik sınıflandırma için
                yetki kararı değildir. Bu örnek tarih girdileri sayım havuzundaki faturaları veya
                gerçek fatura sayısını hesaplamaz; gerçek icmal önizlemesini aşağıdaki ayrı bölümde
                kullanın.
              </p>
              <div className="grid gap-2 sm:grid-cols-2">
                <FormField label="Ödeyen">
                  <Select
                    value={previewDates.payerId}
                    onChange={(e) => setPreviewDates((v) => ({ ...v, payerId: e.target.value }))}
                    options={[
                      { value: '', label: 'Kurum genelinde' },
                      ...payerOptions.map((p) => ({ value: p.payerId, label: p.displayName })),
                    ]}
                  />
                </FormField>
                <FormField label="Alan">
                  <Select
                    value={previewDates.domainCode}
                    onChange={(e) => setPreviewDates((v) => ({ ...v, domainCode: e.target.value }))}
                    options={[
                      { value: 'HEALTH', label: 'Sağlık' },
                      { value: 'ACCOMMODATION', label: 'Konaklama' },
                    ]}
                  />
                </FormField>
                {(['batchPeriodFrom', 'batchPeriodTo', 'invoiceDate'] as const).map((key) => (
                  <FormField
                    key={key}
                    label={
                      {
                        batchPeriodFrom: 'İcmal başlangıcı',
                        batchPeriodTo: 'İcmal bitişi',
                        invoiceDate: 'Fatura tarihi',
                      }[key]
                    }
                  >
                    <Input
                      type="date"
                      value={previewDates[key]}
                      onChange={(e) => setPreviewDates((v) => ({ ...v, [key]: e.target.value }))}
                    />
                  </FormField>
                ))}
              </div>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => void checkSavedPreview()}
                disabled={
                  !validCivil(previewDates.batchPeriodFrom) ||
                  !validCivil(previewDates.batchPeriodTo) ||
                  !validCivil(previewDates.invoiceDate)
                }
              >
                Kayıtlı takvimi önizle
              </Button>
              {preview && (
                <p role="status" className="text-sm">
                  Kaynak: {preview.origin} ·{' '}
                  {preview.grouping === 'NONE' ? 'Gruplama yok' : 'Sağlık gruplaması'} · Örnek
                  tarih:{' '}
                  {preview.results[0]?.eligible
                    ? 'Uygun'
                    : `Uygun değil (${preview.results[0]?.code ?? 'neden belirtilmedi'})`}
                </p>
              )}
              {canPublish && !detail.data.published && (
                <div className="border-line border-t pt-3 space-y-2">
                  <p className="text-sm">Yayın farklı bir yetkili tarafından yapılır.</p>
                  <FormField label="Yayın gerekçesi">
                    <Select
                      value={publishReason}
                      onChange={(e) => setPublishReason(e.target.value as Reason | '')}
                      options={reasonOptions}
                      placeholder="Gerekçe seçin"
                    />
                  </FormField>
                  <Button
                    size="sm"
                    disabled={
                      !publishReason ||
                      detail.data.authorId === actorId ||
                      !headEtag ||
                      stale ||
                      !!pending ||
                      !detailSupported
                    }
                    onClick={() =>
                      freeze(
                        'publish',
                        {
                          expectedHeadId: currentHead?.publicationId ?? null,
                          reasonCode: publishReason as Reason,
                          supportedSchemaVersion: 2,
                          supportedMonthlyCountExceptionDefinitionVersion:
                            'monthly-invoice-count-v1',
                          supportedSourceEvidenceVersion: 1,
                        },
                        headEtag,
                        {
                          rules: reviewRules(
                            detail.data.rules.map((rule) => ({
                              payerId: rule.payerId ?? null,
                              effectiveFrom: rule.effectiveFrom,
                              effectiveTo: rule.effectiveTo ?? null,
                              grouping: rule.grouping,
                              carryOvers: rule.carryOvers,
                              monthlyCountException: rule.monthlyCountException ?? null,
                            })),
                            detail.data.rules.map((rule) =>
                              detail.data.sourceEvidence.filter(
                                (entry) => entry.ruleId === rule.ruleId,
                              ),
                            ),
                          ),
                          reasonCode: publishReason as Reason,
                          authorId: detail.data.authorId,
                          expectedHeadId: currentHead?.publicationId ?? null,
                          scheduleId: detail.data.id,
                        },
                        detail.data.id,
                      )
                    }
                  >
                    Yayını incele
                  </Button>
                </div>
              )}
            </>
          )}
        </div>
      </div>
      {canDraft && (
        <div className="border-line border-t pt-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="font-medium">Tam takvim önerisi</h3>
            <Button
              size="sm"
              variant="secondary"
              disabled={!publishedSchedule.data || !!pending}
              onClick={copyPublished}
            >
              Yayını taslağa kopyala
            </Button>
          </div>
          <p className="text-fg-muted text-sm">
            Öneri mevcut takvimin tamamını değiştirir. Ödeyene özel kural, kurum kuralının tümünü ve
            aktarım aralıklarını değiştirir. Bitiş tarihi hariçtir.
          </p>
          {fieldErrors.rules && (
            <p role="alert" className="text-danger text-sm">
              {fieldErrors.rules}
            </p>
          )}
          {fieldErrors.sourceEvidence && (
            <p role="alert" className="text-danger text-sm">
              {fieldErrors.sourceEvidence}
            </p>
          )}
          {rules.map((rule, index) => (
            <fieldset
              key={index}
              className="border-line rounded border p-3 space-y-2"
              disabled={!!pending || busy}
            >
              <legend className="px-1 font-medium">Kural {index + 1}</legend>
              {fieldErrors[`rules.${index}`] && (
                <p role="alert" className="text-danger text-sm">
                  {fieldErrors[`rules.${index}`]}
                </p>
              )}
              <div className="grid gap-2 sm:grid-cols-2">
                <FormField label="Kapsam">
                  <Select
                    value={rule.payerId}
                    onChange={(e) => updateRule(index, { payerId: e.target.value })}
                    options={[
                      { value: '', label: 'Kurum geneli' },
                      ...payerOptions.map((p) => ({ value: p.payerId, label: p.displayName })),
                    ]}
                  />
                </FormField>
                <FormField label="Gruplama">
                  <Select
                    value={rule.grouping}
                    onChange={(e) =>
                      updateRule(index, { grouping: e.target.value as RuleDraft['grouping'] })
                    }
                    options={[
                      { value: 'NONE', label: 'Yok' },
                      { value: 'HEALTH_CASE_TYPE', label: 'Sağlık vaka türü (yalnızca sağlık)' },
                    ]}
                  />
                </FormField>
                <FormField label="Yürürlük başlangıcı">
                  <Input
                    type="date"
                    value={rule.effectiveFrom}
                    onChange={(e) => updateRule(index, { effectiveFrom: e.target.value })}
                  />
                </FormField>
                <FormField label="Yürürlük bitişi (hariç; boşsa süresiz)">
                  <Input
                    type="date"
                    value={rule.effectiveTo}
                    onChange={(e) => updateRule(index, { effectiveTo: e.target.value })}
                  />
                </FormField>
              </div>
              {Object.entries(fieldErrors)
                .filter(([key]) => key.startsWith(`rules.${index}.effective`))
                .map(([key, message]) => (
                  <p role="alert" key={key} className="text-danger text-sm">
                    {message}
                  </p>
                ))}
              {rule.monthlyCountException ? (
                <>
                  <MonthlyExceptionEditor
                    value={rule.monthlyCountException}
                    onChange={(monthlyCountException) =>
                      updateRule(index, { monthlyCountException })
                    }
                    errors={Object.fromEntries(
                      Object.entries(fieldErrors).filter(([key]) =>
                        key.startsWith(`rules.${index}.monthlyCountException`),
                      ),
                    )}
                  />
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => updateRule(index, { monthlyCountException: null })}
                  >
                    Aylık sayım istisnasını kaldır
                  </Button>
                </>
              ) : (
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() =>
                    updateRule(index, { monthlyCountException: emptyMonthlyCountException() })
                  }
                >
                  Aylık sayım istisnası ekle
                </Button>
              )}
              {rule.carryOvers.map((range, j) => (
                <div key={j} className="bg-surface-2 rounded p-2 space-y-2">
                  <p className="text-sm font-medium">Aktarım {j + 1}: iki aralık da dahil</p>
                  <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                    {(['sourceFrom', 'sourceTo', 'targetFrom', 'targetTo'] as const).map((key) => (
                      <FormField
                        key={key}
                        label={
                          {
                            sourceFrom: 'Kaynak başlangıcı',
                            sourceTo: 'Kaynak bitişi',
                            targetFrom: 'Hedef başlangıcı',
                            targetTo: 'Hedef bitişi',
                          }[key]
                        }
                      >
                        <Input
                          type="date"
                          value={range[key]}
                          onChange={(e) =>
                            updateRule(index, {
                              carryOvers: rule.carryOvers.map((c, k) =>
                                k === j ? { ...c, [key]: e.target.value } : c,
                              ),
                            })
                          }
                        />
                      </FormField>
                    ))}
                  </div>
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() =>
                      updateRule(index, { carryOvers: rule.carryOvers.filter((_, k) => k !== j) })
                    }
                  >
                    Aktarımı kaldır
                  </Button>
                  {Object.entries(fieldErrors)
                    .filter(([key]) => key.startsWith(`rules.${index}.carryOvers.${j}`))
                    .map(([key, message]) => (
                      <p role="alert" key={key} className="text-danger text-sm">
                        {message}
                      </p>
                    ))}
                </div>
              ))}
              <SourceEvidenceEditor
                entries={rule.sourceEvidence}
                onChange={(sourceEvidence) => updateRule(index, { sourceEvidence })}
                remaining={
                  16 -
                  rules.reduce((total, item) => total + item.sourceEvidence.length, 0) +
                  rule.sourceEvidence.length
                }
              />
              {fieldErrors[`rules.${index}.sourceEvidence`] && (
                <p role="alert" className="text-danger text-sm">
                  {fieldErrors[`rules.${index}.sourceEvidence`]}
                </p>
              )}
              <div className="flex gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={rule.carryOvers.length >= 100}
                  onClick={() =>
                    updateRule(index, { carryOvers: [...rule.carryOvers, emptyRange()] })
                  }
                >
                  Aktarım ekle
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => setRules((old) => old.filter((_, i) => i !== index))}
                >
                  Kuralı kaldır
                </Button>
              </div>
            </fieldset>
          ))}
          <Button
            size="sm"
            variant="secondary"
            disabled={rules.length >= 100 || !!pending}
            onClick={() => setRules((old) => [...old, emptyRule()])}
          >
            Kural ekle
          </Button>
          <FormField label="Öneri gerekçesi">
            <Select
              value={reason}
              onChange={(e) => setReason(e.target.value as Reason | '')}
              options={reasonOptions}
              placeholder="Gerekçe seçin"
            />
          </FormField>
          <Button
            size="sm"
            disabled={!reason || !!pending || stale || head.isError || head.isPending}
            onClick={saveProposal}
          >
            Tam öneriyi incele
          </Button>
        </div>
      )}
      <div className="border-line border-t pt-4 space-y-3">
        <h3 className="font-medium">Ayrı etkinleştirme</h3>
        {activation.isError && <ProblemAlert problem={problemOf(activation.error)} />}
        {activation.data?.active && (
          <p className="text-sm">
            Bu kural ailesi etkin. Sonraki yayınlar gelecekteki icmaller için geçerlidir.
          </p>
        )}
        {!activation.data?.active && canPublish && (
          <>
            <p className="text-sm">
              Etkinleştirme, dönem sınırını ve yapılandırılmış sağlık gruplamasını yeni koşullar
              olarak uygular. Önizleme yalnızca danışma amaçlıdır; gelecek taslakların kabulünü
              garanti etmez.
            </p>
            <Button
              size="sm"
              variant="secondary"
              disabled={!currentHead?.publicationId || stale}
              onClick={() => void checkReadiness()}
            >
              Etkinleştirme hazırlığını denetle
            </Button>
            {visibleReadiness && (
              <div className="border-line rounded border p-3 text-sm space-y-2">
                <p>
                  {visibleReadiness.ready ? 'Hazır' : 'Hazır değil'} · {visibleReadiness.ruleCount}{' '}
                  kural · {visibleReadiness.groupingEnabledCount} gruplama kuralı ·{' '}
                  {visibleReadiness.validatorVersion}
                </p>
                {visibleReadiness.blockers.map((code) => (
                  <p key={code} role="alert">
                    Engel: {code}
                  </p>
                ))}
                {visibleReadiness.impactUnavailable && (
                  <p>Taslak etkisi için fatura okuma yetkisi yok; etki sayısı sunulamıyor.</p>
                )}
                {visibleReadiness.impact && (
                  <p>
                    Danışma taraması: {visibleReadiness.impact.checked} denetlendi,{' '}
                    {visibleReadiness.impact.affected} etkilendi,{' '}
                    {visibleReadiness.impact.unsupported} sınıflandırılamadı ·{' '}
                    {visibleReadiness.impact.complete ? 'tam' : 'kısmi'}.
                  </p>
                )}
                <label className="flex items-start gap-2">
                  <input
                    type="checkbox"
                    checked={acknowledged}
                    onChange={(e) => setAcknowledged(e.target.checked)}
                  />
                  <span>
                    İcmal dönem sınırının ve yapılandırılmış gruplamanın yeni uygunluk koşulları
                    olarak uygulanacağını anlıyorum.
                  </span>
                </label>
                <FormField label="Etkinleştirme gerekçesi">
                  <Select
                    value={activationReason}
                    onChange={(e) => setActivationReason(e.target.value as Reason | '')}
                    options={reasonOptions}
                    placeholder="Gerekçe seçin"
                  />
                </FormField>
                <Button
                  size="sm"
                  disabled={
                    !visibleReadiness.ready ||
                    !acknowledged ||
                    !activationReason ||
                    !headEtag ||
                    !!pending ||
                    stale ||
                    visibleReadiness.checkedPublicationId !== currentHead?.publicationId ||
                    visibleReadiness.newGateAcknowledgementCode !== ACK ||
                    !publishedSchedule.data ||
                    publishedSchedule.data.authorId === actorId
                  }
                  onClick={() =>
                    freeze(
                      'activate',
                      {
                        expectedPublicationId: visibleReadiness.checkedPublicationId,
                        reviewFingerprint: visibleReadiness.reviewFingerprint,
                        acknowledgementCode: ACK,
                        reasonCode: activationReason as Reason,
                      },
                      headEtag,
                      {
                        rules: [],
                        reasonCode: activationReason as Reason,
                        publicationId: visibleReadiness.checkedPublicationId,
                        scheduleId: publishedSchedule.data!.id,
                        ruleCount: visibleReadiness.ruleCount,
                        groupingEnabledCount: visibleReadiness.groupingEnabledCount,
                        acknowledgementCode: ACK,
                      },
                    )
                  }
                >
                  Etkinleştirmeyi incele
                </Button>
              </div>
            )}
          </>
        )}
      </div>
      {uncertain && pending && (
        <div role="alert" className="space-x-2 text-sm">
          <span>
            Sonuç kesin değil. Aynı işlem anahtarıyla tekrar deneyin veya işlemi bırakıp başı
            yenileyin.
          </span>
          <Button size="sm" variant="secondary" onClick={() => void execute(pending)}>
            Aynı işlemi yeniden dene
          </Button>
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              setPending(null);
              setUncertain(false);
              void refresh();
            }}
          >
            Bırak ve yenile
          </Button>
        </div>
      )}
      <Dialog
        className="max-h-[90dvh] overflow-y-auto"
        open={!!visibleReview}
        onOpenChange={(open) => {
          if (!open) setReview(null);
        }}
        title="İcmal uygunluğu işlemini incele"
        actions={
          <>
            <Button variant="secondary" onClick={() => setReview(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              onClick={() => {
                if (visibleReview) void execute(visibleReview);
              }}
              disabled={busy}
            >
              Onayla
            </Button>
          </>
        }
      >
        {visibleReview && (
          <div className="max-h-[55vh] space-y-3 overflow-auto text-sm">
            {visibleReview.kind === 'create' && (
              <p>
                Tam takvim önerisi kaydedilecek. Eski öneri düzenlenmez; bu kayıt yayımlanıncaya
                kadar etkin değildir.
              </p>
            )}
            {visibleReview.kind === 'publish' && (
              <p>Kayıtlı takvim yeni yayın başı olur. Yazar ve yayıncı ayrı kişilerdir.</p>
            )}
            {visibleReview.kind === 'activate' && (
              <p>
                Dönem sınırı ve yapılandırılmış sağlık gruplaması yeni uygunluk koşulları olarak tek
                yönlü etkinleşir.
              </p>
            )}
            <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1 break-all">
              <dt className="text-fg-muted">Gerekçe</dt>
              <dd>
                {visibleReview.reviewDetails.reasonCode === 'OPERATING_REQUIREMENT'
                  ? 'İşletim gereksinimi'
                  : 'Yapılandırma düzeltmesi'}
              </dd>
              {visibleReview.kind !== 'activate' && (
                <>
                  <dt className="text-fg-muted">Temel yayın</dt>
                  <dd>{visibleReview.reviewDetails.expectedHeadId ?? 'İlk yayın'}</dd>
                </>
              )}
              {visibleReview.reviewDetails.scheduleId && (
                <>
                  <dt className="text-fg-muted">Takvim</dt>
                  <dd>{visibleReview.reviewDetails.scheduleId}</dd>
                </>
              )}
              {visibleReview.reviewDetails.authorId && (
                <>
                  <dt className="text-fg-muted">Yazar</dt>
                  <dd>{visibleReview.reviewDetails.authorId}</dd>
                </>
              )}
              {visibleReview.reviewDetails.publicationId && (
                <>
                  <dt className="text-fg-muted">Yayın</dt>
                  <dd>{visibleReview.reviewDetails.publicationId}</dd>
                </>
              )}
            </dl>
            {visibleReview.kind === 'activate' ? (
              <>
                <p>
                  {visibleReview.reviewDetails.ruleCount} kural ·{' '}
                  {visibleReview.reviewDetails.groupingEnabledCount} sağlık gruplaması kuralı
                </p>
                <p>Onaylanan koşul: İcmal dönem sınırı ve yapılandırılmış gruplama uygulanacak.</p>
                <p className="text-fg-muted text-xs">
                  Onay kodu: {visibleReview.reviewDetails.acknowledgementCode}
                </p>
              </>
            ) : (
              <>
                <p className="font-medium">
                  Tam takvim: {visibleReview.reviewDetails.rules.length} kural
                </p>
                <p>
                  {t('healthFinancePolicy.sourceEvidence.coverage')}:{' '}
                  {t(
                    `healthFinancePolicy.sourceEvidence.coverageValues.${sourceCoverage(visibleReview.reviewDetails.rules.flatMap((rule) => rule.sourceEvidence))}`,
                  )}
                </p>
                <p className="text-fg-muted text-xs">
                  {t('healthFinancePolicy.sourceEvidence.advisory')}
                </p>
                {visibleReview.reviewDetails.rules.length === 0 && (
                  <p>
                    Boş takvim: yalnızca dönem içi faturalar kabul edilir; aktarım ve gruplama
                    yoktur.
                  </p>
                )}
                {visibleReview.reviewDetails.rules.map((rule, index) => (
                  <div key={index} className="border-line rounded border p-2 space-y-1">
                    <p className="font-medium">
                      Kural {index + 1} · {rule.scope}
                    </p>
                    <p>
                      Yürürlük: [{rule.effectiveFrom}, {rule.effectiveTo ?? 'süresiz'}) · Bitiş
                      hariç
                    </p>
                    <p>
                      {rule.grouping === 'NONE'
                        ? 'Gruplama yok'
                        : 'Sağlık vaka türüne göre gruplama'}
                    </p>
                    {rule.carryOvers.length === 0 && <p>Aktarım aralığı yok</p>}
                    {rule.carryOvers.map((range, j) => (
                      <p key={j}>
                        Aktarım {j + 1}: kaynak {range.sourceFrom}–{range.sourceTo} → hedef{' '}
                        {range.targetFrom}–{range.targetTo} (iki aralık da dahil)
                      </p>
                    ))}
                    {rule.monthlyCountException && (
                      <MonthlyExceptionSummary value={rule.monthlyCountException} />
                    )}
                    <SourceEvidenceSummary entries={rule.sourceEvidence} />
                  </div>
                ))}
              </>
            )}
          </div>
        )}
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action="İcmal uygunluğu"
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
