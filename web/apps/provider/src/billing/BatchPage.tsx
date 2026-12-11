import { ApiError, type Batch, type CreateBatch } from '@kapsora/api-client';
import { usePermission, useSession, useStepUp, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Breadcrumb,
  Button,
  Card,
  FormField,
  HelpHint,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  StepUpDialog,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  useToast,
} from '@kapsora/ui';
import { Link, useNavigate, useParams, useRouter, useRouterState } from '@tanstack/react-router';
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react';

import { problemOf } from '../problems';
import { useProviderOrganizationId } from '../queries';
import { sessionFingerprint, useOps, useServices } from '../services';
import {
  useBatch,
  useBatchInvoiceCandidates,
  useBatchPayerOptions,
  usePutBatchInvoices,
  useSubmitBatch,
} from './queries';
import { batchTone, decisionTone, invoiceTone } from './status';
import { saveSummary } from './printSummary';

export function batchDates(
  timeZone?: string,
  at = new Date(),
): { periodFrom: string; periodTo: string } {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(at);
  const part = (type: string) => parts.find((item) => item.type === type)?.value ?? '';
  const periodTo = `${part('year')}-${part('month')}-${part('day')}`;
  return { periodFrom: `${part('year')}-${part('month')}-01`, periodTo };
}

function validDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

function candidateReasonKey(code?: string): string {
  switch (code) {
    case 'BATCH_PERIOD_INELIGIBLE':
      return 'billing.provider.candidatePeriodIneligible';
    case 'BATCH_GROUPING_UNSUPPORTED':
      return 'billing.provider.candidateGroupingUnsupported';
    case 'BATCH_GROUPING_MIXED':
      return 'billing.provider.candidateGroupingMixed';
    default:
      return 'billing.provider.candidateIneligible';
  }
}

function sameIds(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  return a.size === b.size && [...a].every((id) => b.has(id));
}

function countBounds(error: unknown): { count: number; min: number; max: number } | null {
  if (!(error instanceof ApiError) || error.problem.code !== 'BATCH_SIZE_OUT_OF_RANGE') return null;
  const ext = error.problem.extensions;
  if (!ext || typeof ext !== 'object') return null;
  const { invoiceCount, minInvoices, maxInvoices } = ext as Record<string, unknown>;
  if (
    !Number.isSafeInteger(invoiceCount) ||
    !Number.isSafeInteger(minInvoices) ||
    !Number.isSafeInteger(maxInvoices) ||
    (invoiceCount as number) < 0 ||
    (minInvoices as number) < 0 ||
    (maxInvoices as number) < (minInvoices as number)
  )
    return null;
  return { count: invoiceCount as number, min: minInvoices as number, max: maxInvoices as number };
}

/** A new batch: explicitly chosen payer, one domain, one currency, one period. */
export function BatchNewPage() {
  const services = useServices();
  const session = useSession(sessionFingerprint);
  const providerId = useProviderOrganizationId();
  const href = useRouterState({ select: (state) => state.location.href });
  const timeZone = services.store.getState().activeTenant?.tenant.defaultTimeZone;
  return (
    <BatchNewDraft
      key={JSON.stringify([session, providerId, href])}
      session={session}
      providerId={providerId}
      href={href}
      timeZone={timeZone}
    />
  );
}

function BatchNewDraft({
  session,
  providerId,
  href,
  timeZone,
}: {
  session: string;
  providerId: string | null;
  href: string;
  timeZone: string | undefined;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const router = useRouter();
  const toast = useToast();
  const services = useServices();
  const ops = useOps();
  const tenantId = useTenantId();
  const queryClient = useQueryClient();
  const canCreate = usePermission('batch.create');
  const canReadInvoices = usePermission('invoice.read');
  const [form, setForm] = useState(() => ({
    ...batchDates(timeZone),
    domainCode: '',
    currencyCode: '',
    payerChoice: '',
  }));
  const payerOptions = useBatchPayerOptions(providerId, canCreate, session);
  const [saving, setSaving] = useState(false);
  const [issue, setIssue] = useState<unknown>(null);
  const [invalidField, setInvalidField] = useState<
    'period' | 'domain' | 'currency' | 'payerRequired' | 'payerStale' | null
  >(null);
  const [createdReceipt, setCreatedReceipt] = useState<{
    reference: string;
    payerId: string | null;
    payerName: string;
  } | null>(null);
  const lock = useRef(false);
  const active = useRef(false);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const set = (key: keyof typeof form) => (value: string) =>
    setForm((f) => ({ ...f, [key]: value }));
  function startAnother() {
    setForm({ ...batchDates(timeZone), domainCode: '', currencyCode: '', payerChoice: '' });
    setCreatedReceipt(null);
    setIssue(null);
    setInvalidField(null);
  }

  const stillHere = () => {
    const state = services.store.getState();
    return (
      active.current &&
      sessionFingerprint(state) === session &&
      router.state.location.href === href &&
      state.activeTenant?.tenant.id === tenantId &&
      state.activeTenant.permissions.includes('batch.create') &&
      (state.activeTenant.scopes ?? []).some(
        (scope) => scope.type === 'ORGANIZATION' && scope.id === providerId,
      )
    );
  };

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (lock.current || createdReceipt || !providerId || !canCreate || !stillHere()) return;
    const frozen = { ...form, currencyCode: form.currencyCode.trim().toUpperCase() };
    if (
      !validDate(frozen.periodFrom) ||
      !validDate(frozen.periodTo) ||
      frozen.periodTo < frozen.periodFrom
    ) {
      setInvalidField('period');
      return;
    }
    if (!frozen.domainCode) {
      setInvalidField('domain');
      return;
    }
    if (!/^[A-Z]{3}$/.test(frozen.currencyCode)) {
      setInvalidField('currency');
      return;
    }
    if (!frozen.payerChoice) {
      setInvalidField('payerRequired');
      return;
    }
    lock.current = true;
    setSaving(true);
    setInvalidField(null);
    setIssue(null);
    try {
      let payerName = t('billing.provider.batchPayerUnnamed');
      let payerId: string | null = null;
      if (frozen.payerChoice !== '__tenant__') {
        // A fresh complete reference read catches a choice removed since the picker loaded.
        const currentOptions = await payerOptions.refetch();
        if (!stillHere()) return;
        if (currentOptions.error) throw currentOptions.error;
        const selected = currentOptions.data?.find((option) => option.id === frozen.payerChoice);
        if (!selected) {
          setInvalidField('payerStale');
          return;
        }
        payerId = selected.id;
        payerName = selected.displayName;
      }
      const { payerChoice: _payerChoice, ...fields } = frozen;
      const body: CreateBatch = {
        providerOrganizationId: providerId,
        ...fields,
        payerOrganizationId: payerId,
      };
      if (!stillHere()) return;
      const created = await ops.billing.createBatch(tenantId, body);
      if (!stillHere()) return;
      await queryClient.invalidateQueries({
        queryKey: ['provider', tenantId, 'billing', 'batches'],
      });
      if (!stillHere()) return;
      toast.notify({ tone: 'success', title: t('billing.provider.batchCreated') });
      if (canReadInvoices) {
        void navigate({ to: '/billing/batches/$batchId', params: { batchId: created.data.id } });
      } else {
        setCreatedReceipt({
          reference: created.data.reference,
          payerId: created.data.payerOrganizationId ?? payerId,
          payerName: payerId
            ? created.data.payerName?.trim() ||
              payerName.trim() ||
              `${t('billing.provider.batchPayerUnknown')} (${payerId})`
            : payerName,
        });
      }
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        lock.current = false;
        setSaving(false);
      }
    }
  }

  return (
    <div className="grid gap-4">
      <Breadcrumb
        items={[
          {
            label: t('billing.provider.batchesTitle'),
            render: (label) =>
              canReadInvoices ? <Link to="/billing/batches">{label}</Link> : label,
          },
          { label: t('billing.provider.newBatch') },
        ]}
      />
      <PageHeader title={t('billing.provider.newBatch')} />
      <Card>
        <form
          onSubmit={submit}
          className="grid gap-3 sm:grid-cols-2"
          noValidate
          data-testid="batch-form"
        >
          <FormField
            label={t('billing.provider.periodFrom')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              type="date"
              name="periodFrom"
              value={form.periodFrom}
              onChange={(e) => set('periodFrom')(e.target.value)}
              disabled={saving || !!createdReceipt}
              required
            />
          </FormField>
          <FormField
            label={t('billing.provider.periodTo')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              type="date"
              name="periodTo"
              value={form.periodTo}
              min={form.periodFrom}
              onChange={(e) => set('periodTo')(e.target.value)}
              disabled={saving || !!createdReceipt}
              required
            />
          </FormField>
          <FormField
            label={t('billing.provider.domain')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Select
              name="domainCode"
              value={form.domainCode}
              onChange={(e) => set('domainCode')(e.target.value)}
              placeholder={t('billing.provider.chooseDomain')}
              options={[
                'HEALTH',
                'ACCOMMODATION',
                'GENERIC',
                'ASSISTANCE',
                'EDUCATION',
                'SPORT',
                'TRANSPORT',
                'CARE',
                'OTHER',
              ].map((value) => ({ value, label: t(`catalog.domains.${value}`) }))}
              disabled={saving || !!createdReceipt}
              required
            />
          </FormField>
          <FormField
            label={t('billing.provider.currency')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Input
              name="currencyCode"
              value={form.currencyCode}
              onChange={(e) => set('currencyCode')(e.target.value.toUpperCase())}
              maxLength={3}
              placeholder="EUR"
              disabled={saving || !!createdReceipt}
              required
            />
          </FormField>
          <FormField
            label={t('billing.provider.batchPayerLabel')}
            required
            requiredLabel={t('common.requiredMark')}
          >
            <Select
              name="payerChoice"
              value={form.payerChoice}
              onChange={(e) => set('payerChoice')(e.target.value)}
              placeholder={t('billing.provider.batchPayerChoose')}
              options={[
                { value: '__tenant__', label: t('billing.provider.batchPayerUnnamed') },
                ...(payerOptions.data ?? []).map((item) => ({
                  value: item.id,
                  label: item.displayName,
                })),
              ]}
              disabled={saving || !!createdReceipt}
              required
            />
          </FormField>
          <div className="sm:col-span-2">
            <p className="text-fg-muted mb-2 text-sm">{t('billing.provider.currencyCodeHint')}</p>
            <p className="text-fg-muted mb-2 text-sm">
              {t('billing.provider.batchPayerScopeHint')}
            </p>
            {payerOptions.isPending && canCreate && providerId && (
              <p role="status">{t('billing.provider.batchPayerLoading')}</p>
            )}
            {payerOptions.isError && (
              <div role="alert" className="mb-2">
                {t('billing.provider.batchPayerLoadFailed')}{' '}
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => void payerOptions.refetch()}
                >
                  {t('billing.provider.batchPayerRetry')}
                </Button>
              </div>
            )}
            {payerOptions.isSuccess && payerOptions.data.length === 0 && (
              <p className="text-fg-muted mb-2 text-sm">
                {t('billing.provider.batchPayerNoKnown')}
              </p>
            )}
            {invalidField && (
              <p role="alert" className="mb-2">
                {t(
                  invalidField === 'period'
                    ? 'billing.provider.invalidBatchPeriod'
                    : invalidField === 'payerRequired'
                      ? 'billing.provider.batchPayerRequired'
                      : invalidField === 'payerStale'
                        ? 'billing.provider.batchPayerStale'
                        : invalidField === 'domain'
                          ? 'billing.provider.chooseDomain'
                          : 'billing.provider.currencyCodeHint',
                )}
              </p>
            )}
            <ProblemAlert problem={issue ? problemOf(issue) : null} className="mb-3" />
            {createdReceipt && (
              <p
                role="status"
                data-testid="batch-created-receipt"
                data-payer-id={createdReceipt.payerId ?? ''}
                className="mb-3"
              >
                {t('billing.provider.batchCreated')} {createdReceipt.reference} ·{' '}
                {t('billing.provider.batchPayerLabel')}: {createdReceipt.payerName}
              </p>
            )}
            <Button
              type="submit"
              loading={saving}
              disabled={!providerId || !canCreate || saving || !!createdReceipt}
            >
              {t('common.save')}
            </Button>
            {createdReceipt && (
              <Button type="button" variant="secondary" onClick={startAnother} className="ml-2">
                {t('billing.provider.newBatch')}
              </Button>
            )}
          </div>
        </form>
      </Card>
    </div>
  );
}

/**
 * One batch: while a draft, its membership picked from the provider's submitted invoices and
 * submitted with a step-up; afterwards, each invoice's decision with its reason and the
 * totals line the server computed.
 */
export function BatchPage() {
  const { batchId } = useParams({ from: '/app/billing/batches/$batchId' });
  const session = useSession(sessionFingerprint);
  const providerId = useProviderOrganizationId();
  return <BatchDetail key={`${session}:${providerId ?? ''}:${batchId}`} />;
}

function BatchDetail() {
  const { batchId } = useParams({ from: '/app/billing/batches/$batchId' });
  const router = useRouter();
  const services = useServices();
  const { t } = useTranslation();
  const toast = useToast();
  const stepUp = useStepUp();
  const canEdit = usePermission('batch.create');
  const canSubmit = usePermission('batch.submit');
  const tenantId = useTenantId();
  const queryClient = useQueryClient();
  const providerId = useProviderOrganizationId();
  const batch = useBatch(batchId);
  const record = batch.data?.data ?? null;
  const etag = batch.data?.etag ?? '';
  const put = usePutBatchInvoices(batchId);
  const submit = useSubmitBatch(batchId);
  const pickerEnabled =
    canEdit && record?.status === 'DRAFT' && record.providerOrganizationId === providerId;
  const submitted = useBatchInvoiceCandidates(batchId, providerId, pickerEnabled);
  const session = sessionFingerprint(services.store.getState());
  const editorScope = `${session}:${providerId ?? ''}:${batchId}`;
  const [picked, setPicked] = useState<{
    scope: string;
    baseETag: string;
    ids: Set<string>;
  } | null>(null);
  const [working, setWorking] = useState(false);
  const [printingSummary, setPrintingSummary] = useState(false);
  const [printIssue, setPrintIssue] = useState<unknown>(null);
  async function printSummary() {
    if (printingSummary || !record) return;
    setPrintingSummary(true);
    setPrintIssue(null);
    try {
      saveSummary(
        await services.ops.billing.batchSummaryPDF(tenantId, batchId),
        `icmal-ozeti-${record.reference}.pdf`,
      );
    } catch (error) {
      setPrintIssue(error);
    } finally {
      setPrintingSummary(false);
    }
  }
  const [submitNotice, setSubmitNotice] = useState(false);
  const lock = useRef<object | null>(null);
  const active = useRef(false);
  const cancelStepUp = useRef(stepUp.cancel);
  const current = useRef({
    session,
    providerId,
    batchId,
    href: router.state.location.href,
    etag,
    record,
  });
  const submitOrigin = useRef<{
    session: string;
    providerId: string | null;
    batchId: string;
    href: string;
    etag: string;
    record: Batch | null;
  } | null>(null);
  const latestEdit = useRef({ dirty: false, conflicted: false, ids: new Set<string>() });
  const [epochNotice, setEpochNotice] = useState(false);
  const candidateKey = [
    'provider',
    tenantId,
    'billing',
    'batch-invoice-candidates',
    providerId,
    batchId,
  ];

  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
      cancelStepUp.current();
      lock.current = null;
      submitOrigin.current = null;
      setWorking(false);
      setSubmitNotice(false);
    };
  }, [editorScope, router.state.location.href]);

  useEffect(() => {
    if (
      !(submitted.error instanceof ApiError) ||
      submitted.error.problem.code !== 'BATCH_CANDIDATE_CURSOR_STALE'
    )
      return;
    const loadedEtag = submitted.data?.pages[0]?.batchETag;
    if (loadedEtag && loadedEtag !== etag) {
      void queryClient.invalidateQueries({
        queryKey: ['provider', tenantId, 'billing', 'batch', batchId],
      });
    }
    // Reset removes old annotations and starts again at page one. IDs remain when the batch ETag matches.
    let activeEffect = true;
    void queryClient.resetQueries({ queryKey: candidateKey, exact: true }).then(() => {
      if (activeEffect) setEpochNotice(true);
    });
    return () => {
      activeEffect = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [submitted.errorUpdatedAt]);

  useEffect(() => {
    const loadedEtag = submitted.data?.pages[0]?.batchETag;
    if (loadedEtag && etag && loadedEtag !== etag) {
      void queryClient.resetQueries({ queryKey: candidateKey, exact: true });
      void batch.refetch();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [submitted.dataUpdatedAt, etag]);

  const memberIds = new Set(record?.invoices.map((i) => i.invoiceId) ?? []);
  const edit = picked?.scope === editorScope ? picked : null;
  const chosen = edit?.ids ?? memberIds;
  const dirty = !!edit && !sameIds(edit.ids, memberIds);
  const conflicted = dirty && edit.baseETag !== etag;
  const locked = working;
  const bounds = countBounds(submit.error);
  useLayoutEffect(() => {
    current.current = {
      session,
      providerId,
      batchId,
      href: router.state.location.href,
      etag,
      record,
    };
    latestEdit.current = { dirty, conflicted, ids: chosen };
    cancelStepUp.current = stepUp.cancel;
  });

  if (batch.isPending) return <Spinner />;
  if (batch.isError) return <ProblemAlert problem={problemOf(batch.error)} />;
  if (!record) return null;
  const isDraft = record.status === 'DRAFT';

  function stillHere(
    origin: {
      session: string;
      providerId: string | null;
      batchId: string;
      href: string;
      etag: string;
    },
    permission: 'batch.create' | 'batch.submit',
  ): boolean {
    const now = current.current;
    const state = services.store.getState();
    const cached = queryClient.getQueryData<typeof batch.data>([
      'provider',
      tenantId,
      'billing',
      'batch',
      origin.batchId,
    ]);
    return (
      active.current &&
      sessionFingerprint(state) === origin.session &&
      now.session === origin.session &&
      now.providerId === origin.providerId &&
      now.batchId === origin.batchId &&
      now.href === origin.href &&
      router.state.location.href === origin.href &&
      state.activeTenant?.permissions.includes(permission) === true &&
      (state.activeTenant.scopes ?? []).some(
        (scope) => scope.type === 'ORGANIZATION' && scope.id === origin.providerId,
      ) &&
      now.record?.status === 'DRAFT' &&
      now.record.providerOrganizationId === origin.providerId &&
      now.etag === origin.etag &&
      cached?.etag === origin.etag &&
      cached.data.status === 'DRAFT' &&
      cached.data.providerOrganizationId === origin.providerId
    );
  }

  function sameContext(
    origin: { session: string; providerId: string | null; batchId: string; href: string },
    permission: 'batch.create' | 'batch.submit',
  ): boolean {
    const now = current.current;
    const state = services.store.getState();
    return (
      active.current &&
      sessionFingerprint(state) === origin.session &&
      now.session === origin.session &&
      now.providerId === origin.providerId &&
      now.batchId === origin.batchId &&
      now.href === origin.href &&
      router.state.location.href === origin.href &&
      state.activeTenant?.permissions.includes(permission) === true &&
      (state.activeTenant.scopes ?? []).some(
        (scope) => scope.type === 'ORGANIZATION' && scope.id === origin.providerId,
      )
    );
  }
  const seen = new Set<string>();
  const candidates = (submitted.data?.pages ?? []).flatMap((page) =>
    page.items.filter((inv) => {
      if (seen.has(inv.invoiceId)) return false;
      seen.add(inv.invoiceId);
      return true;
    }),
  );
  const annotated = new Map(candidates.map((inv) => [inv.invoiceId, inv]));
  const rows = [
    ...record.invoices.map((i) => ({
      id: i.invoiceId,
      number: i.invoiceNumber,
      date: i.invoiceDate,
      amount: i.submittedAmount,
      eligible: annotated.get(i.invoiceId)?.eligible ?? true,
      code: annotated.get(i.invoiceId)?.code,
      reason: annotated.get(i.invoiceId)?.reason,
    })),
    ...candidates
      .filter((i) => !memberIds.has(i.invoiceId))
      .map((i) => ({
        id: i.invoiceId,
        number: i.invoiceNumber,
        date: i.invoiceDate,
        amount: i.payableAmount,
        eligible: i.eligible,
        code: i.code,
        reason: i.reason,
      })),
  ];

  async function onSave() {
    if (!canEdit || !dirty || conflicted || locked || lock.current !== null || !etag) return;
    const origin = { ...current.current };
    const ids = [...chosen];
    if (!stillHere(origin, 'batch.create')) return;
    const token = {};
    lock.current = token;
    setWorking(true);
    try {
      if (!stillHere(origin, 'batch.create')) return;
      const result = await put.mutateAsync({ etag: origin.etag, body: { invoiceIds: ids } });
      if (!sameContext(origin, 'batch.create')) return;
      const cached = queryClient.getQueryData<typeof batch.data>([
        'provider',
        tenantId,
        'billing',
        'batch',
        batchId,
      ]);
      if (cached && cached.etag !== origin.etag && cached.etag !== result.etag) return;
      queryClient.setQueryData(['provider', tenantId, 'billing', 'batch', batchId], result);
      setPicked(null);
      toast.notify({ tone: 'success', title: t('billing.provider.saved') });
    } catch {
      if (stillHere(origin, 'batch.create')) void batch.refetch();
    } finally {
      if (lock.current === token) {
        lock.current = null;
        if (
          active.current &&
          current.current.session === origin.session &&
          current.current.batchId === origin.batchId
        )
          setWorking(false);
      }
    }
  }

  async function onSubmit() {
    if (
      !canSubmit ||
      dirty ||
      conflicted ||
      locked ||
      lock.current !== null ||
      !etag ||
      !record?.invoices.length
    )
      return;
    const origin = { ...current.current };
    if (!stillHere(origin, 'batch.submit')) return;
    const token = {};
    lock.current = token;
    submitOrigin.current = origin;
    setWorking(true);
    setSubmitNotice(false);
    try {
      const result = await stepUp.run(async () => {
        if (
          !stillHere(origin, 'batch.submit') ||
          latestEdit.current.dirty ||
          latestEdit.current.conflicted
        )
          return null;
        const cached = queryClient.getQueryData<typeof batch.data>([
          'provider',
          tenantId,
          'billing',
          'batch',
          origin.batchId,
        ]);
        if (
          !cached ||
          !sameIds(
            new Set(cached.data.invoices.map((inv) => inv.invoiceId)),
            new Set(origin.record!.invoices.map((inv) => inv.invoiceId)),
          )
        )
          return null;
        return submit.mutateAsync(origin.etag);
      });
      if (result && sameContext(origin, 'batch.submit')) {
        const cached = queryClient.getQueryData<typeof batch.data>([
          'provider',
          tenantId,
          'billing',
          'batch',
          batchId,
        ]);
        if (!cached || cached.etag === origin.etag || cached.etag === result.etag) {
          queryClient.setQueryData(['provider', tenantId, 'billing', 'batch', batchId], result);
          toast.notify({ tone: 'success', title: t('billing.provider.batchSubmitted') });
        }
      }
    } catch {
      if (stillHere(origin, 'batch.submit')) setSubmitNotice(true);
    } finally {
      if (lock.current === token) {
        lock.current = null;
        submitOrigin.current = null;
        if (
          active.current &&
          current.current.session === origin.session &&
          current.current.batchId === origin.batchId
        )
          setWorking(false);
      }
    }
  }

  return (
    <div className="grid gap-4">
      <Breadcrumb
        items={[
          {
            label: t('billing.provider.batchesTitle'),
            render: (label) => <Link to="/billing/batches">{label}</Link>,
          },
          { label: record.reference },
        ]}
      />
      <PageHeader
        title={`${t('billing.provider.batch')} ${record.reference}`}
        actions={
          <Badge tone={batchTone(record.status)} data-testid="batch-status">
            {t(`billing.batchStatus.${record.status}`)}
          </Badge>
        }
      />
      <div>
        <Button
          size="sm"
          variant="secondary"
          onClick={() => void printSummary()}
          loading={printingSummary}
          disabled={printingSummary}
        >
          {t('billing.einvoice.printBatchSummary')}
        </Button>
        <ProblemAlert problem={printIssue ? problemOf(printIssue) : null} className="mt-2" />
      </div>
      <p className="text-fg-muted text-sm">
        {formatDate(record.periodFrom)} – {formatDate(record.periodTo)} · {record.currencyCode} ·{' '}
        {t('billing.provider.invoiceCount', {
          count: isDraft ? record.invoices.length : record.invoiceCount,
        })}
      </p>
      <p className="text-fg-muted break-words text-sm" data-testid="batch-payer">
        {t('billing.provider.batchPayerLabel')}:{' '}
        {record.payerOrganizationId
          ? record.payerName?.trim() ||
            `${t('billing.provider.batchPayerUnknown')} (${record.payerOrganizationId})`
          : t('billing.provider.batchPayerUnnamed')}
      </p>

      {isDraft ? (
        <Card className="min-w-0">
          <h2 className="text-base font-semibold">{t('billing.provider.membership')}</h2>
          <p className="text-fg-muted mt-1 text-sm">{t('billing.provider.membershipHint')}</p>
          {dirty && !conflicted && (
            <p
              role="status"
              className="text-warning mt-2 text-sm"
              data-testid="batch-unsaved-notice"
            >
              {t('billing.provider.batchSaveBeforeSubmit')}
            </p>
          )}
          {conflicted && (
            <div
              className="mt-2 grid justify-items-start gap-2"
              data-testid="batch-version-conflict"
            >
              <p role="alert" className="text-warning text-sm">
                {t('billing.provider.membershipConflict')}
              </p>
              <Button
                size="sm"
                variant="secondary"
                data-testid="batch-discard-changes"
                disabled={locked}
                onClick={() => {
                  setPicked(null);
                  setEpochNotice(false);
                  void batch.refetch();
                }}
              >
                {t('billing.provider.discardMembershipChanges')}
              </Button>
            </div>
          )}
          <p className="text-fg-muted mt-1 text-xs">{t('billing.provider.candidatePreviewHint')}</p>
          {epochNotice && submitted.data?.pages[0]?.batchETag === etag && (
            <p role="status" className="text-warning mt-2 text-sm">
              {t('billing.provider.candidateEpochNotice')}
            </p>
          )}
          {submitted.isPending && pickerEnabled ? (
            <p role="status" className="text-fg-muted mt-3 flex items-center gap-2 text-sm">
              <Spinner />
              {t('common.loading')}
            </p>
          ) : null}
          {record.invoices.length === 0 &&
          candidates.length === 0 &&
          (!pickerEnabled ||
            (!submitted.isPending && !submitted.isError && !submitted.hasNextPage)) ? (
            <p className="text-fg-muted mt-3 text-sm">
              {t('billing.provider.noSubmittedInvoices')}
            </p>
          ) : (
            <ul className="mt-3 grid gap-1" data-testid="membership-list">
              {rows.map((inv) => (
                <li key={inv.id} className="flex flex-wrap items-center gap-3 text-sm">
                  <input
                    type="checkbox"
                    disabled={
                      !pickerEnabled ||
                      locked ||
                      conflicted ||
                      (!inv.eligible && !chosen.has(inv.id))
                    }
                    id={`inv-${inv.id}`}
                    checked={chosen.has(inv.id)}
                    onChange={(e) => {
                      if (!pickerEnabled || lock.current || conflicted) return;
                      const next = new Set(chosen);
                      if (e.target.checked) next.add(inv.id);
                      else next.delete(inv.id);
                      setPicked(
                        sameIds(next, memberIds)
                          ? null
                          : {
                              scope: editorScope,
                              baseETag: dirty ? edit!.baseETag : etag,
                              ids: next,
                            },
                      );
                    }}
                  />
                  <label
                    htmlFor={`inv-${inv.id}`}
                    className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_6rem_8rem] items-baseline gap-3"
                  >
                    <span className="font-mono text-xs">{inv.number}</span>
                    <span className="text-fg-muted">{formatDate(inv.date)}</span>
                    <span className="text-right font-mono tabular-nums">
                      {formatMoney(inv.amount, record.currencyCode)}
                    </span>
                  </label>
                  {!inv.eligible && (
                    <span className="text-warning w-full pl-6 text-xs">
                      {t(candidateReasonKey(inv.code))}
                      {inv.reason ? ` · ${inv.reason}` : ''}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
          {candidates.length > 0 && candidates.every((item) => !item.eligible) && (
            <p className="text-warning mt-2 text-sm">
              {t('billing.provider.noEligibleCandidates')}
            </p>
          )}
          {submitted.isError ? (
            <div className="mt-3 grid justify-items-start gap-2">
              <ProblemAlert problem={problemOf(submitted.error)} />
              <Button
                variant="secondary"
                size="sm"
                onClick={() =>
                  void (submitted.isFetchNextPageError
                    ? submitted.fetchNextPage()
                    : submitted.refetch())
                }
              >
                {t('common.retry')}
              </Button>
            </div>
          ) : submitted.hasNextPage ? (
            <Button
              className="mt-3"
              variant="secondary"
              size="sm"
              loading={submitted.isFetchingNextPage}
              onClick={() => void submitted.fetchNextPage()}
            >
              {t('common.loadMore')}
            </Button>
          ) : null}
          <ProblemAlert
            problem={
              put.isError ? problemOf(put.error) : submit.isError ? problemOf(submit.error) : null
            }
            className="mt-3"
          />
          {submitNotice && bounds && (
            <p
              role="status"
              className="text-warning mt-2 text-sm"
              data-testid="batch-count-guidance"
            >
              {t('billing.provider.batchCountGuidance', bounds)}
            </p>
          )}
          <div className="mt-3 flex flex-wrap gap-2">
            {canEdit ? (
              <Button
                size="sm"
                variant="secondary"
                onClick={() => void onSave()}
                loading={working && put.isPending}
                disabled={!dirty || conflicted || locked}
                data-testid="batch-save-membership"
              >
                {t('billing.provider.saveMembership')}
              </Button>
            ) : null}
            {canSubmit ? (
              <Button
                size="sm"
                onClick={() => void onSubmit()}
                loading={working && (submit.isPending || stepUp.busy)}
                disabled={record.invoices.length === 0 || dirty || conflicted || locked}
                data-testid="batch-submit"
              >
                {t('billing.provider.submitBatch')}
              </Button>
            ) : null}
          </div>
          {canSubmit ? (
            <StepUpDialog
              open={stepUp.required}
              action={t('billing.provider.submitBatch')}
              busy={stepUp.busy}
              problem={stepUp.error}
              onConfirm={(password) => {
                const pending = submitOrigin.current;
                if (!pending || !stillHere(pending, 'batch.submit') || latestEdit.current.dirty) {
                  stepUp.cancel();
                  return;
                }
                void stepUp.confirm(password);
              }}
              onCancel={stepUp.cancel}
            />
          ) : null}
        </Card>
      ) : (
        <DecisionsCard record={record} />
      )}
    </div>
  );
}

function DecisionsCard({ record }: { record: Batch }) {
  const { t } = useTranslation();
  const decided =
    record.status === 'DECIDED' || record.status === 'SETTLING' || record.status === 'CLOSED';
  // The cut of each answered invoice is the server's figure; before any answer the column
  // would be a dash in every row, so it does not exist.
  const showCut = record.invoices.some((inv) => inv.cutAmount !== undefined);
  return (
    <Card className="min-w-0">
      <h2 className="text-base font-semibold">{t('billing.provider.decisions')}</h2>
      <div className="relative mt-3 overflow-x-auto">
        <Table data-testid="decision-table">
          <THead>
            <TR>
              <TH>{t('billing.provider.number')}</TH>
              <TH>{t('billing.provider.status')}</TH>
              <TH className="text-right">{t('billing.totals.submitted')}</TH>
              <TH>{t('billing.provider.decision')}</TH>
              <TH className="text-right">{t('billing.provider.approvedAmount')}</TH>
              {showCut ? <TH className="text-right">{t('billing.totals.cut')}</TH> : null}
              <TH>{t('billing.provider.reason')}</TH>
            </TR>
          </THead>
          <TBody>
            {record.invoices.map((inv) => (
              <TR key={inv.id} data-testid="decision-row">
                <TD className="whitespace-nowrap">
                  <Link
                    to="/billing/invoices/$invoiceId"
                    params={{ invoiceId: inv.invoiceId }}
                    search={{ claims: '' }}
                    className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                  >
                    {inv.invoiceNumber}
                  </Link>
                </TD>
                <TD>
                  <Badge tone={invoiceTone(inv.invoiceStatus)}>
                    {t(`billing.invoiceStatus.${inv.invoiceStatus}`)}
                  </Badge>
                </TD>
                <TD className="text-right font-mono tabular-nums">
                  {formatMoney(inv.submittedAmount, inv.currencyCode)}
                </TD>
                <TD>
                  <Badge tone={decisionTone(inv.decision)}>
                    {inv.decision
                      ? t(`billing.decision.${inv.decision}`)
                      : t('billing.decision.pending')}
                  </Badge>
                </TD>
                <TD className="text-right font-mono tabular-nums">
                  {inv.approvedAmount ? formatMoney(inv.approvedAmount, inv.currencyCode) : '—'}
                </TD>
                {showCut ? (
                  <TD className="text-right font-mono tabular-nums" data-testid="decision-cut">
                    {inv.cutAmount ? formatMoney(inv.cutAmount, inv.currencyCode) : '—'}
                  </TD>
                ) : null}
                <TD className="text-sm">
                  {inv.reasonCode ? (
                    <>
                      <span>
                        {t(`billing.cutReasons.${inv.reasonCode}`, {
                          defaultValue: inv.reasonCode,
                        })}
                      </span>
                      {inv.reasonText ? (
                        <span className="text-fg-muted block text-xs">{inv.reasonText}</span>
                      ) : null}
                    </>
                  ) : (
                    '—'
                  )}
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      </div>
      {decided ? (
        <dl
          className="mt-3 grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm"
          data-testid="batch-totals"
        >
          <dt className="text-fg-muted">{t('billing.totals.submitted')}</dt>
          <dd className="font-mono tabular-nums">
            {formatMoney(record.submittedTotal, record.currencyCode)}
          </dd>
          <dt className="text-fg-muted">{t('billing.totals.approved')}</dt>
          <dd className="font-mono tabular-nums">
            {formatMoney(record.approvedTotal, record.currencyCode)}
          </dd>
          <dt className="text-fg-muted">{t('billing.totals.cut')}</dt>
          <dd className="font-mono tabular-nums">
            {formatMoney(record.cutTotal, record.currencyCode)}
          </dd>
          <dt className="text-fg-muted inline-flex items-center gap-1.5">
            {t('billing.totals.returned')}
            <HelpHint term="iade" />
          </dt>
          <dd className="font-mono tabular-nums">
            {formatMoney(record.returnedTotal, record.currencyCode)}
          </dd>
          <dt className="text-fg-muted">{t('billing.totals.rejected')}</dt>
          <dd className="font-mono tabular-nums">
            {formatMoney(record.rejectedTotal, record.currencyCode)}
          </dd>
        </dl>
      ) : null}
    </Card>
  );
}
