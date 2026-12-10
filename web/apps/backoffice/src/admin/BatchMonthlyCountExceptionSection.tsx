import { ApiError, randomId } from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import {
  Button,
  Dialog,
  FormField,
  Input,
  ProblemAlert,
  Select,
  Spinner,
  StepUpDialog,
} from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { MonthlyExceptionSummary } from './BatchEligibilitySection';

type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type Prepared = {
  body: {
    expectedEligibilityPublicationId: string;
    reviewFingerprint: string;
    acknowledgementCode: 'enforce_monthly_batch_count_exception_v1';
    reasonCode: Reason;
  };
  etag: string;
  key: string;
  context: string;
  actorId: string;
  tenantId: string;
  csrfToken: string | null;
};
type ReviewSnapshot = {
  readiness: Awaited<
    ReturnType<ReturnType<typeof useOps>['batchEligibility']['previewMonthlyActivation']>
  >;
  schedule: Awaited<ReturnType<ReturnType<typeof useOps>['batchEligibility']['schedule']>>;
  publicationId: string;
  etag: string;
  context: string;
  actorId: string;
  tenantId: string;
  csrfToken: string | null;
  reason: Reason;
};
const uncertain = (error: unknown) =>
  !(error instanceof ApiError) ||
  error.status === 0 ||
  error.status === 408 ||
  error.status === 429 ||
  error.status >= 500 ||
  error.problem.code === 'IDEMPOTENCY_IN_PROGRESS';

export function BatchMonthlyCountExceptionSection() {
  const ops = useOps();
  const store = useSessionStore();
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const canPublish = useSession((s) => s.activeTenant?.canPublishHealthFinancePolicy === true);
  const tenantName = useSession((s) => s.activeTenant?.tenant.displayName ?? '');
  const stepUp = useStepUp();
  const queryClient = useQueryClient();
  const base = ['admin-health-finance-policy', context, 'batch-eligibility'] as const;
  const head = useQuery({
    queryKey: [...base, 'head'],
    queryFn: () => ops.batchEligibility.head(tenantId),
    retry: false,
  });
  const activation = useQuery({
    queryKey: [...base, 'monthly-activation'],
    queryFn: () => ops.batchEligibility.monthlyActivation(tenantId),
    retry: false,
  });
  const published = useQuery({
    queryKey: [...base, 'schedule', head.data?.data.scheduleId],
    queryFn: () => ops.batchEligibility.schedule(tenantId, head.data!.data.scheduleId!),
    enabled: !!head.data?.data.scheduleId,
    retry: false,
  });
  const [readiness, setReadiness] = useState<Awaited<
    ReturnType<typeof ops.batchEligibility.previewMonthlyActivation>
  > | null>(null);
  const [readinessPublication, setReadinessPublication] = useState('');
  const [reason, setReason] = useState<Reason | ''>('');
  const [reviewSnapshot, setReviewSnapshot] = useState<ReviewSnapshot | null>(null);
  const [acknowledged, setAcknowledged] = useState(false);
  const [prepared, setPrepared] = useState<Prepared | null>(null);
  const [retry, setRetry] = useState(false);
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [notice, setNotice] = useState('');
  const [batchId, setBatchId] = useState('');
  const [factual, setFactual] = useState<{
    key: string;
    result: Awaited<ReturnType<typeof ops.batchEligibility.previewMonthlyBatch>>;
  } | null>(null);
  const previewGeneration = useRef(0);
  const batchIdRef = useRef('');
  const publicationId = head.data?.data.publicationId ?? null;
  const visible = readinessPublication === publicationId ? readiness : null;
  const ready =
    !!visible?.ready &&
    !visible.active &&
    visible.blockers.length === 0 &&
    !!visible.reviewFingerprint &&
    visible.checkedEligibilityPublicationId === publicationId &&
    !!published.data &&
    published.data.id === head.data?.data.scheduleId;
  const factualKey = [context, tenantId, actorId, batchId.trim()].join('|');
  const visibleFactual = factual?.key === factualKey ? factual.result : null;
  const reviewCurrent =
    !!reviewSnapshot &&
    reviewSnapshot.context === context &&
    reviewSnapshot.tenantId === tenantId &&
    reviewSnapshot.actorId === actorId &&
    reviewSnapshot.csrfToken === store.getState().csrfToken &&
    reviewSnapshot.publicationId === publicationId &&
    reviewSnapshot.etag === head.data?.etag;

  useEffect(() => {
    previewGeneration.current += 1;
    queueMicrotask(() => {
      setFactual(null);
      setReviewSnapshot(null);
      setAcknowledged(false);
    });
  }, [context, tenantId, actorId]);

  function current(command: Prepared) {
    const state = store.getState();
    return (
      state.status === 'authenticated' &&
      directoryContextKey(state) === command.context &&
      state.session?.actorId === command.actorId &&
      state.csrfToken === command.csrfToken &&
      state.activeTenant?.tenant.id === command.tenantId &&
      state.activeTenant.canReadHealthFinancePolicy === true &&
      state.activeTenant.canPublishHealthFinancePolicy === true
    );
  }

  async function checkReadiness() {
    if (!publicationId || !canPublish || busy || prepared) return;
    setReadiness(null);
    setProblem(null);
    setBusy(true);
    try {
      const checked = publicationId;
      const result = await ops.batchEligibility.previewMonthlyActivation(tenantId, {
        expectedEligibilityPublicationId: checked,
      });
      if (
        directoryContextKey(store.getState()) === context &&
        head.data?.data.publicationId === checked
      ) {
        setReadiness(result);
        setReadinessPublication(checked);
      }
    } catch (error) {
      setProblem(problemOf(error));
    } finally {
      setBusy(false);
    }
  }

  async function send(command: Prepared) {
    if (busy || !current(command)) return;
    if (
      !retry &&
      (head.data?.etag !== command.etag ||
        head.data?.data.publicationId !== command.body.expectedEligibilityPublicationId)
    ) {
      setConflict(true);
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      const result = await stepUp.run(() => {
        if (!current(command)) throw new Error('Authorization context changed');
        return ops.batchEligibility.activateMonthly(
          tenantId,
          command.body,
          command.etag,
          command.key,
        );
      });
      if (!current(command)) return;
      if (!result) {
        setRetry(true);
        return;
      }
      setNotice(`Aylık sayım istisnası etkinleştirildi: ${result.activationId}`);
      setPrepared(null);
      setRetry(false);
      setReviewSnapshot(null);
      setReadiness(null);
      await Promise.allSettled([
        queryClient.invalidateQueries({ queryKey: [...base, 'monthly-activation'] }),
        queryClient.invalidateQueries({ queryKey: [...base, 'head'] }),
      ]);
    } catch (error) {
      if (!current(command)) return;
      setProblem(problemOf(error));
      if (uncertain(error)) setRetry(true);
      else {
        setPrepared(null);
        setReviewSnapshot(null);
        setReadiness(null);
        if (error instanceof ApiError && [409, 412, 428].includes(error.status)) setConflict(true);
      }
    } finally {
      setBusy(false);
    }
  }

  function confirm() {
    const snapshot = reviewSnapshot;
    if (
      !snapshot ||
      !reviewCurrent ||
      !acknowledged ||
      !canPublish ||
      prepared ||
      !snapshot.readiness.ready ||
      snapshot.readiness.blockers.length
    )
      return;
    const command: Prepared = {
      body: {
        expectedEligibilityPublicationId: snapshot.publicationId,
        reviewFingerprint: snapshot.readiness.reviewFingerprint,
        acknowledgementCode: 'enforce_monthly_batch_count_exception_v1',
        reasonCode: snapshot.reason,
      },
      etag: snapshot.etag,
      key: randomId(),
      context: snapshot.context,
      actorId: snapshot.actorId,
      tenantId: snapshot.tenantId,
      csrfToken: snapshot.csrfToken,
    };
    setPrepared(command);
    setReviewSnapshot(null);
    void send(command);
  }

  function openReview() {
    if (
      !ready ||
      !visible ||
      !published.data ||
      !reason ||
      !publicationId ||
      !head.data?.etag ||
      !canPublish ||
      prepared
    )
      return;
    setReviewSnapshot(
      structuredClone({
        readiness: visible,
        schedule: published.data,
        publicationId,
        etag: head.data.etag,
        context,
        actorId,
        tenantId,
        csrfToken: store.getState().csrfToken,
        reason,
      }),
    );
    setAcknowledged(false);
  }

  async function previewBatch() {
    if (!batchId.trim()) return;
    setProblem(null);
    setFactual(null);
    const run = ++previewGeneration.current;
    const requestedBatchId = batchId.trim();
    const requestedKey = [context, tenantId, actorId, requestedBatchId].join('|');
    const stillCurrent = () => {
      const state = store.getState();
      return (
        run === previewGeneration.current &&
        directoryContextKey(state) === context &&
        state.activeTenant?.tenant.id === tenantId &&
        state.session?.actorId === actorId &&
        batchIdRef.current.trim() === requestedBatchId
      );
    };
    try {
      const result = await ops.batchEligibility.previewMonthlyBatch(tenantId, {
        batchId: requestedBatchId,
      });
      if (stillCurrent()) setFactual({ key: requestedKey, result });
    } catch (error) {
      if (stillCurrent()) setProblem(problemOf(error));
    }
  }

  return (
    <section
      aria-label="Aylık icmal sayısı istisnası"
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
    >
      <h2 className="text-lg font-semibold">Aylık icmal sayısı istisnası</h2>
      <p className="text-fg-muted text-sm">
        Yeni davranış yalnızca ayrı etkinleştirme ile uygulanır. Sayısal sınırlar ve icmal uygunluğu
        etkin olmalıdır. Etkinleştirme tek yönlüdür; sonraki yayımlanmış takvimden istisnayı
        kaldırmak düzeltme yoludur.
      </p>
      {head.isPending || activation.isPending ? <Spinner /> : null}
      {head.isError && <ProblemAlert problem={problemOf(head.error)} />}
      {activation.isError && <ProblemAlert problem={problemOf(activation.error)} />}
      {problem && <ProblemAlert problem={problem} />}
      {notice && (
        <p role="status" className="text-success text-sm">
          {notice}
        </p>
      )}
      <p className="break-all text-sm">Uygunluk yayını: {publicationId ?? 'Henüz yok'}</p>
      {activation.data?.active ? (
        <p role="status" className="break-all text-sm">
          Etkinleştirme: {activation.data.activation?.id} · Bölge:{' '}
          {activation.data.activation?.capturedZone}
        </p>
      ) : (
        <p className="text-fg-muted text-sm">Aylık istisna henüz etkin değil.</p>
      )}
      {conflict && (
        <div role="alert" className="space-x-2">
          <span>Politika başı değişti; yeniden inceleyin.</span>
          <Button
            variant="secondary"
            onClick={() => {
              setConflict(false);
              setReadiness(null);
              void queryClient.invalidateQueries({ queryKey: base });
            }}
          >
            Yenile
          </Button>
        </div>
      )}
      {canPublish && !activation.data?.active && (
        <Button
          variant="secondary"
          disabled={!publicationId || busy || !!prepared || conflict}
          onClick={() => void checkReadiness()}
        >
          Etkinleştirme koşullarını denetle
        </Button>
      )}
      {visible && (
        <div className="border-line border-t pt-3 space-y-2 text-sm">
          <p role="status">
            {ready ? 'Hazır' : 'Hazır değil'} · {visible.exceptionRuleCount} istisna kuralı · Bölge:{' '}
            {visible.capturedZone}
          </p>
          <p className="break-all">
            Sayısal takvim: {visible.checkedCountScheduleId ?? 'yok'} · Sayısal etkinleştirme:{' '}
            {visible.checkedCountActivationId ?? 'yok'}
          </p>
          <p className="break-all">
            Uygunluk yayını: {visible.checkedEligibilityPublicationId} · Uygunluk etkinleştirme:{' '}
            {visible.checkedEligibilityActivationId ?? 'yok'}
          </p>
          {visible.blockers.map((blocker) => (
            <p role="alert" key={blocker}>
              {blocker}
            </p>
          ))}
          {ready && canPublish && !prepared && (
            <>
              <FormField label="Gerekçe">
                <Select
                  value={reason}
                  placeholder="Seçin"
                  onChange={(e) => setReason(e.target.value as Reason | '')}
                  options={[
                    { value: 'OPERATING_REQUIREMENT', label: 'İşletim gereksinimi' },
                    { value: 'CORRECT_CONFIGURATION', label: 'Yapılandırma düzeltmesi' },
                  ]}
                />
              </FormField>
              <Button disabled={!reason || busy} onClick={openReview}>
                Tam etkiyi incele
              </Button>
            </>
          )}
        </div>
      )}
      {retry && prepared && (
        <div role="status" className="space-x-2">
          <span>Sonuç belirsiz; aynı işlem anahtarıyla yeniden deneyin.</span>
          <Button
            disabled={busy || !canPublish || prepared.context !== context}
            onClick={() => void send(prepared)}
          >
            Aynı işlemi yinele
          </Button>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              setPrepared(null);
              setRetry(false);
              setReadiness(null);
            }}
          >
            Vazgeç
          </Button>
        </div>
      )}
      <div className="border-line border-t pt-3 space-y-2">
        <h3 className="font-medium">Gerçek icmal önizlemesi</h3>
        <p className="text-fg-muted text-sm">
          Yetkili, kaydedilmiş bir icmalin komut anındaki verileriyle danışma amaçlı karar verir.
          Son gönderim yeniden değerlendirir.
        </p>
        <FormField label="İcmal kimliği">
          <Input
            value={batchId}
            onChange={(e) => {
              batchIdRef.current = e.target.value;
              previewGeneration.current += 1;
              setBatchId(e.target.value);
              setFactual(null);
            }}
          />
        </FormField>
        <Button variant="secondary" disabled={!batchId.trim()} onClick={() => void previewBatch()}>
          İcmali önizle
        </Button>
        {visibleFactual && (
          <div role="status" className="text-sm space-y-1">
            <p>
              {visibleFactual.applied ? 'İstisna uygulanır' : 'İstisna uygulanmaz'} · Gerekçe:{' '}
              {visibleFactual.reason}
            </p>
            <p>
              Kaynak ay: {visibleFactual.sourceFrom ?? 'uygulanmıyor'} –{' '}
              {visibleFactual.sourceTo ?? 'uygulanmıyor'}
            </p>
            <p>
              Özgün sınırlar: {visibleFactual.originalMinimum}–{visibleFactual.originalMaximum} ·
              Etkin sınırlar: {visibleFactual.effectiveMinimum}–{visibleFactual.effectiveMaximum}
            </p>
            <p>
              Sayım havuzundaki fatura adedi: {visibleFactual.populationCount ?? 'hesaplanmadı'} ·
              Kapsam ve sayım seçimleri aşağıdaki yayımlanmış tanımdadır.
            </p>
            <p>
              Tarih: {visibleFactual.dateBasis ?? 'yok'} · Havuz: {visibleFactual.cohort ?? 'yok'} ·
              Gruplama: {visibleFactual.populationGrouping ?? 'yok'}
            </p>
            <p>Sayılacak durumlar: {visibleFactual.statusSet.join(', ') || 'yok'}</p>
          </div>
        )}
      </div>
      <Dialog
        className="max-h-[90dvh] overflow-y-auto"
        open={reviewCurrent}
        onOpenChange={(open) => {
          if (!open) {
            setReviewSnapshot(null);
            setAcknowledged(false);
          }
        }}
        title="Aylık istisnayı etkinleştir"
        description={tenantName}
        actions={
          <>
            <Button variant="secondary" onClick={() => setReviewSnapshot(null)}>
              Vazgeç
            </Button>
            <Button disabled={!reviewCurrent || !canPublish || !acknowledged} onClick={confirm}>
              Etkinleştir
            </Button>
          </>
        }
      >
        <div className="space-y-2 text-sm">
          <p>
            Bu yeni istisna davranışıdır; eski kurallarla eşdeğerlik iddiası yoktur. Sayısal
            sınırların kaldırılması, aktarım veya başka uygunluk koşullarını kaldırmaz.
          </p>
          <p className="break-all">
            İnceleme izi: {reviewSnapshot?.readiness.reviewFingerprint} · Bölge:{' '}
            {reviewSnapshot?.readiness.capturedZone}
          </p>
          <p className="break-all">
            Sayısal takvim/etkinleştirme: {reviewSnapshot?.readiness.checkedCountScheduleId} /{' '}
            {reviewSnapshot?.readiness.checkedCountActivationId} · Uygunluk yayını/etkinleştirme:{' '}
            {reviewSnapshot?.readiness.checkedEligibilityPublicationId} /{' '}
            {reviewSnapshot?.readiness.checkedEligibilityActivationId}
          </p>
          <p>
            Gerekçe:{' '}
            {reviewSnapshot?.reason === 'OPERATING_REQUIREMENT'
              ? 'İşletim gereksinimi'
              : 'Yapılandırma düzeltmesi'}
          </p>
          <p>Etkinleşecek tam yayımlanmış takvim:</p>
          {reviewSnapshot?.schedule.rules.map((rule) => (
            <div key={rule.ruleId} className="border-line rounded border p-2 space-y-1">
              <p>
                Ödeyen: {rule.payerId ?? 'kurum geneli'} · [{rule.effectiveFrom},{' '}
                {rule.effectiveTo ?? 'süresiz'}) · Gruplama: {rule.grouping}
              </p>
              {rule.carryOvers.map((range) => (
                <p key={range.exceptionId}>
                  Aktarım: {range.sourceFrom}–{range.sourceTo} → {range.targetFrom}–{range.targetTo}
                </p>
              ))}
              {rule.monthlyCountException ? (
                <MonthlyExceptionSummary value={rule.monthlyCountException} />
              ) : (
                <p>Aylık sayım istisnası yok.</p>
              )}
            </div>
          ))}
          <label className="flex items-start gap-2">
            <input
              type="checkbox"
              checked={acknowledged}
              onChange={(e) => setAcknowledged(e.target.checked)}
            />
            <span>
              Yeni aylık sayım istisnasının seçili alt/üst sınırları kaldırabileceğini ve
              etkinleştirmenin tek yönlü olduğunu onaylıyorum.
            </span>
          </label>
        </div>
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action="Aylık icmal sayısı istisnası"
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
