import { ApiError, randomId, type PolicyBatchCountActivateRequest } from '@kapsora/api-client';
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
  ReturnType<ReturnType<typeof useOps>['healthFinancePolicy']['previewBatchCountActivation']>
>;
type Prepared = {
  body: PolicyBatchCountActivateRequest;
  etag: string;
  key: string;
  context: string;
  tenantId: string;
  actorId: string;
  csrfToken: string | null;
};

function uncertain(error: unknown) {
  return (
    !(error instanceof ApiError) ||
    error.status === 0 ||
    error.status === 408 ||
    error.status === 429 ||
    error.status >= 500 ||
    error.problem.code === 'IDEMPOTENCY_IN_PROGRESS'
  );
}

export function BatchCountActivationSection({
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
  const queryKey = ['admin-health-finance-policy', context, 'batch-count-activation'];
  const activation = useQuery({
    queryKey,
    queryFn: () => ops.healthFinancePolicy.getBatchCountActivation(tenantId),
    retry: false,
  });
  const [reason, setReason] = useState<Reason | ''>('');
  const [readiness, setReadiness] = useState<Preview | null>(null);
  const [readinessKey, setReadinessKey] = useState('');
  const [review, setReview] = useState(false);
  const [prepared, setPrepared] = useState<Prepared | null>(null);
  const [busy, setBusy] = useState(false);
  const [needsRetry, setNeedsRetry] = useState(false);
  const [conflict, setConflict] = useState(false);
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
  const visible = readinessKey === snapshotKey ? readiness : null;
  const ready =
    activation.isSuccess &&
    !activation.data.active &&
    !!visible?.ready &&
    visible.active === false &&
    visible.countPredicateParityProven === true &&
    visible.blockers.length === 0 &&
    !!visible.reviewFingerprint &&
    visible.checkedScheduleRevisionId === headRevisionId;

  useEffect(() => {
    generation.current += 1;
    stepUpRef.current.cancel();
    queueMicrotask(() => {
      if (!mounted.current) return;
      setReadiness(null);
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

  async function checkReadiness() {
    if (
      !activation.isSuccess ||
      activation.data.active ||
      !headRevisionId ||
      !headEtag ||
      prepared ||
      conflict
    )
      return;
    const run = ++generation.current;
    setReadiness(null);
    setProblem(null);
    setBusy(true);
    try {
      const result = await ops.healthFinancePolicy.previewBatchCountActivation(tenantId, {
        expectedHeadRevisionId: headRevisionId,
      });
      if (mounted.current && run === generation.current) {
        setReadiness(result);
        setReadinessKey(snapshotKey);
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
        return ops.healthFinancePolicy.activateBatchCounts(
          command.tenantId,
          command.body,
          command.etag,
          command.key,
        );
      });
      if (!current(command)) return;
      if (!result) {
        setNeedsRetry(true);
        return;
      }
      setPrepared(null);
      setNeedsRetry(false);
      setConflict(false);
      setReadiness(null);
      setReview(false);
      setNotice(
        `${t('healthFinancePolicy.batchCountActivation.activated')} ${result.activationId}`,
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
      if (uncertain(error)) setNeedsRetry(true);
      else {
        setPrepared(null);
        setReadiness(null);
        setReview(false);
        if (error instanceof ApiError && [409, 412, 428].includes(error.status)) setConflict(true);
      }
    } finally {
      inFlight.current = false;
      if (current(command)) setBusy(false);
    }
  }

  function confirm() {
    if (
      !ready ||
      !reason ||
      !headRevisionId ||
      !headEtag ||
      !visible?.reviewFingerprint ||
      !canPublish ||
      prepared ||
      conflict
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

  const source = (label: string, value: Preview['minimumSource']) => (
    <p className="break-all">
      {label}:{' '}
      {t(`healthFinancePolicy.batchCountActivation.sourceStatus.${value.status ?? 'unknown'}`)}
      {value.normalizedValue !== null ? ` · ${value.normalizedValue}` : ''}
      {value.rowVersion !== null ? ` · v${value.rowVersion}` : ''}
    </p>
  );

  return (
    <section
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
      aria-label={t('healthFinancePolicy.batchCountActivation.title')}
    >
      <h2 className="text-lg font-semibold">
        {t('healthFinancePolicy.batchCountActivation.title')}
      </h2>
      <p className="text-fg-muted text-sm">
        {t('healthFinancePolicy.batchCountActivation.explanation')}
      </p>
      <p className="text-fg-muted text-sm">{t('healthFinancePolicy.batchCountActivation.scope')}</p>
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
        <div role="status" className="space-y-1 break-all text-sm">
          <h3 className="font-medium">{t('healthFinancePolicy.batchCountActivation.current')}</h3>
          <p>
            {t('healthFinancePolicy.batchCountActivation.activationId')}:{' '}
            {activation.data.activation.activationId}
          </p>
          <p>
            {t('healthFinancePolicy.batchCountActivation.checkedRevision')}:{' '}
            {activation.data.activation.checkedScheduleRevisionId}
          </p>
          <p>
            {t('healthFinancePolicy.batchCountActivation.createdAt')}:{' '}
            {activation.data.activation.createdAt}
          </p>
        </div>
      ) : activation.isSuccess ? (
        <p className="text-fg-muted text-sm">
          {t('healthFinancePolicy.batchCountActivation.none')}
        </p>
      ) : null}
      {conflict && (
        <div role="alert" className="space-x-2">
          <span>{t('healthFinancePolicy.batchCountActivation.conflict')}</span>
          <Button
            variant="secondary"
            onClick={() => {
              setConflict(false);
              setReadiness(null);
              void Promise.allSettled([
                queryClient.invalidateQueries({ queryKey }),
                queryClient.invalidateQueries({
                  queryKey: ['admin-health-finance-policy', context, 'head'],
                }),
              ]);
            }}
          >
            {t('healthFinancePolicy.reload')}
          </Button>
        </div>
      )}
      {activation.isSuccess && !activation.data.active && (
        <Button
          variant="secondary"
          disabled={!headRevisionId || !headEtag || !!prepared || busy || conflict}
          onClick={() => void checkReadiness()}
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
          <p className="break-all">
            {t('healthFinancePolicy.activation.target')}: {visible.checkedScheduleRevisionId}
          </p>
          <p>
            {t('healthFinancePolicy.batchCountActivation.parity')}:{' '}
            {visible.countPredicateParityProven
              ? t('healthFinancePolicy.batchCountActivation.proven')
              : t('healthFinancePolicy.batchCountActivation.unproven')}
          </p>
          {source(
            t('healthFinancePolicy.batchCountActivation.minimumSource'),
            visible.minimumSource,
          )}
          {source(
            t('healthFinancePolicy.batchCountActivation.maximumSource'),
            visible.maximumSource,
          )}
          <p>
            {t('healthFinancePolicy.batchCountActivation.legacyValues', {
              minimum: visible.legacyMinimum ?? '—',
              maximum: visible.legacyMaximum ?? '—',
            })}
          </p>
          <p>
            {t('healthFinancePolicy.batchCountActivation.coverage', {
              dates: visible.coverageDatePartitions,
              payers: visible.coveragePayerContexts,
            })}
          </p>
          {[...new Set(visible.blockers)].map((code) => (
            <p key={code} role="alert">
              {t(`healthFinancePolicy.batchCountActivation.blockers.${code}`, {
                defaultValue: code,
              })}
            </p>
          ))}
          {canPublish && ready && !prepared && !conflict && (
            <>
              <FormField label={t('healthFinancePolicy.reason')}>
                <Select
                  value={reason}
                  onChange={(e) => setReason(e.target.value as Reason | '')}
                  placeholder={t('healthFinancePolicy.choose')}
                  options={(['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'] as const).map(
                    (value) => ({ value, label: t(`tenantSettings.reasons.${value}`) }),
                  )}
                />
              </FormField>
              <Button disabled={!reason || busy} onClick={() => setReview(true)}>
                {t('healthFinancePolicy.activation.review')}
              </Button>
            </>
          )}
        </div>
      )}
      {needsRetry && prepared && (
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
              setNeedsRetry(false);
              setReadiness(null);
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
        title={t('healthFinancePolicy.batchCountActivation.reviewTitle')}
        description={tenantName}
        actions={
          <>
            <Button variant="secondary" onClick={() => setReview(false)}>
              {t('common.cancel')}
            </Button>
            <Button disabled={!ready || !reason || !canPublish} onClick={confirm}>
              {t('healthFinancePolicy.batchCountActivation.activate')}
            </Button>
          </>
        }
      >
        <p className="break-all text-sm">
          {t('healthFinancePolicy.batchCountActivation.legacyValues', {
            minimum: visible?.legacyMinimum ?? '—',
            maximum: visible?.legacyMaximum ?? '—',
          })}{' '}
          · {headRevisionId}
        </p>
        <p className="text-sm">{t('healthFinancePolicy.batchCountActivation.oneWay')}</p>
        <p className="text-sm">{t('healthFinancePolicy.batchCountActivation.scope')}</p>
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action={t('healthFinancePolicy.batchCountActivation.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
