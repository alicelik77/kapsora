import {
  ApiError,
  randomId,
  type PolicyContent,
  type PolicyCreateContentRequest,
  type PolicyField,
  type PolicySchedule,
  type PolicyScheduleSummary,
  type PolicySubmitRequest,
} from '@kapsora/api-client';
import { useSession, useSessionStore, useStepUp, useTenantId } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  Dialog,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  StepUpDialog,
} from '@kapsora/ui';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { InvoiceActivationSection } from './InvoiceActivationSection';
import { AdmissionActivationSection } from './AdmissionActivationSection';
import { AdmissionPayerActivationSection } from './AdmissionPayerActivationSection';
import { BatchCountActivationSection } from './BatchCountActivationSection';
import { FinanceActivationSection } from './FinanceActivationSection';
import { BatchEligibilitySection } from './BatchEligibilitySection';
import { BatchMonthlyCountExceptionSection } from './BatchMonthlyCountExceptionSection';
import {
  SourceEvidenceEditor,
  SourceEvidenceSummary,
  completeSourceEvidence,
  sourceCoverage,
  validateSourceEvidence,
  type SourceEvidenceEntry,
} from './SourceEvidence';

type Entry = { contentVersionId: string; effectiveFrom: string; effectiveTo: string | null };
type Reason = 'OPERATING_REQUIREMENT' | 'CORRECT_CONFIGURATION';
type Intent =
  | {
      kind: 'content';
      body: PolicyCreateContentRequest;
      reviewedPayer: { payerId: string; displayName: string } | null;
    }
  | {
      kind: 'submit';
      body: PolicySubmitRequest;
      etag: string;
      reviewedContents: PolicyContent[];
    }
  | {
      kind: 'publish';
      scheduleId: string;
      body: {
        reasonCode: Reason;
        supportedSourceEvidenceVersion: 1;
        supportedAdmissionContextVersion: 1;
      };
      etag: string;
      reviewedSchedule: PolicySchedule;
    };
type Frozen = {
  intent: Intent;
  key: string;
  context: string;
  tenantId: string;
  actorId: string;
  csrfToken: string | null;
  revision: number;
};
const PAGE_SIZE = 50;
const emptyContent = {
  key: '',
  scope: 'tenant',
  payerId: '',
  currency: '',
  value: '',
  reasonCode: '',
};

function exactValue(field: PolicyField | undefined, value: string, currency: string) {
  if (!field) return false;
  if (field.kind === 'boolean') return value === 'true' || value === 'false';
  if (field.kind === 'integer') {
    if (!/^\d+$/.test(value)) return false;
    const n = Number(value);
    return Number.isSafeInteger(n) && n >= Number(field.minimum) && n <= Number(field.maximum);
  }
  if (!/^[A-Z]{3}$/.test(currency) || !/^(?:0|[1-9]\d*)(?:\.\d{1,6})?$/.test(value)) return false;
  const scaled = (raw: string) => {
    const [whole, fraction = ''] = raw.split('.');
    return BigInt(whole!) * 1_000_000n + BigInt(fraction.padEnd(6, '0'));
  };
  try {
    return scaled(value) >= scaled(field.minimum) && scaled(value) <= scaled(field.maximum);
  } catch {
    return false;
  }
}

function civil(raw: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(raw)) return false;
  const date = new Date(`${raw}T00:00:00Z`);
  return (
    raw.slice(0, 4) !== '0000' &&
    !Number.isNaN(date.valueOf()) &&
    date.toISOString().slice(0, 10) === raw
  );
}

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

export function HealthFinancePolicyPage() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const store = useSessionStore();
  const queryClient = useQueryClient();
  const stepUp = useStepUp();
  const stepUpRef = useRef(stepUp);
  useEffect(() => {
    stepUpRef.current = stepUp;
  }, [stepUp]);
  const context = useSession(directoryContextKey);
  const canDraft = useSession((s) => s.activeTenant?.canDraftHealthFinancePolicy === true);
  const canPublish = useSession((s) => s.activeTenant?.canPublishHealthFinancePolicy === true);
  const tenantName = useSession((s) => s.activeTenant?.tenant.displayName ?? '');
  const [selected, setSelected] = useState<string | null>(null);
  const [draft, setDraft] = useState<Entry[] | null>(null);
  const [draftBaseEtag, setDraftBaseEtag] = useState<string | null>(null);
  const [retained, setRetained] = useState<PolicyContent[]>([]);
  const [content, setContent] = useState(emptyContent);
  const [contentSources, setContentSources] = useState<SourceEvidenceEntry[]>([]);
  const [reason, setReason] = useState<Reason | ''>('');
  const [preview, setPreview] = useState({ businessDate: '', currency: '', payerId: '' });
  const [previewRequested, setPreviewRequested] = useState(false);
  const [frozen, setFrozen] = useState<Frozen | null>(null);
  const [busy, setBusy] = useState(false);
  const [needsRetry, setNeedsRetry] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const [problem, setProblem] = useState<ReturnType<typeof problemOf> | null>(null);
  const [notice, setNotice] = useState('');
  const [review, setReview] = useState<Intent | null>(null);
  const revision = useRef(0);
  const mounted = useRef(true);
  const inFlight = useRef<Frozen | null>(null);
  const base = ['admin-health-finance-policy', context] as const;
  const registry = useQuery({
    queryKey: [...base, 'registry'],
    queryFn: () => ops.healthFinancePolicy.registry(tenantId),
    retry: false,
  });
  const head = useQuery({
    queryKey: [...base, 'head'],
    queryFn: () => ops.healthFinancePolicy.head(tenantId),
    retry: false,
  });
  const schedules = useInfiniteQuery({
    queryKey: [...base, 'schedules'],
    initialPageParam: null as string | null,
    queryFn: ({ pageParam }) =>
      ops.healthFinancePolicy.schedules(tenantId, {
        limit: PAGE_SIZE,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    retry: false,
  });
  const contents = useInfiniteQuery({
    queryKey: [...base, 'contents'],
    initialPageParam: null as string | null,
    queryFn: ({ pageParam }) =>
      ops.healthFinancePolicy.contents(tenantId, {
        limit: PAGE_SIZE,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    retry: false,
  });
  const payers = useInfiniteQuery({
    queryKey: [...base, 'payers'],
    initialPageParam: null as string | null,
    queryFn: ({ pageParam }) =>
      ops.healthFinancePolicy.payers(tenantId, {
        limit: PAGE_SIZE,
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    retry: false,
  });
  const detail = useQuery({
    queryKey: [...base, 'schedule', selected],
    queryFn: () => ops.healthFinancePolicy.schedule(tenantId, selected!),
    enabled: !!selected,
    retry: false,
  });
  const simulation = useQuery({
    queryKey: [
      ...base,
      'preview',
      selected,
      preview.businessDate,
      preview.currency,
      preview.payerId,
    ],
    queryFn: () =>
      ops.healthFinancePolicy.preview(tenantId, selected!, {
        businessDate: preview.businessDate,
        currency: preview.currency,
        ...(preview.payerId ? { payerId: preview.payerId } : {}),
      }),
    enabled:
      !!selected &&
      previewRequested &&
      civil(preview.businessDate) &&
      /^[A-Z]{3}$/.test(preview.currency),
    retry: false,
  });
  const fields = registry.data ?? [];
  const field = fields.find((item) => item.key === content.key);
  const inventory = [
    ...new Map(
      [...(contents.data?.pages.flatMap((page) => page.items) ?? []), ...retained].map((item) => [
        item.contentVersionId,
        item,
      ]),
    ).values(),
  ];
  const history = schedules.data?.pages.flatMap((page) => page.items) ?? [];
  const payerOptions = payers.data?.pages.flatMap((page) => page.items) ?? [];
  const headSchedule = head.data?.data.schedule;
  const headEtag = head.data?.etag;
  const supportedSelectedSources =
    detail.data?.entries.every(
      (entry) =>
        entry.sourceCoverage === sourceCoverage(entry.sourceEvidence) &&
        !validateSourceEvidence(entry.sourceEvidence),
    ) ?? false;

  useEffect(() => {
    mounted.current = true;
    let previous = directoryContextKey(store.getState());
    const unsubscribe = store.subscribe((state) => {
      const next = directoryContextKey(state);
      if (next === previous) return;
      previous = next;
      revision.current += 1;
      stepUpRef.current.cancel();
      inFlight.current = null;
      setSelected(null);
      setDraft(null);
      setDraftBaseEtag(null);
      setRetained([]);
      setContent(emptyContent);
      setContentSources([]);
      setReason('');
      setPreviewRequested(false);
      setFrozen(null);
      setReview(null);
      setBusy(false);
      setNeedsRetry(false);
      setConflict(false);
      setRefreshFailed(false);
      setProblem(null);
      setNotice('');
    });
    return () => {
      mounted.current = false;
      unsubscribe();
    };
  }, [store]);

  function current(snapshot: Frozen) {
    const state = store.getState();
    return (
      mounted.current &&
      snapshot.revision === revision.current &&
      state.status === 'authenticated' &&
      directoryContextKey(state) === snapshot.context &&
      state.activeTenant?.tenant.id === snapshot.tenantId &&
      state.session?.actorId === snapshot.actorId &&
      state.csrfToken === snapshot.csrfToken &&
      state.activeTenant.canReadHealthFinancePolicy === true &&
      (snapshot.intent.kind === 'publish'
        ? state.activeTenant.canPublishHealthFinancePolicy === true
        : state.activeTenant.canDraftHealthFinancePolicy === true)
    );
  }

  async function refresh(snapshot?: Frozen) {
    const expected = snapshot?.context ?? directoryContextKey(store.getState());
    const targetTenant = snapshot?.tenantId ?? tenantId;
    if (directoryContextKey(store.getState()) !== expected) return;
    try {
      const fresh = await ops.healthFinancePolicy.head(targetTenant);
      if (!mounted.current || directoryContextKey(store.getState()) !== expected) return;
      queryClient.setQueryData([...base, 'head'], fresh);
      setRefreshFailed(false);
      await Promise.allSettled([
        queryClient.invalidateQueries({ queryKey: [...base, 'schedules'] }),
        queryClient.invalidateQueries({ queryKey: [...base, 'contents'] }),
        queryClient.invalidateQueries({ queryKey: [...base, 'schedule'] }),
      ]);
    } catch (error) {
      if (mounted.current && directoryContextKey(store.getState()) === expected) {
        setRefreshFailed(true);
        setProblem(problemOf(error));
      }
    }
  }

  async function send(snapshot: Frozen) {
    if (inFlight.current || !current(snapshot)) return;
    inFlight.current = snapshot;
    setBusy(true);
    setProblem(null);
    try {
      const result = await stepUp.run(() => {
        if (!current(snapshot)) throw new Error('Authorization context changed');
        const { intent } = snapshot;
        if (intent.kind === 'content')
          return ops.healthFinancePolicy.createContent(
            snapshot.tenantId,
            intent.body,
            snapshot.key,
          );
        if (intent.kind === 'submit')
          return ops.healthFinancePolicy.submitSchedule(
            snapshot.tenantId,
            intent.body,
            intent.etag,
            snapshot.key,
          );
        return ops.healthFinancePolicy.publishSchedule(
          snapshot.tenantId,
          intent.scheduleId,
          intent.body,
          intent.etag,
          snapshot.key,
        );
      });
      if (!current(snapshot)) return;
      if (!result) {
        setNeedsRetry(true);
        return;
      }
      setFrozen(null);
      setNeedsRetry(false);
      setConflict(false);
      setReview(null);
      setNotice(t(`healthFinancePolicy.success.${snapshot.intent.kind}`));
      if (snapshot.intent.kind === 'content') {
        setContent(emptyContent);
        setContentSources([]);
        if (result.contentVersionId) {
          setNotice(`${t('healthFinancePolicy.success.content')} ${result.contentVersionId}`);
          try {
            const saved = await ops.healthFinancePolicy.content(
              snapshot.tenantId,
              result.contentVersionId,
            );
            if (current(snapshot)) setRetained((before) => [...before, saved]);
          } catch {
            // The returned immutable ID remains visible for later inventory recovery.
          }
        }
      } else if (snapshot.intent.kind === 'submit') {
        setDraft(null);
        setDraftBaseEtag(null);
        setRetained([]);
        if (result.scheduleRevisionId) setSelected(result.scheduleRevisionId);
      }
      if (current(snapshot)) await refresh(snapshot);
    } catch (error) {
      if (!current(snapshot)) return;
      setProblem(problemOf(error));
      if (uncertain(error)) setNeedsRetry(true);
      else if (
        error instanceof ApiError &&
        (error.status === 409 || error.status === 412 || error.status === 428)
      ) {
        setConflict(true);
        setFrozen(null);
        setReview(null);
      } else {
        setFrozen(null);
        setReview(null);
      }
    } finally {
      if (inFlight.current === snapshot) {
        inFlight.current = null;
        if (current(snapshot)) setBusy(false);
      }
    }
  }

  function freeze(intent: Intent) {
    const state = store.getState();
    if (
      state.status !== 'authenticated' ||
      !state.session ||
      !state.activeTenant ||
      frozen ||
      refreshFailed
    )
      return;
    const snapshot: Frozen = {
      intent: structuredClone(intent),
      key: randomId(),
      context: directoryContextKey(state),
      tenantId: state.activeTenant.tenant.id,
      actorId: state.session.actorId,
      csrfToken: state.csrfToken,
      revision: revision.current,
    };
    setFrozen(snapshot);
    setReview(null);
    setNeedsRetry(false);
    setProblem(null);
    setNotice('');
    void send(snapshot);
  }

  function contentIntent(): Intent | null {
    const selectedPayer = payerOptions.find((payer) => payer.payerId === content.payerId);
    if (
      !canDraft ||
      refreshFailed ||
      !field ||
      (content.scope !== 'tenant' && content.scope !== 'payer') ||
      !field.scopes.includes(content.scope) ||
      !exactValue(field, content.value, content.currency) ||
      (content.scope === 'payer' && !selectedPayer) ||
      !content.reasonCode
    )
      return null;
    if (validateSourceEvidence(contentSources)) return null;
    return {
      kind: 'content',
      reviewedPayer:
        content.scope === 'payer' && selectedPayer
          ? { payerId: selectedPayer.payerId, displayName: selectedPayer.displayName }
          : null,
      body: {
        key: field.key,
        scope: content.scope,
        payerId: content.scope === 'payer' ? content.payerId : null,
        currency: field.kind === 'money' ? content.currency : null,
        value: content.value,
        reasonCode: content.reasonCode as Reason,
        ...(contentSources.length
          ? { sourceEvidence: contentSources.map(completeSourceEvidence) }
          : {}),
        supportedSourceEvidenceVersion: 1,
        supportedAdmissionContextVersion: 1,
      },
    };
  }
  function scheduleIntent(): Intent | null {
    if (
      !canDraft ||
      refreshFailed ||
      !draftBaseEtag ||
      !draft ||
      !reason ||
      draft.length > 1000 ||
      draft.some(
        (entry) =>
          !inventory.some((item) => item.contentVersionId === entry.contentVersionId) ||
          !civil(entry.effectiveFrom) ||
          (entry.effectiveTo !== null &&
            (!civil(entry.effectiveTo) || entry.effectiveTo <= entry.effectiveFrom)),
      )
    )
      return null;
    return {
      kind: 'submit',
      body: {
        entries: draft.map((entry) => ({ ...entry })),
        reasonCode: reason,
        supportedAdmissionContextVersion: 1,
      },
      etag: draftBaseEtag,
      reviewedContents: draft.map((entry) =>
        structuredClone(
          inventory.find((item) => item.contentVersionId === entry.contentVersionId)!,
        ),
      ),
    };
  }
  function publishIntent(): Intent | null {
    if (
      !canPublish ||
      refreshFailed ||
      !headEtag ||
      !detail.data ||
      !supportedSelectedSources ||
      detail.data.published ||
      !reason
    )
      return null;
    return {
      kind: 'publish',
      scheduleId: detail.data.scheduleRevisionId,
      body: {
        reasonCode: reason,
        supportedSourceEvidenceVersion: 1,
        supportedAdmissionContextVersion: 1,
      },
      etag: headEtag,
      reviewedSchedule: structuredClone(detail.data),
    };
  }

  const reasonOptions = (['OPERATING_REQUIREMENT', 'CORRECT_CONFIGURATION'] as const).map(
    (value) => ({ value, label: t(`tenantSettings.reasons.${value}`) }),
  );
  const fieldLabel = (key: string) =>
    t(`healthFinancePolicy.fieldNames.${key}`, { defaultValue: key });
  const kindLabel = (kind: string) => t(`healthFinancePolicy.kind.${kind}`, { defaultValue: kind });
  const scopeLabel = (scope: string) =>
    t(`healthFinancePolicy.scopeType.${scope}`, { defaultValue: scope });
  const pageButton = (
    load: () => Promise<unknown>,
    loading: boolean,
    hasNext: boolean,
    label: string,
  ) =>
    hasNext && (
      <Button variant="secondary" disabled={loading} onClick={() => void load()}>
        {loading ? t('common.loading') : label}
      </Button>
    );

  return (
    <section data-testid="health-finance-policy-page" className="min-w-0 space-y-6">
      <PageHeader
        title={t('healthFinancePolicy.title')}
        description={t('healthFinancePolicy.intro')}
      />
      <p className="text-fg-muted text-sm">
        {tenantName} · {t('healthFinancePolicy.statusNotice')}
      </p>
      {problem && <ProblemAlert problem={problem} />}
      {notice && (
        <p role="status" className="text-success text-sm">
          {notice}
        </p>
      )}
      {needsRetry && frozen && (
        <div role="status" className="space-x-3">
          <span>{t('healthFinancePolicy.uncertain')}</span>
          <Button disabled={busy} onClick={() => void send(frozen)}>
            {t('healthFinancePolicy.retrySame')}
          </Button>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              setFrozen(null);
              setNeedsRetry(false);
              void refresh();
            }}
          >
            {t('healthFinancePolicy.abandon')}
          </Button>
        </div>
      )}
      {conflict && (
        <div role="alert" className="space-x-3">
          <span>{t('healthFinancePolicy.conflict')}</span>
          <Button
            variant="secondary"
            onClick={() => {
              setConflict(false);
              setDraft(null);
              void refresh();
            }}
          >
            {t('healthFinancePolicy.reload')}
          </Button>
        </div>
      )}
      {refreshFailed && (
        <div role="alert" className="space-x-3">
          <span>{t('healthFinancePolicy.refreshFailed')}</span>
          <Button variant="secondary" onClick={() => void refresh()}>
            {t('healthFinancePolicy.reload')}
          </Button>
        </div>
      )}
      {(registry.isPending || head.isPending) && (
        <p aria-busy="true">
          <Spinner /> {t('common.loading')}
        </p>
      )}
      {registry.isError && <ProblemAlert problem={problemOf(registry.error)} />}
      {head.isError && <ProblemAlert problem={problemOf(head.error)} />}
      {head.data && (
        <div className="border-line bg-surface-raised rounded-lg border p-5">
          <h2 className="text-lg font-semibold">{t('healthFinancePolicy.head')}</h2>
          <p className="text-sm">
            {headSchedule
              ? `${headSchedule.scheduleRevisionId} · ${headSchedule.entries.length} ${t('healthFinancePolicy.intervals')}`
              : t('healthFinancePolicy.noHead')}
          </p>
          {canDraft && (
            <Button
              variant="secondary"
              disabled={busy || !!frozen || refreshFailed || !headEtag}
              onClick={() => {
                setDraft(
                  headSchedule
                    ? headSchedule.entries.map((entry) => ({
                        contentVersionId: entry.contentVersionId,
                        effectiveFrom: entry.effectiveFrom,
                        effectiveTo: entry.effectiveTo,
                      }))
                    : [],
                );
                setRetained(headSchedule?.entries ?? []);
                setDraftBaseEtag(headEtag ?? null);
                setConflict(false);
              }}
            >
              {headSchedule
                ? t('healthFinancePolicy.copyHead')
                : t('healthFinancePolicy.startEmpty')}
            </Button>
          )}
        </div>
      )}
      <InvoiceActivationSection
        key={context}
        headRevisionId={headSchedule?.scheduleRevisionId ?? null}
        headEtag={headEtag}
      />
      <AdmissionActivationSection
        key={`admission-${context}`}
        headRevisionId={headSchedule?.scheduleRevisionId ?? null}
        headEtag={headEtag}
      />
      <AdmissionPayerActivationSection
        key={`admission-payer-${context}`}
        headRevisionId={headSchedule?.scheduleRevisionId ?? null}
        headEtag={headEtag}
      />
      <BatchCountActivationSection
        key={`batch-count-${context}`}
        headRevisionId={headSchedule?.scheduleRevisionId ?? null}
        headEtag={headEtag}
      />
      <FinanceActivationSection
        key={`finance-${context}`}
        headRevisionId={headSchedule?.scheduleRevisionId ?? null}
        headEtag={headEtag}
      />
      <BatchEligibilitySection key={`batch-eligibility-${context}`} />
      <BatchMonthlyCountExceptionSection key={`batch-monthly-count-exception-${context}`} />
      <div className="border-line bg-surface-raised rounded-lg border p-5">
        <h2 className="text-lg font-semibold">{t('healthFinancePolicy.registry')}</h2>
        <div className="mt-3 grid gap-2">
          {fields.map((item) => (
            <div key={item.key} className="border-line border-t pt-2 text-sm">
              <strong>{fieldLabel(item.key)}</strong> · {kindLabel(item.kind)} ·{' '}
              {item.scopes.map(scopeLabel).join(', ')} · {t('healthFinancePolicy.default')}:{' '}
              {item.kind === 'boolean'
                ? t(`common.${item.defaultValue === 'true' ? 'yes' : 'no'}`)
                : item.defaultValue}
              {item.minimum && ` · ${item.minimum}–${item.maximum}`}
            </div>
          ))}
        </div>
      </div>
      {canDraft && (
        <fieldset
          disabled={!!frozen || busy || conflict}
          className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
        >
          <h2 className="text-lg font-semibold">{t('healthFinancePolicy.createContent')}</h2>
          <FormField label={t('healthFinancePolicy.field')}>
            <Select
              value={content.key}
              onChange={(e) =>
                setContent({
                  ...content,
                  key: e.target.value,
                  scope: 'tenant',
                  payerId: '',
                  currency: '',
                  value: '',
                })
              }
              placeholder={t('healthFinancePolicy.choose')}
              options={fields.map((item) => ({ value: item.key, label: fieldLabel(item.key) }))}
            />
          </FormField>
          {field && (
            <>
              <FormField label={t('healthFinancePolicy.scope')}>
                <Select
                  value={content.scope}
                  onChange={(e) => setContent({ ...content, scope: e.target.value, payerId: '' })}
                  options={field.scopes.map((scope) => ({
                    value: scope,
                    label: t(`healthFinancePolicy.scopeType.${scope}`),
                  }))}
                />
              </FormField>
              {content.scope === 'payer' && (
                <FormField label={t('healthFinancePolicy.payer')}>
                  <Select
                    value={content.payerId}
                    onChange={(e) => setContent({ ...content, payerId: e.target.value })}
                    placeholder={t('healthFinancePolicy.choose')}
                    options={payerOptions.map((payer) => ({
                      value: payer.payerId,
                      label: payer.displayName,
                    }))}
                  />
                </FormField>
              )}
              {field.kind === 'boolean' ? (
                <FormField label={t('healthFinancePolicy.value')}>
                  <Select
                    value={content.value}
                    onChange={(e) => setContent({ ...content, value: e.target.value })}
                    placeholder={t('healthFinancePolicy.choose')}
                    options={[
                      { value: 'true', label: t('common.yes') },
                      { value: 'false', label: t('common.no') },
                    ]}
                  />
                </FormField>
              ) : (
                <FormField
                  label={t('healthFinancePolicy.value')}
                  hint={`${field.minimum}–${field.maximum}`}
                >
                  <Input
                    type="text"
                    inputMode={field.kind === 'integer' ? 'numeric' : 'decimal'}
                    value={content.value}
                    onChange={(e) => setContent({ ...content, value: e.target.value })}
                  />
                </FormField>
              )}
              {field.kind === 'money' && (
                <FormField label={t('healthFinancePolicy.currency')}>
                  <Input
                    value={content.currency}
                    maxLength={3}
                    onChange={(e) =>
                      setContent({ ...content, currency: e.target.value.toUpperCase() })
                    }
                  />
                </FormField>
              )}
            </>
          )}
          <FormField label={t('healthFinancePolicy.reason')}>
            <Select
              value={content.reasonCode}
              onChange={(e) => setContent({ ...content, reasonCode: e.target.value })}
              placeholder={t('healthFinancePolicy.choose')}
              options={reasonOptions}
            />
          </FormField>
          <SourceEvidenceEditor entries={contentSources} onChange={setContentSources} />
          {validateSourceEvidence(contentSources) && (
            <p role="alert" className="text-danger text-sm">
              {t(`healthFinancePolicy.sourceEvidence.${validateSourceEvidence(contentSources)}`)}
            </p>
          )}
          <Button
            disabled={!contentIntent() || busy || !!frozen}
            onClick={() => {
              const intent = contentIntent();
              if (intent) setReview(intent);
            }}
          >
            {t('healthFinancePolicy.reviewContent')}
          </Button>
        </fieldset>
      )}
      <div className="border-line bg-surface-raised rounded-lg border p-5 space-y-3">
        <h2 className="text-lg font-semibold">{t('healthFinancePolicy.contents')}</h2>
        {contents.isError && <ProblemAlert problem={problemOf(contents.error)} />}
        {inventory.map((item: PolicyContent) => (
          <div key={item.contentVersionId} className="border-line border-t pt-2 text-sm break-all">
            <p>
              <strong>{fieldLabel(item.key)}</strong> · {scopeLabel(item.scope)}
              {item.payerId ? ` · ${item.payerId}` : ''} · {item.value}
              {item.currency ? ` ${item.currency}` : ''} · {item.contentVersionId}
            </p>
            <SourceEvidenceSummary
              entries={item.sourceEvidence ?? []}
              coverage={item.sourceCoverage}
            />
          </div>
        ))}
        {pageButton(
          () => contents.fetchNextPage(),
          contents.isFetchingNextPage,
          !!contents.hasNextPage,
          t('healthFinancePolicy.moreContents'),
        )}
      </div>
      {canDraft && draft && (
        <fieldset
          disabled={!!frozen || busy || conflict}
          className="border-line bg-surface-raised rounded-lg border p-5 space-y-3"
        >
          <h2 className="text-lg font-semibold">{t('healthFinancePolicy.completeDraft')}</h2>
          <p className="text-fg-muted text-sm">
            {t('healthFinancePolicy.completeWarning', { count: draft.length })}
          </p>
          {draft.map((entry, index) => (
            <div
              key={index}
              className="border-line grid gap-2 border-t pt-3 sm:grid-cols-[minmax(0,1fr)_10rem_10rem_auto]"
            >
              <Select
                aria-label={`${t('healthFinancePolicy.content')} ${index + 1}`}
                value={entry.contentVersionId}
                onChange={(e) =>
                  setDraft(
                    draft.map((row, i) =>
                      i === index ? { ...row, contentVersionId: e.target.value } : row,
                    ),
                  )
                }
                placeholder={t('healthFinancePolicy.choose')}
                options={inventory.map((item) => ({
                  value: item.contentVersionId,
                  label: `${fieldLabel(item.key)} · ${item.value} ${item.currency ?? ''} · ${item.contentVersionId.slice(0, 8)}`,
                }))}
              />
              <Input
                aria-label={`${t('healthFinancePolicy.from')} ${index + 1}`}
                type="date"
                value={entry.effectiveFrom}
                onChange={(e) =>
                  setDraft(
                    draft.map((row, i) =>
                      i === index ? { ...row, effectiveFrom: e.target.value } : row,
                    ),
                  )
                }
              />
              <Input
                aria-label={`${t('healthFinancePolicy.to')} ${index + 1}`}
                type="date"
                value={entry.effectiveTo ?? ''}
                onChange={(e) =>
                  setDraft(
                    draft.map((row, i) =>
                      i === index ? { ...row, effectiveTo: e.target.value || null } : row,
                    ),
                  )
                }
              />
              <Button
                variant="secondary"
                onClick={() => setDraft(draft.filter((_, i) => i !== index))}
              >
                {t('healthFinancePolicy.remove')}
              </Button>
            </div>
          ))}
          <Button
            variant="secondary"
            disabled={!inventory.length || draft.length >= 1000}
            onClick={() =>
              setDraft([...draft, { contentVersionId: '', effectiveFrom: '', effectiveTo: null }])
            }
          >
            {t('healthFinancePolicy.addInterval')}
          </Button>
          <FormField label={t('healthFinancePolicy.reason')}>
            <Select
              value={reason}
              onChange={(e) => setReason(e.target.value as Reason | '')}
              placeholder={t('healthFinancePolicy.choose')}
              options={reasonOptions}
            />
          </FormField>
          <Button
            disabled={!scheduleIntent() || busy || !!frozen}
            onClick={() => {
              const intent = scheduleIntent();
              if (intent) setReview(intent);
            }}
          >
            {t('healthFinancePolicy.reviewSchedule')}
          </Button>
        </fieldset>
      )}
      <div className="border-line bg-surface-raised rounded-lg border p-5 space-y-3">
        <h2 className="text-lg font-semibold">{t('healthFinancePolicy.payers')}</h2>
        {payers.isError && <ProblemAlert problem={problemOf(payers.error)} />}
        <p className="text-fg-muted text-sm">
          {payerOptions.length} {t('healthFinancePolicy.loaded')}
        </p>
        {pageButton(
          () => payers.fetchNextPage(),
          payers.isFetchingNextPage,
          !!payers.hasNextPage,
          t('healthFinancePolicy.morePayers'),
        )}
      </div>
      <div className="border-line bg-surface-raised rounded-lg border p-5 space-y-3">
        <h2 className="text-lg font-semibold">{t('healthFinancePolicy.history')}</h2>
        {schedules.isError && <ProblemAlert problem={problemOf(schedules.error)} />}
        {history.map((item: PolicyScheduleSummary) => (
          <button
            key={item.scheduleRevisionId}
            className="border-line block w-full border-t pt-2 text-left text-sm hover:underline"
            onClick={() => {
              setSelected(item.scheduleRevisionId);
              setPreviewRequested(false);
            }}
          >
            <Badge tone={item.published ? 'success' : 'neutral'}>
              {item.published
                ? t('healthFinancePolicy.published')
                : t('healthFinancePolicy.proposal')}
            </Badge>{' '}
            {item.scheduleRevisionId} · {item.entryCount} {t('healthFinancePolicy.intervals')}
          </button>
        ))}
        {pageButton(
          () => schedules.fetchNextPage(),
          schedules.isFetchingNextPage,
          !!schedules.hasNextPage,
          t('healthFinancePolicy.moreSchedules'),
        )}
      </div>
      {selected && (
        <div className="border-line bg-surface-raised rounded-lg border p-5 space-y-3">
          <h2 className="text-lg font-semibold">{t('healthFinancePolicy.detail')}</h2>
          {detail.isPending && <Spinner />}
          {detail.isError && <ProblemAlert problem={problemOf(detail.error)} />}
          {detail.data && (
            <>
              <p className="break-all text-sm">
                {detail.data.scheduleRevisionId} · {t('healthFinancePolicy.author')}:{' '}
                {detail.data.authorId} ·{' '}
                {detail.data.published
                  ? t('healthFinancePolicy.published')
                  : t('healthFinancePolicy.proposal')}
              </p>
              {detail.data.entries.length === 0 && (
                <p className="text-sm">{t('healthFinancePolicy.emptyDefaults')}</p>
              )}
              {!supportedSelectedSources && (
                <p role="alert" className="text-danger text-sm">
                  {t('healthFinancePolicy.sourceEvidence.unknownVersion')}
                </p>
              )}
              {detail.data.entries.map((entry, index) => (
                <div
                  key={`${entry.contentVersionId}-${index}`}
                  className="border-line border-t pt-2 text-sm break-all"
                >
                  <p>
                    {fieldLabel(entry.key)} · {scopeLabel(entry.scope)}
                    {entry.payerId ? ` · ${entry.payerId}` : ''} · {entry.value}
                    {entry.currency ? ` ${entry.currency}` : ''} · [{entry.effectiveFrom},{' '}
                    {entry.effectiveTo ?? '∞'}) · {entry.contentVersionId}
                  </p>
                  <SourceEvidenceSummary
                    entries={entry.sourceEvidence}
                    coverage={entry.sourceCoverage}
                  />
                </div>
              ))}
              <div className="grid gap-2 sm:grid-cols-3">
                <FormField label={t('healthFinancePolicy.businessDate')}>
                  <Input
                    type="date"
                    value={preview.businessDate}
                    onChange={(e) => {
                      setPreview({ ...preview, businessDate: e.target.value });
                      setPreviewRequested(false);
                    }}
                  />
                </FormField>
                <FormField label={t('healthFinancePolicy.simulationCurrency')}>
                  <Input
                    maxLength={3}
                    value={preview.currency}
                    onChange={(e) => {
                      setPreview({ ...preview, currency: e.target.value.toUpperCase() });
                      setPreviewRequested(false);
                    }}
                  />
                </FormField>
                <FormField label={t('healthFinancePolicy.payerOptional')}>
                  <Select
                    value={preview.payerId}
                    onChange={(e) => {
                      setPreview({ ...preview, payerId: e.target.value });
                      setPreviewRequested(false);
                    }}
                    placeholder={t('healthFinancePolicy.noPayer')}
                    options={payerOptions.map((payer) => ({
                      value: payer.payerId,
                      label: payer.displayName,
                    }))}
                  />
                </FormField>
              </div>
              <p className="text-fg-muted text-sm">{t('healthFinancePolicy.previewNotice')}</p>
              <Button
                variant="secondary"
                disabled={!civil(preview.businessDate) || !/^[A-Z]{3}$/.test(preview.currency)}
                onClick={() => setPreviewRequested(true)}
              >
                {t('healthFinancePolicy.preview')}
              </Button>
              {simulation.isError && <ProblemAlert problem={problemOf(simulation.error)} />}
              {previewRequested && simulation.data && (
                <div className="space-y-2">
                  {simulation.data.decisions.map((decision) => (
                    <p key={decision.key} className="border-line break-all border-t pt-2 text-sm">
                      <strong>{fieldLabel(decision.key)}</strong>: {decision.value}
                      {decision.currency ? ` ${decision.currency}` : ''} ·{' '}
                      {t(`healthFinancePolicy.origin.${decision.origin}`)} ·{' '}
                      {t('healthFinancePolicy.scope')}: {scopeLabel(decision.scope)} ·{' '}
                      {t('healthFinancePolicy.businessDate')}: {decision.businessDate} · [
                      {decision.effectiveFrom ?? '—'}, {decision.effectiveTo ?? '—'}) ·{' '}
                      {t('healthFinancePolicy.payer')}: {decision.payerId ?? '—'} ·{' '}
                      {t('healthFinancePolicy.content')}:{' '}
                      {decision.contentVersionId ?? t('healthFinancePolicy.default')}
                    </p>
                  ))}
                </div>
              )}
              {canPublish && !detail.data.published && (
                <>
                  <FormField label={t('healthFinancePolicy.reason')}>
                    <Select
                      value={reason}
                      onChange={(e) => setReason(e.target.value as Reason | '')}
                      placeholder={t('healthFinancePolicy.choose')}
                      options={reasonOptions}
                    />
                  </FormField>
                  <Button
                    disabled={!publishIntent() || busy || !!frozen}
                    onClick={() => {
                      const intent = publishIntent();
                      if (intent) setReview(intent);
                    }}
                  >
                    {t('healthFinancePolicy.reviewPublish')}
                  </Button>
                </>
              )}
            </>
          )}
        </div>
      )}
      <Dialog
        open={!!review}
        onOpenChange={(open) => {
          if (!open) setReview(null);
        }}
        title={t('healthFinancePolicy.reviewTitle')}
        description={tenantName}
        className="max-h-[85vh] overflow-auto"
        actions={
          <>
            <Button variant="secondary" onClick={() => setReview(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              disabled={!review}
              onClick={() => {
                if (review) freeze(review);
              }}
            >
              {t('healthFinancePolicy.confirm')}
            </Button>
          </>
        }
      >
        {review?.kind === 'content' && (
          <div className="space-y-2 break-all text-sm">
            <p>
              {fieldLabel(review.body.key)} · {scopeLabel(review.body.scope)} · {review.body.value}{' '}
              {review.body.currency ?? ''}
            </p>
            {review.reviewedPayer && (
              <p>
                {t('healthFinancePolicy.payer')}: {review.reviewedPayer.displayName} ·{' '}
                {review.reviewedPayer.payerId}
              </p>
            )}
            <SourceEvidenceSummary entries={review.body.sourceEvidence ?? []} />
          </div>
        )}
        {review?.kind === 'submit' && (
          <>
            <p className="text-sm">
              {t('healthFinancePolicy.completeWarning', { count: review.body.entries.length })}
            </p>
            {review.body.entries.length === 0 && (
              <p className="text-sm">{t('healthFinancePolicy.emptyDefaults')}</p>
            )}
            {review.body.entries.map((entry, index) => {
              const item = review.reviewedContents[index];
              return (
                <div key={index} className="break-all border-line border-t pt-2 text-sm">
                  <p>
                    {item && (
                      <>
                        {fieldLabel(item.key)} · {scopeLabel(item.scope)}
                        {item.payerId ? ` · ${item.payerId}` : ''} · {item.value}
                        {item.currency ? ` ${item.currency}` : ''} ·{' '}
                        {t('healthFinancePolicy.author')}: {item.authorId} ·{' '}
                      </>
                    )}
                    {entry.contentVersionId} · [{entry.effectiveFrom}, {entry.effectiveTo ?? '∞'})
                  </p>
                  {item && (
                    <SourceEvidenceSummary
                      entries={item.sourceEvidence ?? []}
                      coverage={item.sourceCoverage}
                    />
                  )}
                </div>
              );
            })}
          </>
        )}
        {review?.kind === 'publish' && (
          <>
            <p className="break-all text-sm">
              {review.scheduleId} · {review.reviewedSchedule.entries.length}{' '}
              {t('healthFinancePolicy.intervals')} · {t('healthFinancePolicy.author')}:{' '}
              {review.reviewedSchedule.authorId}
            </p>
            <p className="text-sm">{t('healthFinancePolicy.publishWarning')}</p>
            {review.reviewedSchedule.entries.map((entry, index) => (
              <div key={index} className="break-all border-line border-t pt-2 text-sm">
                {fieldLabel(entry.key)} · {scopeLabel(entry.scope)}
                {entry.payerId ? ` · ${entry.payerId}` : ''} · {entry.value}
                {entry.currency ? ` ${entry.currency}` : ''} · {t('healthFinancePolicy.author')}:{' '}
                {entry.authorId} · {entry.contentVersionId} · [{entry.effectiveFrom},{' '}
                {entry.effectiveTo ?? '∞'})
                <SourceEvidenceSummary
                  entries={entry.sourceEvidence ?? []}
                  coverage={entry.sourceCoverage}
                />
              </div>
            ))}
          </>
        )}
      </Dialog>
      <StepUpDialog
        open={stepUp.required}
        action={t('healthFinancePolicy.title')}
        busy={stepUp.busy}
        problem={stepUp.error}
        onConfirm={(password) => void stepUp.confirm(password)}
        onCancel={stepUp.cancel}
      />
    </section>
  );
}
