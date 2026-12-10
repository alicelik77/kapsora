import {
  ApiError,
  randomId,
  type PolicyInvoiceActivationPreviewRequest,
} from '@kapsora/api-client';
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
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';

type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type Selection = {
  fieldKey: PolicyInvoiceActivationPreviewRequest['fieldKey'] | '';
  currencySelector: string | null;
  checkingCurrency: string;
};
type Preview = Awaited<
  ReturnType<ReturnType<typeof useOps>['healthFinancePolicy']['previewInvoiceActivation']>
>;
type Prepared = {
  body: PolicyInvoiceActivationPreviewRequest & {
    expectedHeadRevisionId: string;
    reviewFingerprint: string;
    reasonCode: Reason;
  };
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

export function InvoiceActivationSection({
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
  const queryKey = ['admin-health-finance-policy', context, 'invoice-activations'];
  const activations = useQuery({
    queryKey,
    queryFn: () => ops.healthFinancePolicy.getInvoiceActivations(tenantId),
    retry: false,
  });
  const [selection, setSelection] = useState<Selection>({
    fieldKey: '',
    currencySelector: null,
    checkingCurrency: '',
  });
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
  const selectedField = activations.data?.supportedFields.find(
    (item) => item.fieldKey === selection.fieldKey,
  );
  const currency = selection.currencySelector ?? '';
  const validCurrency = /^[A-Z]{3}$/;
  const validSelection =
    !!selectedField &&
    (!selectedField.currencySelectorRequired || validCurrency.test(currency)) &&
    (!selectedField.checkingCurrencyRequired || validCurrency.test(selection.checkingCurrency));
  const active = activations.data?.items.find(
    (item) =>
      item.fieldKey === selection.fieldKey && item.currencySelector === selection.currencySelector,
  );
  const selectionKey = [
    context,
    headRevisionId,
    headEtag,
    selection.fieldKey,
    currency,
    selection.checkingCurrency,
  ].join('|');
  const visibleReadiness = readinessKey === selectionKey ? readiness : null;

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
  }, [selectionKey]);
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
    const fieldKey = selection.fieldKey;
    if (!validSelection || !fieldKey || !headRevisionId || !headEtag || prepared) return;
    const run = ++generation.current;
    const snapshot = { ...selection, fieldKey, expectedHeadRevisionId: headRevisionId };
    setReadiness(null);
    setProblem(null);
    setBusy(true);
    try {
      const result = await ops.healthFinancePolicy.previewInvoiceActivation(tenantId, snapshot);
      if (mounted.current && run === generation.current) {
        setReadiness(result);
        setReadinessKey(selectionKey);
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
        return ops.healthFinancePolicy.activateInvoiceField(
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
      setReview(false);
      setNotice(`${t('healthFinancePolicy.activation.activated')} ${result.activationId}`);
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
      }
    } finally {
      inFlight.current = false;
      if (current(command)) setBusy(false);
    }
  }

  function confirm() {
    const fieldKey = selection.fieldKey;
    if (
      !visibleReadiness?.ready ||
      !visibleReadiness.reviewFingerprint ||
      !reason ||
      !fieldKey ||
      !headRevisionId ||
      !headEtag ||
      !validSelection ||
      !canPublish ||
      prepared ||
      active
    )
      return;
    if (
      visibleReadiness.checkedScheduleRevisionId !== headRevisionId ||
      visibleReadiness.fieldKey !== selection.fieldKey ||
      visibleReadiness.currencySelector !== selection.currencySelector ||
      visibleReadiness.checkingCurrency !== selection.checkingCurrency
    )
      return;
    const state = store.getState();
    if (
      state.status !== 'authenticated' ||
      !state.session ||
      !state.activeTenant ||
      !state.activeTenant.canReadHealthFinancePolicy ||
      !state.activeTenant.canPublishHealthFinancePolicy
    )
      return;
    const command: Prepared = {
      body: {
        ...selection,
        fieldKey,
        expectedHeadRevisionId: headRevisionId,
        reviewFingerprint: visibleReadiness.reviewFingerprint,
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

  const fieldLabel = (key: string) =>
    t(`healthFinancePolicy.fieldNames.${key}`, { defaultValue: key });
  const ready =
    visibleReadiness?.ready &&
    !!visibleReadiness.reviewFingerprint &&
    visibleReadiness.checkedScheduleRevisionId === headRevisionId &&
    visibleReadiness.fieldKey === selection.fieldKey &&
    visibleReadiness.currencySelector === selection.currencySelector &&
    visibleReadiness.checkingCurrency === selection.checkingCurrency;

  return (
    <section
      className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
      aria-label={t('healthFinancePolicy.activation.title')}
    >
      <h2 className="text-lg font-semibold">{t('healthFinancePolicy.activation.title')}</h2>
      <p className="text-fg-muted text-sm">{t('healthFinancePolicy.activation.explanation')}</p>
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
          <p className="text-fg-muted text-sm">{t('healthFinancePolicy.activation.none')}</p>
        )}
        {activations.data?.items.map((item) => (
          <p key={item.activationId} className="border-line border-t pt-2 text-sm break-all">
            {fieldLabel(item.fieldKey)} ·{' '}
            {item.currencySelector ?? t('healthFinancePolicy.activation.allCurrencies')}
            {' · '}
            {item.activationId} · {t('healthFinancePolicy.activation.initialRevision')}:{' '}
            {item.checkedScheduleRevisionId}
          </p>
        ))}
      </div>
      {activations.data && (
        <>
          <FormField label={t('healthFinancePolicy.activation.field')}>
            <Select
              value={selection.fieldKey}
              disabled={!!prepared || busy}
              onChange={(e) =>
                setSelection({
                  fieldKey: e.target.value as Selection['fieldKey'],
                  currencySelector: null,
                  checkingCurrency: '',
                })
              }
              placeholder={t('healthFinancePolicy.choose')}
              options={activations.data.supportedFields.map((item) => ({
                value: item.fieldKey,
                label: fieldLabel(item.fieldKey),
              }))}
            />
          </FormField>
          {selectedField?.currencySelectorRequired && (
            <FormField label={t('healthFinancePolicy.activation.currency')}>
              <Input
                value={currency}
                maxLength={3}
                disabled={!!prepared || busy}
                onChange={(e) => {
                  const next = e.target.value.toUpperCase();
                  setSelection({ ...selection, currencySelector: next, checkingCurrency: next });
                }}
              />
            </FormField>
          )}
          {selectedField?.checkingCurrencyRequired && !selectedField.currencySelectorRequired && (
            <FormField
              label={t('healthFinancePolicy.activation.checkingCurrency')}
              hint={t('healthFinancePolicy.activation.checkingCurrencyHint')}
            >
              <Input
                value={selection.checkingCurrency}
                maxLength={3}
                disabled={!!prepared || busy}
                onChange={(e) =>
                  setSelection({ ...selection, checkingCurrency: e.target.value.toUpperCase() })
                }
              />
            </FormField>
          )}
          {selectedField?.currencySelectorRequired && (
            <p className="text-fg-muted text-sm">
              {t('healthFinancePolicy.activation.otherCurrencies')}
            </p>
          )}
          {active && (
            <p role="status" className="text-sm">
              {t('healthFinancePolicy.activation.alreadyActive')}: {active.activationId}
            </p>
          )}
          <Button
            variant="secondary"
            disabled={
              !validSelection || !headRevisionId || !headEtag || !!active || !!prepared || busy
            }
            onClick={() => void checkReadiness()}
          >
            {t('healthFinancePolicy.activation.check')}
          </Button>
        </>
      )}
      {visibleReadiness && (
        <div className="border-line border-t pt-3 space-y-2 text-sm">
          <p role="status">
            {visibleReadiness.ready
              ? t('healthFinancePolicy.activation.ready')
              : t('healthFinancePolicy.activation.blocked')}
          </p>
          <p className="break-all">
            {t('healthFinancePolicy.activation.target')}:{' '}
            {visibleReadiness.checkedScheduleRevisionId}
          </p>
          <p>
            {t('healthFinancePolicy.activation.legacy')}:{' '}
            {visibleReadiness.legacySourceStatus ?? t('healthFinancePolicy.activation.unavailable')}
            {visibleReadiness.legacyValue !== null ? ` · ${visibleReadiness.legacyValue}` : ''}
            {visibleReadiness.legacyRowVersion !== null
              ? ` · v${visibleReadiness.legacyRowVersion}`
              : ''}
          </p>
          {(visibleReadiness.legacyCreatedAt || visibleReadiness.legacyUpdatedAt) && (
            <p className="break-all">
              {t('healthFinancePolicy.activation.sourceTimes')}:{' '}
              {visibleReadiness.legacyCreatedAt ?? '—'} · {visibleReadiness.legacyUpdatedAt ?? '—'}
            </p>
          )}
          <p>
            {t('healthFinancePolicy.activation.coverage', {
              dates: visibleReadiness.coverageDatePartitions,
              payers: visibleReadiness.coveragePayerContexts,
            })}
          </p>
          {visibleReadiness.blockers.map((code) => (
            <p key={code} role="alert">
              {t(`healthFinancePolicy.activation.blockers.${code}`, { defaultValue: code })}
            </p>
          ))}
          {canPublish && ready && !active && !prepared && (
            <>
              <FormField label={t('healthFinancePolicy.reason')}>
                <Select
                  value={reason}
                  onChange={(e) => setReason(e.target.value as Reason | '')}
                  placeholder={t('healthFinancePolicy.choose')}
                  options={(['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'] as const).map(
                    (value) => ({
                      value,
                      label: t(`tenantSettings.reasons.${value}`),
                    }),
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
        open={review && !!ready && !active}
        onOpenChange={(open) => {
          if (!open) setReview(false);
        }}
        title={t('healthFinancePolicy.activation.reviewTitle')}
        description={tenantName}
        actions={
          <>
            <Button variant="secondary" onClick={() => setReview(false)}>
              {t('common.cancel')}
            </Button>
            <Button disabled={!ready || !reason || !canPublish} onClick={confirm}>
              {t('healthFinancePolicy.activation.activate')}
            </Button>
          </>
        }
      >
        <p className="break-all text-sm">
          {fieldLabel(selection.fieldKey)} ·{' '}
          {selection.currencySelector ?? t('healthFinancePolicy.activation.allCurrencies')} ·{' '}
          {t('healthFinancePolicy.activation.target')}: {headRevisionId}
        </p>
        <p className="text-sm">{t('healthFinancePolicy.activation.oneWay')}</p>
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action={t('healthFinancePolicy.activation.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
