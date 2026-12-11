import { ApiError, randomId, type PolicyActivateAdmissionPayerRequest } from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import {
  Button,
  Dialog,
  FormField,
  ProblemAlert,
  Select,
  Spinner,
  StepUpDialog,
} from '@kapsora/ui';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type Preview = Awaited<
  ReturnType<ReturnType<typeof useOps>['healthFinancePolicy']['previewAdmissionPayerActivation']>
>;
type Prepared = {
  body: PolicyActivateAdmissionPayerRequest;
  etag: string;
  key: string;
  context: string;
  tenantId: string;
  actorId: string;
  csrfToken: string | null;
};

function uncertain(error: unknown) {
  if (!(error instanceof ApiError)) return true;
  return (
    error.status === 0 ||
    error.status === 408 ||
    error.status === 429 ||
    error.status >= 500 ||
    error.problem.code === 'IDEMPOTENCY_IN_PROGRESS'
  );
}

export function AdmissionPayerActivationSection({
  headRevisionId,
  headEtag,
}: {
  headRevisionId: string | null;
  headEtag: string | undefined;
}) {
  const { t } = useTranslation();
  const ops = useOps();
  const store = useSessionStore();
  const stepUp = useStepUp();
  const stepUpRef = useRef(stepUp);
  useEffect(() => {
    stepUpRef.current = stepUp;
  }, [stepUp]);
  const tenantId = useTenantId();
  const queryClient = useQueryClient();
  const context = useSession(directoryContextKey);
  const canPublish = useSession((s) => s.activeTenant?.canPublishHealthFinancePolicy === true);
  const tenantName = useSession((s) => s.activeTenant?.tenant.displayName ?? '');
  const queryKey = ['admin-health-finance-policy', context, 'admission-payer-activation'];
  const activation = useQuery({
    queryKey,
    queryFn: () => ops.healthFinancePolicy.getAdmissionPayerActivation(tenantId),
    retry: false,
  });
  const [reason, setReason] = useState<Reason | ''>('');
  const [preview, setPreview] = useState<Preview | null>(null);
  const [previewKey, setPreviewKey] = useState('');
  const [acknowledged, setAcknowledged] = useState(false);
  const [review, setReview] = useState(false);
  const [prepared, setPrepared] = useState<Prepared | null>(null);
  const [busy, setBusy] = useState(false);
  const [retry, setRetry] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [notice, setNotice] = useState('');
  const generation = useRef(0);
  const inFlight = useRef(false);
  const mounted = useRef(true);
  const snapshotKey = [
    context,
    headRevisionId,
    headEtag,
    activation.data?.activation?.activationId ?? '',
  ].join('|');
  const visible = previewKey === snapshotKey ? preview : null;
  const ready =
    activation.isSuccess &&
    !activation.data.active &&
    !!visible?.ready &&
    visible.blockers.length === 0 &&
    visible.checkedScheduleRevisionId === headRevisionId &&
    visible.contextVersion === 'admission-payer-context-v1' &&
    !!visible.reviewFingerprint &&
    !!visible.baseActivationId &&
    !!visible.tenantZone &&
    visible.outcomeParityProven === false &&
    visible.lineageValidation === 'per_case_at_command' &&
    visible.errorOrderChange === 'payer_context_before_window_decision';

  useEffect(() => {
    generation.current += 1;
    stepUpRef.current.cancel();
    queueMicrotask(() => {
      if (!mounted.current) return;
      setPreview(null);
      setAcknowledged(false);
      setReview(false);
      setProblem(null);
      if (!inFlight.current) setBusy(false);
    });
  }, [snapshotKey]);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      stepUpRef.current.cancel();
    };
  }, []);

  function current(command: Prepared) {
    const state = store.getState();
    return (
      mounted.current &&
      directoryContextKey(state) === command.context &&
      state.status === 'authenticated' &&
      state.activeTenant?.tenant.id === command.tenantId &&
      state.session?.actorId === command.actorId &&
      state.csrfToken === command.csrfToken &&
      state.activeTenant.canReadHealthFinancePolicy === true &&
      state.activeTenant.canPublishHealthFinancePolicy === true
    );
  }

  async function check() {
    if (!activation.isSuccess || activation.data.active || !headRevisionId || !headEtag || prepared)
      return;
    const run = ++generation.current;
    setPreview(null);
    setAcknowledged(false);
    setProblem(null);
    setBusy(true);
    try {
      const result = await ops.healthFinancePolicy.previewAdmissionPayerActivation(tenantId, {
        expectedHeadRevisionId: headRevisionId,
      });
      if (mounted.current && run === generation.current) {
        setPreview(result);
        setPreviewKey(snapshotKey);
      }
    } catch (error) {
      if (mounted.current && run === generation.current) setProblem(problemOf(error));
    } finally {
      if (mounted.current && run === generation.current) setBusy(false);
    }
  }

  async function send(command: Prepared) {
    if (inFlight.current || !current(command)) return;
    inFlight.current = true;
    setBusy(true);
    setProblem(null);
    try {
      const result = await stepUp.run(() => {
        if (!current(command)) throw new Error('Authorization context changed');
        return ops.healthFinancePolicy.activateAdmissionPayer(
          command.tenantId,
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
      setPrepared(null);
      setRetry(false);
      setPreview(null);
      setAcknowledged(false);
      setReview(false);
      setNotice(
        `${t('healthFinancePolicy.admissionPayerActivation.activated')} ${result.activationId}`,
      );
      await Promise.allSettled([
        queryClient.invalidateQueries({ queryKey }),
        queryClient.invalidateQueries({
          queryKey: ['admin-health-finance-policy', context, 'head'],
        }),
      ]);
    } catch (error) {
      if (!current(command)) return;
      setProblem(problemOf(error));
      if (uncertain(error)) setRetry(true);
      else {
        setPrepared(null);
        setPreview(null);
        setAcknowledged(false);
        setReview(false);
      }
    } finally {
      inFlight.current = false;
      if (current(command)) setBusy(false);
    }
  }

  function confirm() {
    if (
      !ready ||
      !acknowledged ||
      !reason ||
      !headRevisionId ||
      !headEtag ||
      !visible?.reviewFingerprint ||
      !visible.tenantZone ||
      !canPublish ||
      prepared
    )
      return;
    const state = store.getState();
    if (
      state.status !== 'authenticated' ||
      !state.session ||
      !state.activeTenant?.canReadHealthFinancePolicy ||
      !state.activeTenant.canPublishHealthFinancePolicy
    )
      return;
    const command: Prepared = {
      body: {
        expectedHeadRevisionId: headRevisionId,
        reviewFingerprint: visible.reviewFingerprint,
        tenantZone: visible.tenantZone,
        contextVersion: 'admission-payer-context-v1',
        reasonCode: reason,
      },
      etag: headEtag,
      key: randomId(),
      context: directoryContextKey(state),
      tenantId: state.activeTenant.tenant.id,
      actorId: state.session.actorId,
      csrfToken: state.csrfToken,
    };
    setPrepared(command);
    setReview(false);
    void send(command);
  }

  return (
    <section
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
      aria-label={t('healthFinancePolicy.admissionPayerActivation.title')}
    >
      <h2 className="text-lg font-semibold">
        {t('healthFinancePolicy.admissionPayerActivation.title')}
      </h2>
      <p className="text-fg-muted text-sm">
        {t('healthFinancePolicy.admissionPayerActivation.explanation')}
      </p>
      {activation.isPending && <Spinner />}
      {activation.isError && <ProblemAlert problem={problemOf(activation.error)} />}
      {problem && <ProblemAlert problem={problem} />}
      {notice && (
        <p role="status" className="text-success text-sm">
          {notice}
        </p>
      )}
      <p className="break-all text-sm">
        {t('healthFinancePolicy.activation.target')}:{' '}
        {headRevisionId ?? t('healthFinancePolicy.activation.noPublished')}
      </p>
      {activation.data?.active && activation.data.activation ? (
        <p role="status" className="break-all text-sm">
          {t('healthFinancePolicy.admissionPayerActivation.current')}:{' '}
          {activation.data.activation.activationId} · {activation.data.activation.tenantZone}
        </p>
      ) : activation.isSuccess ? (
        <p className="text-fg-muted text-sm">
          {t('healthFinancePolicy.admissionPayerActivation.none')}
        </p>
      ) : null}
      {activation.isSuccess && !activation.data.active && (
        <Button
          variant="secondary"
          disabled={!headRevisionId || !headEtag || !!prepared || busy}
          onClick={() => void check()}
        >
          {t('healthFinancePolicy.activation.check')}
        </Button>
      )}
      {visible && (
        <div className="border-line border-t pt-3 space-y-2 text-sm">
          <p role="status">
            {ready
              ? t('healthFinancePolicy.activation.ready')
              : t('healthFinancePolicy.activation.blocked')}
          </p>
          <p>{t('healthFinancePolicy.admissionPayerActivation.scope')}</p>
          <p>{t('healthFinancePolicy.admissionPayerActivation.validation')}</p>
          <p>{t('healthFinancePolicy.admissionPayerActivation.errorOrder')}</p>
          <p>{t('healthFinancePolicy.admissionPayerActivation.outcomeParity')}</p>
          <p>
            {t('healthFinancePolicy.admissionPayerActivation.zone')}: {visible.tenantZone}
          </p>
          <p>
            {t('healthFinancePolicy.admissionPayerActivation.coverage', {
              dates: visible.coverageDatePartitions,
              payers: visible.coveragePayerContexts,
            })}
          </p>
          {[...new Set(visible.blockers)].map((code) => (
            <p key={code} role="alert">
              {t(`healthFinancePolicy.admissionPayerActivation.blockers.${code}`, {
                defaultValue: code,
              })}
            </p>
          ))}
          {canPublish && ready && !prepared && (
            <>
              <FormField label={t('healthFinancePolicy.reason')}>
                <Select
                  value={reason}
                  onChange={(event) => setReason(event.target.value as Reason | '')}
                  placeholder={t('healthFinancePolicy.choose')}
                  options={(['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'] as const).map(
                    (value) => ({ value, label: t(`tenantSettings.reasons.${value}`) }),
                  )}
                />
              </FormField>
              <label className="flex items-start gap-2">
                <input
                  type="checkbox"
                  checked={acknowledged}
                  onChange={(event) => setAcknowledged(event.target.checked)}
                />
                <span>{t('healthFinancePolicy.admissionPayerActivation.acknowledge')}</span>
              </label>
              <Button disabled={!reason || !acknowledged || busy} onClick={() => setReview(true)}>
                {t('healthFinancePolicy.activation.review')}
              </Button>
            </>
          )}
        </div>
      )}
      {retry && prepared && (
        <div role="status" className="space-x-2">
          <span>{t('healthFinancePolicy.uncertain')}</span>
          <Button
            disabled={busy || !canPublish || prepared.context !== context}
            onClick={() => void send(prepared)}
          >
            {t('healthFinancePolicy.retrySame')}
          </Button>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              setPrepared(null);
              setRetry(false);
              setPreview(null);
              setAcknowledged(false);
              void queryClient.invalidateQueries({ queryKey });
            }}
          >
            {t('healthFinancePolicy.abandon')}
          </Button>
        </div>
      )}
      <Dialog
        open={review && ready}
        onOpenChange={(open) => {
          if (!open) setReview(false);
        }}
        title={t('healthFinancePolicy.admissionPayerActivation.reviewTitle')}
        description={tenantName}
        actions={
          <div className="flex w-full min-w-0 flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button
              className="h-auto min-h-10 w-full whitespace-normal text-center sm:w-auto"
              variant="secondary"
              onClick={() => setReview(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button
              className="h-auto min-h-10 w-full whitespace-normal text-center sm:w-auto"
              disabled={!ready || !reason || !acknowledged || !canPublish}
              onClick={confirm}
            >
              {t('healthFinancePolicy.admissionPayerActivation.activate')}
            </Button>
          </div>
        }
      >
        <p className="break-all text-sm">
          {headRevisionId} · {visible?.tenantZone} · {visible?.reviewFingerprint}
        </p>
        <p className="text-sm">{t('healthFinancePolicy.admissionPayerActivation.acknowledge')}</p>
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action={t('healthFinancePolicy.admissionPayerActivation.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
