import { ApiError, randomId, type PolicyActivateFinanceFieldRequest } from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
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
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type FieldKey =
  | 'billing.batch_decision_threshold'
  | 'billing.settlement_checker_threshold'
  | 'billing.reimbursement_duplicate_window_days';
type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type Preview = Awaited<
  ReturnType<ReturnType<typeof useOps>['healthFinancePolicy']['previewFinanceActivation']>
>;
type Prepared = {
  body: PolicyActivateFinanceFieldRequest;
  etag: string;
  key: string;
  context: string;
  tenantId: string;
  actorId: string;
  csrfToken: string | null;
  snapshot: string;
};
const fields: FieldKey[] = [
  'billing.batch_decision_threshold',
  'billing.settlement_checker_threshold',
  'billing.reimbursement_duplicate_window_days',
];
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

export function FinanceActivationSection({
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
  const context = useSession(directoryContextKey);
  const canPublish = useSession((s) => s.activeTenant?.canPublishHealthFinancePolicy === true);
  const tenantName = useSession((s) => s.activeTenant?.tenant.displayName ?? '');
  const queryClient = useQueryClient();
  const queryKey = ['admin-health-finance-policy', context, 'finance-activations'];
  const activations = useQuery({
    queryKey,
    queryFn: () => ops.healthFinancePolicy.getFinanceActivations(tenantId),
    retry: false,
  });
  const [fieldKey, setFieldKey] = useState<FieldKey | ''>('');
  const [currency, setCurrency] = useState('');
  const [reason, setReason] = useState<Reason | ''>('');
  const [readiness, setReadiness] = useState<Preview | null>(null);
  const [readinessKey, setReadinessKey] = useState('');
  const [review, setReview] = useState(false);
  const [prepared, setPrepared] = useState<Prepared | null>(null);
  const [busy, setBusy] = useState(false);
  const [needsRetry, setNeedsRetry] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [notice, setNotice] = useState('');
  const generation = useRef(0);
  const inFlight = useRef(false);
  const mounted = useRef(true);
  const supported = activations.data?.supportedFields.find(
    (item) => item.fieldKey === fieldKey && fields.includes(item.fieldKey as FieldKey),
  );
  const selector = supported?.currencySelectorRequired ? currency : null;
  const valid = !!supported && (!supported.currencySelectorRequired || /^[A-Z]{3}$/.test(currency));
  const active = activations.data?.items.find(
    (item) => item.fieldKey === fieldKey && item.currencySelector === selector,
  );
  const snapshot = [
    context,
    headRevisionId,
    headEtag,
    fieldKey,
    selector,
    activations.data?.items.map((item) => item.activationId).join(','),
  ].join('|');
  const snapshotRef = useRef(snapshot);
  useLayoutEffect(() => {
    snapshotRef.current = snapshot;
  }, [snapshot]);
  const visible = readinessKey === snapshot ? readiness : null;
  const ready =
    activations.isSuccess &&
    !active &&
    !!visible?.ready &&
    visible.active === false &&
    visible.blockers.length === 0 &&
    !!visible.reviewFingerprint &&
    visible.fieldKey === fieldKey &&
    visible.currencySelector === selector &&
    visible.checkedScheduleRevisionId === headRevisionId;

  useEffect(() => {
    generation.current += 1;
    stepUpRef.current.cancel();
    queueMicrotask(() => {
      if (!mounted.current) return;
      setReadiness(null);
      setReview(false);
      setPrepared(null);
      setNeedsRetry(false);
      setProblem(null);
      setBusy(false);
    });
  }, [snapshot]);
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
      snapshotRef.current === command.snapshot &&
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
    if (!valid || !fieldKey || !headRevisionId || !headEtag || active || prepared || busy) return;
    const run = ++generation.current;
    setReadiness(null);
    setProblem(null);
    setBusy(true);
    try {
      const result = await ops.healthFinancePolicy.previewFinanceActivation(tenantId, {
        fieldKey,
        currencySelector: selector,
        expectedHeadRevisionId: headRevisionId,
      });
      if (mounted.current && run === generation.current && snapshotRef.current === snapshot) {
        setReadiness(result);
        setReadinessKey(snapshot);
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
        return ops.healthFinancePolicy.activateFinanceField(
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
      setReadiness(null);
      setNotice(`${t('healthFinancePolicy.financeActivation.activated')} ${result.activationId}`);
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
        setNeedsRetry(false);
        setReadiness(null);
      }
    } finally {
      inFlight.current = false;
      if (current(command)) setBusy(false);
    }
  }
  function confirm() {
    if (
      !ready ||
      !visible?.reviewFingerprint ||
      !fieldKey ||
      !reason ||
      !headRevisionId ||
      !headEtag ||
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
        fieldKey,
        currencySelector: selector,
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
      snapshot,
    };
    setPrepared(command);
    setReview(false);
    void send(command);
  }
  const label = (key: string) => t(`healthFinancePolicy.fieldNames.${key}`, { defaultValue: key });
  const scope =
    fieldKey === 'billing.batch_decision_threshold'
      ? t('healthFinancePolicy.financeActivation.payerScope')
      : t('healthFinancePolicy.financeActivation.tenantScope');
  const unit = supported?.currencySelectorRequired
    ? currency
    : t('healthFinancePolicy.financeActivation.days');
  return (
    <section
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
      aria-label={t('healthFinancePolicy.financeActivation.title')}
    >
      <h2 className="text-lg font-semibold">{t('healthFinancePolicy.financeActivation.title')}</h2>
      <p className="text-fg-muted text-sm">
        {t('healthFinancePolicy.financeActivation.explanation')}
      </p>
      {activations.isPending && <Spinner />}
      {activations.isError && <ProblemAlert problem={problemOf(activations.error)} />}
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
      <div>
        <h3 className="font-medium">{t('healthFinancePolicy.activation.current')}</h3>
        {activations.data?.items.length === 0 && (
          <p className="text-fg-muted text-sm">{t('healthFinancePolicy.financeActivation.none')}</p>
        )}
        {activations.data?.items.map((item) => (
          <p key={item.activationId} className="border-line border-t pt-2 text-sm break-all">
            {label(item.fieldKey)} ·{' '}
            {item.currencySelector ?? t('healthFinancePolicy.financeActivation.daysNoCurrency')} ·{' '}
            {item.activationId} · {t('healthFinancePolicy.activation.initialRevision')}:{' '}
            {item.checkedScheduleRevisionId}
          </p>
        ))}
      </div>
      {activations.data && (
        <>
          <FormField label={t('healthFinancePolicy.financeActivation.field')}>
            <Select
              value={fieldKey}
              disabled={!!prepared || busy}
              onChange={(event) => {
                setFieldKey(event.target.value as FieldKey | '');
                setCurrency('');
                setReason('');
              }}
              placeholder={t('healthFinancePolicy.choose')}
              options={activations.data.supportedFields
                .filter((item) => fields.includes(item.fieldKey as FieldKey))
                .map((item) => ({ value: item.fieldKey, label: label(item.fieldKey) }))}
            />
          </FormField>
          {supported?.currencySelectorRequired && (
            <FormField label={t('healthFinancePolicy.financeActivation.currency')}>
              <Input
                value={currency}
                maxLength={3}
                disabled={!!prepared || busy}
                onChange={(event) => setCurrency(event.target.value.toUpperCase())}
              />
            </FormField>
          )}
          {supported && (
            <p className="text-fg-muted text-sm">
              {scope} · {t(`healthFinancePolicy.financeActivation.meaning.${fieldKey}`)}
            </p>
          )}
          {active && (
            <p role="status" className="text-sm">
              {t('healthFinancePolicy.activation.alreadyActive')}: {active.activationId}
            </p>
          )}
          <Button
            variant="secondary"
            disabled={!valid || !headRevisionId || !headEtag || !!active || !!prepared || busy}
            onClick={() => void checkReadiness()}
          >
            {t('healthFinancePolicy.activation.check')}
          </Button>
        </>
      )}
      {visible && (
        <div className="border-line border-t pt-3 space-y-2 text-sm">
          <p role="status">
            {visible.ready
              ? t('healthFinancePolicy.activation.ready')
              : t('healthFinancePolicy.activation.blocked')}
          </p>
          <p className="break-all">
            {label(visible.fieldKey)} ·{' '}
            {visible.currencySelector ?? t('healthFinancePolicy.financeActivation.daysNoCurrency')}{' '}
            · {t('healthFinancePolicy.activation.target')}: {visible.checkedScheduleRevisionId}
          </p>
          <p>
            {t('healthFinancePolicy.financeActivation.source')}:{' '}
            {t(
              `healthFinancePolicy.financeActivation.sourceStatus.${visible.legacySource.status ?? 'unknown'}`,
              { defaultValue: visible.legacySource.status ?? 'unknown' },
            )}
            {visible.legacyValue !== null ? ` · ${visible.legacyValue} ${unit}` : ''}
            {visible.legacySource.rowVersion !== null
              ? ` · v${visible.legacySource.rowVersion}`
              : ''}
          </p>
          {(visible.legacySource.createdAt || visible.legacySource.updatedAt) && (
            <p className="break-all">
              {t('healthFinancePolicy.activation.sourceTimes')}:{' '}
              {visible.legacySource.createdAt ?? '—'} · {visible.legacySource.updatedAt ?? '—'}
            </p>
          )}
          <p>
            {t('healthFinancePolicy.financeActivation.coverage', {
              dates: visible.coverageDatePartitions,
              payers: visible.coveragePayerContexts,
            })}
          </p>
          <p>
            {t('healthFinancePolicy.financeActivation.validator')}: {visible.validatorVersion}
          </p>
          {[...new Set(visible.blockers)].map((code) => (
            <p key={code} role="alert">
              {t(`healthFinancePolicy.financeActivation.blockers.${code}`, { defaultValue: code })}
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
            disabled={busy || !canPublish || snapshot !== prepared.snapshot}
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
        open={review && !!ready}
        onOpenChange={(open) => {
          if (!open) setReview(false);
        }}
        title={t('healthFinancePolicy.financeActivation.reviewTitle')}
        description={tenantName}
        actions={
          <>
            <Button variant="secondary" onClick={() => setReview(false)}>
              {t('common.cancel')}
            </Button>
            <Button disabled={!ready || !reason || !canPublish} onClick={confirm}>
              {t('healthFinancePolicy.financeActivation.activate')}
            </Button>
          </>
        }
      >
        <p className="break-all text-sm">
          {label(fieldKey)} · {scope} ·{' '}
          {supported?.currencySelectorRequired
            ? unit
            : t('healthFinancePolicy.financeActivation.daysNoCurrency')}{' '}
          · {t('healthFinancePolicy.activation.target')}: {headRevisionId}
        </p>
        <p className="text-sm">{t('healthFinancePolicy.financeActivation.oneWay')}</p>
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action={t('healthFinancePolicy.financeActivation.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
