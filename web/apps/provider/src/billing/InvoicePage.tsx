import type { CreateInvoice, Invoice, PatchInvoiceDraft } from '@kapsora/api-client';
import { usePermission } from '@kapsora/auth';
import { formatDate, formatMoney, formatQuantity, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Breadcrumb,
  Button,
  Card,
  FormField,
  Input,
  PageHeader,
  ProblemAlert,
  Select,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  Textarea,
  useMinWidth,
  useToast,
} from '@kapsora/ui';
import { Link, useNavigate, useParams, useRouter, useSearch } from '@tanstack/react-router';
import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from 'react';

import { DocumentsPanel, useLinkedDocuments } from '../documents';
import { problemOf } from '../problems';
import { useProviderOrganizationId } from '../queries';
import {
  useCancelInvoice,
  useCreateInvoice,
  useEarnings,
  useInvoice,
  useInvoiceChain,
  useInvoicePayerOptions,
  usePatchInvoice,
  usePutAllocations,
  useSubmitInvoice,
} from './queries';
import { invoiceTone } from './status';
import {
  PreparationError,
  parseSelectedClaims,
  verifyInvoicePreparation,
  type PreparedInvoice,
} from './invoicePreparation';
import { useTenantId } from '@kapsora/auth';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { sessionFingerprint, useOps, useServices } from '../services';
import { ElectronicNumberPanel } from './ElectronicNumberPanel';
import { InvoiceDecisionCard } from './InvoiceDecision';

interface HeaderForm {
  payerChoice: string;
  domainCode: string;
  invoiceNumber: string;
  invoiceDate: string;
  lineExtensionAmount: string;
  taxAmount: string;
  payableAmount: string;
  vatRate: string;
  notes: string;
}

function todayInZone(timeZone?: string): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date());
  const part = (type: string) => parts.find((item) => item.type === type)?.value ?? '';
  return `${part('year')}-${part('month')}-${part('day')}`;
}

function headerOf(record: Invoice | null, timeZone?: string): HeaderForm {
  return {
    payerChoice: record ? (record.payerOrganizationId ?? '__tenant__') : '',
    domainCode: record?.domainCode ?? '',
    invoiceNumber: record?.invoiceNumber ?? '',
    invoiceDate: record?.invoiceDate ?? todayInZone(timeZone),
    lineExtensionAmount: record?.lineExtensionAmount ?? '',
    taxAmount: record?.taxAmount ?? '',
    payableAmount: record?.payableAmount ?? '',
    vatRate: record?.vatRate ?? '',
    notes: record?.notes ?? '',
  };
}

/**
 * The invoice as the provider enters it: the header as typed, the image, the allocation to
 * approved claims with the server's running total and difference beside the payable
 * amount, and the submit that the server gates. A returned invoice offers Düzelt, which
 * opens the correction with the old figures and leaves the old one in the chain.
 */
export function InvoiceNewPage() {
  const services = useServices();
  const session = useSyncExternalStore(services.store.subscribe, () =>
    sessionFingerprint(services.store.getState()),
  );
  const search = useSearch({ from: '/app/billing/invoices/new' });
  const providerId = useProviderOrganizationId();
  const timeZone = services.store.getState().activeTenant?.tenant.defaultTimeZone;
  const source = search.claims !== undefined && !search.supersedes;
  const key = JSON.stringify([
    session,
    providerId,
    search.claims,
    search.currency,
    search.supersedes,
  ]);
  return (
    <InvoiceNewDraft
      key={key}
      providerId={providerId}
      search={search}
      selected={source}
      timeZone={timeZone}
      session={session}
    />
  );
}

async function readPreparation(
  ops: ReturnType<typeof useOps>,
  tenantId: string,
  providerId: string,
  ids: string[],
  currencyHint: string | undefined,
  withStatuses = false,
  isCurrent: () => boolean = () => true,
): Promise<PreparedInvoice & { statuses?: Record<string, string> }> {
  const checkCurrent = () => {
    if (!isCurrent()) throw new DOMException('Invoice context changed', 'AbortError');
  };
  checkCurrent();
  const [earnings, rows] = await Promise.all([
    ops.billing.earnings(tenantId, providerId, {}),
    Promise.all(
      ids.map(async (id) => {
        checkCurrent();
        const claim = (await ops.claims.get(tenantId, id)).data;
        checkCurrent();
        const readiness = await ops.claims.readiness(tenantId, id);
        checkCurrent();
        return { claim, readiness };
      }),
    ),
  ]);
  checkCurrent();
  const prepared = verifyInvoicePreparation(providerId, ids, currencyHint, earnings, rows);
  return withStatuses
    ? {
        ...prepared,
        statuses: Object.fromEntries(rows.map(({ claim }) => [claim.id, claim.status])),
      }
    : prepared;
}

function InvoiceNewDraft({
  providerId,
  search,
  selected,
  timeZone,
  session,
}: {
  providerId: string | null;
  search: { currency?: string; claims?: string; supersedes?: string };
  selected: boolean;
  timeZone: string | undefined;
  session: string;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const router = useRouter();
  const toast = useToast();
  const tenantId = useTenantId();
  const ops = useOps();
  const services = useServices();
  const canReadClaims = usePermission('claim.read');
  const canManage = usePermission('invoice.manage');
  const create = useCreateInvoice();
  const [form, setForm] = useState<HeaderForm>(() => headerOf(null, timeZone));
  const payerOptions = useInvoicePayerOptions(providerId, canManage, session);
  const [payerIssue, setPayerIssue] = useState<'required' | 'stale' | null>(null);
  const [issue, setIssue] = useState<unknown>(null);
  const [saving, setSaving] = useState(false);
  const locked = useRef(false);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const parsed = selected ? parseSelectedClaims(search.claims ?? '') : { ids: [], error: null };
  const selectedReady = selected && parsed.error === null && canReadClaims && Boolean(providerId);
  const preparation = useQuery({
    queryKey: [
      'provider',
      tenantId,
      'billing',
      'invoice-preparation',
      providerId,
      parsed.ids,
      search.currency,
    ],
    enabled: selectedReady,
    staleTime: 0,
    retry: false,
    queryFn: ({ signal }) =>
      readPreparation(
        ops,
        tenantId,
        providerId!,
        parsed.ids,
        search.currency,
        false,
        () => !signal.aborted,
      ),
  });
  const sourceReady =
    !selected || (selectedReady && preparation.isSuccess && !preparation.isFetching);
  const set = (key: keyof HeaderForm) => (value: string) =>
    setForm((f) => ({ ...f, [key]: value }));

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!providerId || !canManage || !form.domainCode || locked.current || !sourceReady) return;
    if (!form.payerChoice) {
      setPayerIssue('required');
      return;
    }
    locked.current = true;
    setSaving(true);
    setIssue(null);
    setPayerIssue(null);
    const frozenForm = { ...form };
    const frozenIds = [...parsed.ids];
    const originHref = router.state.location.href;
    const stillHere = () =>
      active.current &&
      sessionFingerprint(services.store.getState()) === session &&
      router.state.location.href === originHref;
    let verified: PreparedInvoice | null = null;
    try {
      if (selected) {
        verified = await readPreparation(
          ops,
          tenantId,
          providerId,
          frozenIds,
          search.currency,
          false,
          stillHere,
        );
        if (!stillHere()) return;
      }
      let payerId: string | null = null;
      if (frozenForm.payerChoice !== '__tenant__') {
        const fresh = await payerOptions.refetch();
        if (!stillHere()) return;
        if (fresh.error) throw fresh.error;
        const named = fresh.data?.find((option) => option.id === frozenForm.payerChoice);
        if (!named) {
          setPayerIssue('stale');
          return;
        }
        payerId = named.id;
      }
      if (!stillHere()) return;
      const body: CreateInvoice = {
        providerOrganizationId: providerId,
        payerOrganizationId: payerId,
        domainCode: frozenForm.domainCode,
        invoiceNumber: frozenForm.invoiceNumber.trim(),
        invoiceDate: frozenForm.invoiceDate,
        lineExtensionAmount: frozenForm.lineExtensionAmount.trim(),
        taxAmount: frozenForm.taxAmount.trim(),
        payableAmount: frozenForm.payableAmount.trim(),
        currencyCode: verified?.currencyCode ?? search.currency ?? 'TRY',
        ...(frozenForm.vatRate.trim() ? { vatRate: frozenForm.vatRate.trim() } : {}),
        ...(frozenForm.notes.trim() ? { notes: frozenForm.notes.trim() } : {}),
        ...(search.supersedes ? { supersedesInvoiceId: search.supersedes } : {}),
      };
      const created = await create.mutateAsync(body);
      if (!stillHere()) return;
      toast.notify({ tone: 'success', title: t('billing.provider.created') });
      void navigate({
        to: '/billing/invoices/$invoiceId',
        params: { invoiceId: created.data.id },
        search: { claims: selected ? frozenIds.join(',') : (search.claims ?? '') },
      });
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setSaving(false);
      }
    }
  }

  return (
    <div className="grid gap-4">
      <Breadcrumb
        items={[
          {
            label: t('billing.provider.invoicesTitle'),
            render: (label) => <Link to="/billing/invoices">{label}</Link>,
          },
          { label: t('billing.provider.newInvoice') },
        ]}
      />
      <PageHeader title={t('billing.provider.newInvoice')} />
      {selected ? (
        <Card data-testid="invoice-preparation">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-base font-semibold">{t('billing.provider.preparationTitle')}</h2>
            <Link to="/billing" className="text-primary text-sm underline">
              {t('billing.provider.preparation.returnToEarnings')}
            </Link>
          </div>
          {parsed.error ? (
            <p role="alert">{t(`billing.provider.preparation.${parsed.error}`)}</p>
          ) : !canReadClaims ? (
            <p role="alert">{t('billing.provider.preparation.permission')}</p>
          ) : !providerId ? (
            <Spinner />
          ) : preparation.isPending || preparation.isFetching ? (
            <Spinner />
          ) : preparation.isError ? (
            <div>
              {preparation.error instanceof PreparationError ? (
                <p role="alert">{t(`billing.provider.preparation.${preparation.error.reason}`)}</p>
              ) : (
                <ProblemAlert problem={problemOf(preparation.error)} />
              )}
              <Button size="sm" variant="secondary" onClick={() => void preparation.refetch()}>
                {t('common.retry')}
              </Button>
            </div>
          ) : preparation.data ? (
            <div>
              <p className="text-fg-muted mt-1 text-sm">
                {t('billing.provider.preparation.allocationHint')}
              </p>
              <ul className="mt-3 grid gap-2" data-testid="selected-claims">
                {preparation.data.claims.map((row) => (
                  <li key={row.id} className="flex justify-between gap-3">
                    <span className="font-mono">{row.reference}</span>
                    <span className="font-mono tabular-nums">
                      {formatMoney(row.approvedTotal, row.currencyCode)}
                    </span>
                  </li>
                ))}
              </ul>
              <Button
                size="sm"
                variant="secondary"
                className="mt-3"
                onClick={() => void preparation.refetch()}
              >
                {t('claims.readiness.refresh')}
              </Button>
            </div>
          ) : null}
        </Card>
      ) : null}
      <Card>
        <HeaderFields
          form={form}
          set={set}
          onSubmit={submit}
          disabled={saving}
          payerOptions={payerOptions}
          payerIssue={payerIssue}
        />
        <ProblemAlert problem={create.isError ? problemOf(create.error) : null} className="mt-3" />
        {issue ? (
          issue instanceof PreparationError ? (
            <p role="alert" className="mt-3">
              {t(`billing.provider.preparation.${issue.reason}`)}
            </p>
          ) : (
            <ProblemAlert problem={problemOf(issue)} className="mt-3" />
          )
        ) : null}
        <div className="mt-3">
          <Button
            onClick={(e) => submit(e as unknown as FormEvent)}
            loading={saving}
            disabled={
              !sourceReady ||
              saving ||
              !providerId ||
              !canManage ||
              !form.payerChoice ||
              !form.domainCode ||
              form.invoiceNumber.trim() === '' ||
              form.payableAmount.trim() === ''
            }
          >
            {t('common.save')}
          </Button>
        </div>
      </Card>
    </div>
  );
}

function HeaderFields({
  form,
  set,
  onSubmit,
  disabled = false,
  payerOptions,
  payerIssue,
  persistedPayer,
}: {
  form: HeaderForm;
  set: (key: keyof HeaderForm) => (value: string) => void;
  onSubmit: (e: FormEvent) => void;
  disabled?: boolean;
  payerOptions: ReturnType<typeof useInvoicePayerOptions>;
  payerIssue?: 'required' | 'stale' | null;
  persistedPayer?: { id: string; displayName: string } | null;
}) {
  const { t } = useTranslation();
  const choices = [...(payerOptions.data ?? [])];
  if (persistedPayer && !choices.some((item) => item.id === persistedPayer.id)) {
    choices.push(persistedPayer);
  }
  return (
    <form
      onSubmit={onSubmit}
      className="grid gap-3 md:grid-cols-3"
      noValidate
      data-testid="invoice-header"
    >
      <FormField
        label={t('billing.provider.number')}
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Input
          name="invoiceNumber"
          value={form.invoiceNumber}
          onChange={(e) => set('invoiceNumber')(e.target.value)}
          className="font-mono"
          disabled={disabled}
          required
        />
      </FormField>
      <FormField
        label={t('billing.provider.date')}
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Input
          type="date"
          name="invoiceDate"
          value={form.invoiceDate}
          onChange={(e) => set('invoiceDate')(e.target.value)}
          disabled={disabled}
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
          disabled={disabled}
          required
        />
      </FormField>
      <FormField label={t('billing.provider.vatRate')}>
        <Input
          name="vatRate"
          inputMode="decimal"
          value={form.vatRate}
          onChange={(e) => set('vatRate')(e.target.value)}
          className="font-mono"
          disabled={disabled}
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
            ...choices.map((item) => ({ value: item.id, label: item.displayName })),
          ]}
          disabled={disabled}
          required
        />
      </FormField>
      <div className="md:col-span-3 text-fg-muted text-sm">
        <p>{t('billing.provider.invoicePayerScopeHint')}</p>
        {payerOptions.isPending && payerOptions.fetchStatus === 'fetching' && (
          <p role="status">{t('billing.provider.batchPayerLoading')}</p>
        )}
        {payerOptions.isError && (
          <div role="alert">
            {t('billing.provider.batchPayerLoadFailed')}{' '}
            <Button type="button" variant="secondary" onClick={() => void payerOptions.refetch()}>
              {t('billing.provider.batchPayerRetry')}
            </Button>
          </div>
        )}
        {payerOptions.isSuccess && choices.length === 0 && (
          <p>{t('billing.provider.batchPayerNoKnown')}</p>
        )}
        {payerIssue && (
          <p role="alert">
            {t(
              payerIssue === 'required'
                ? 'billing.provider.batchPayerRequired'
                : 'billing.provider.batchPayerStale',
            )}
          </p>
        )}
      </div>
      <FormField
        label={t('billing.provider.lineExtension')}
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Input
          name="lineExtensionAmount"
          inputMode="decimal"
          value={form.lineExtensionAmount}
          onChange={(e) => set('lineExtensionAmount')(e.target.value)}
          className="font-mono text-right"
          disabled={disabled}
          required
        />
      </FormField>
      <FormField
        label={t('billing.provider.tax')}
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Input
          name="taxAmount"
          inputMode="decimal"
          value={form.taxAmount}
          onChange={(e) => set('taxAmount')(e.target.value)}
          className="font-mono text-right"
          disabled={disabled}
          required
        />
      </FormField>
      <FormField
        label={t('billing.provider.payable')}
        required
        requiredLabel={t('common.requiredMark')}
      >
        <Input
          name="payableAmount"
          inputMode="decimal"
          value={form.payableAmount}
          onChange={(e) => set('payableAmount')(e.target.value)}
          className="font-mono text-right"
          disabled={disabled}
          required
        />
      </FormField>
      <div className="md:col-span-3">
        <FormField label={t('billing.provider.notes')}>
          <Textarea
            name="notes"
            rows={2}
            value={form.notes}
            onChange={(e) => set('notes')(e.target.value)}
            disabled={disabled}
          />
        </FormField>
      </div>
    </form>
  );
}

/**
 * The header of an invoice that can no longer be edited here — sent, decided, or read by a role
 * without `invoice.manage` — read back as labelled values: the money formatted with its
 * currency, the date as a date, and no greyed input that looks editable and is not.
 */
function HeaderSummary({ record }: { record: Invoice }) {
  const { t } = useTranslation();
  const payer = record.payerOrganizationId
    ? record.payerName?.trim() ||
      `${t('billing.provider.batchPayerUnknown')} (${record.payerOrganizationId})`
    : t('billing.provider.batchPayerUnnamed');
  const money = (value: string | null | undefined) =>
    value ? formatMoney(value, record.currencyCode) : '—';
  return (
    <div className="grid gap-4 md:grid-cols-2" data-testid="invoice-header-summary">
      <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm [&>dd]:min-w-0 [&>dd]:break-words">
        <dt className="text-fg-muted">{t('billing.provider.number')}</dt>
        <dd className="font-mono">{record.invoiceNumber}</dd>
        <dt className="text-fg-muted">{t('billing.provider.date')}</dt>
        <dd>{formatDate(record.invoiceDate)}</dd>
        <dt className="text-fg-muted">{t('billing.provider.domain')}</dt>
        <dd>{record.domainCode ? t(`catalog.domains.${record.domainCode}`) : '—'}</dd>
        <dt className="text-fg-muted">{t('billing.provider.batchPayerLabel')}</dt>
        <dd>{payer}</dd>
        {record.vatRate ? (
          <>
            <dt className="text-fg-muted">{t('billing.provider.vatRate')}</dt>
            <dd className="font-mono tabular-nums">%{formatQuantity(record.vatRate)}</dd>
          </>
        ) : null}
        {record.notes ? (
          <>
            <dt className="text-fg-muted">{t('billing.provider.notes')}</dt>
            <dd>{record.notes}</dd>
          </>
        ) : null}
      </dl>
      <dl className="grid max-w-sm grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm">
        <dt className="text-fg-muted">{t('billing.provider.lineExtension')}</dt>
        <dd className="text-right font-mono tabular-nums" data-testid="invoice-header-net">
          {money(record.lineExtensionAmount)}
        </dd>
        <dt className="text-fg-muted">{t('billing.provider.tax')}</dt>
        <dd className="text-right font-mono tabular-nums">{money(record.taxAmount)}</dd>
        <dt className="font-medium">{t('billing.provider.payable')}</dt>
        <dd
          className="text-right font-mono font-semibold tabular-nums"
          data-testid="invoice-header-payable"
        >
          {money(record.payableAmount)}
        </dd>
      </dl>
    </div>
  );
}

export function InvoicePage() {
  const { invoiceId } = useParams({ from: '/app/billing/invoices/$invoiceId' });
  const search = useSearch({ from: '/app/billing/invoices/$invoiceId' });
  const services = useServices();
  const session = useSyncExternalStore(services.store.subscribe, () =>
    sessionFingerprint(services.store.getState()),
  );
  const providerId = useProviderOrganizationId();
  const key = JSON.stringify([session, providerId, invoiceId, search.claims]);
  return (
    <InvoiceDetailDraft
      key={key}
      invoiceId={invoiceId}
      source={search.claims}
      providerId={providerId}
      session={session}
    />
  );
}

function InvoiceDetailDraft({
  invoiceId,
  source,
  providerId,
  session,
}: {
  invoiceId: string;
  source: string | undefined;
  providerId: string | null;
  session: string;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const canManage = usePermission('invoice.manage');
  const canReadClaims = usePermission('claim.read');
  const navigate = useNavigate();
  const router = useRouter();
  const services = useServices();
  const ops = useOps();
  const tenantId = useTenantId();
  const queryClient = useQueryClient();
  const invoice = useInvoice(invoiceId);
  const chain = useInvoiceChain(invoiceId);
  const patch = usePatchInvoice(invoiceId);
  const putAllocations = usePutAllocations(invoiceId);
  const submit = useSubmitInvoice(invoiceId);
  const cancel = useCancelInvoice(invoiceId);
  const create = useCreateInvoice();
  const record = invoice.data?.data ?? null;
  const payerOptions = useInvoicePayerOptions(
    providerId,
    canManage && record?.status === 'DRAFT',
    session,
  );
  const etag = invoice.data?.etag ?? '';
  const documents = useLinkedDocuments('INVOICE', invoiceId);
  const [form, setForm] = useState<HeaderForm | null>(null);
  const [amounts, setAmounts] = useState<Record<string, string> | null>(null);
  const [baseEtag, setBaseEtag] = useState<string | null>(null);
  const [issue, setIssue] = useState<unknown>(null);
  const [payerIssue, setPayerIssue] = useState<'required' | 'stale' | null>(null);
  const [busy, setBusy] = useState(false);
  const [candidatesReady, setCandidatesReady] = useState(false);
  const locked = useRef(false);
  const active = useRef(true);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const parsedSource =
    source !== undefined && source !== '' ? parseSelectedClaims(source) : { ids: [], error: null };
  const sourceError = parsedSource.error;
  const opened = form ?? headerOf(record);
  const persisted = Object.fromEntries(
    (record?.allocations ?? []).map((a) => [a.claimId, a.allocatedAmount]),
  );
  const draftAmounts = amounts ?? persisted;
  const headerDirty = form !== null && JSON.stringify(form) !== JSON.stringify(headerOf(record));
  const allocationsDirty =
    amounts !== null && JSON.stringify(amounts) !== JSON.stringify(persisted);
  const selectedNewIds = parsedSource.ids.filter((id) => !(id in persisted));
  const pendingCandidates = selectedNewIds.length > 0 && !candidatesReady;
  const dirty = headerDirty || allocationsDirty;
  const conflict = dirty && baseEtag !== null && etag !== baseEtag;
  const set = (key: keyof HeaderForm) => (value: string) => {
    if (!dirty) setBaseEtag(etag);
    setForm((previous) => ({ ...(previous ?? headerOf(record)), [key]: value }));
  };
  const setAmount = (id: string, value: string) => {
    if (!dirty) setBaseEtag(etag);
    setAmounts((previous) => ({ ...(previous ?? persisted), [id]: value }));
  };
  const originHref = router.state.location.href;
  const stillHere = () =>
    active.current &&
    sessionFingerprint(services.store.getState()) === session &&
    router.state.location.href === originHref;
  const currentEtag = () =>
    queryClient.getQueryData<{ etag: string }>([
      'provider',
      tenantId,
      'billing',
      'invoice',
      invoiceId,
    ])?.etag;
  const mayWrite = () =>
    canManage &&
    !locked.current &&
    !conflict &&
    !sourceError &&
    Boolean(etag) &&
    currentEtag() === etag &&
    (!dirty || baseEtag === etag) &&
    stillHere();
  const adopt = () => {
    setForm(null);
    setAmounts(null);
    setBaseEtag(null);
    setIssue(null);
    setPayerIssue(null);
  };
  const finishWrite = (
    result: { data: Invoice; etag: string },
    kind: 'header' | 'allocation' | 'other',
  ) => {
    if (!stillHere()) return;
    if (currentEtag() !== etag && currentEtag() !== result.etag) return;
    queryClient.setQueryData(['provider', tenantId, 'billing', 'invoice', invoiceId], result);
    if (kind === 'header') setForm(null);
    if (kind === 'allocation') setAmounts(null);
    setBaseEtag(result.etag);
    setIssue(null);
    toast.notify({ tone: 'success', title: t('billing.provider.saved') });
  };

  if (invoice.isPending) return <Spinner />;
  if (invoice.isError) return <ProblemAlert problem={problemOf(invoice.error)} />;
  if (!record) return null;
  const isDraft = record.status === 'DRAFT';
  // The command card holds submit, correct and cancel and their notes; on a submitted or
  // decided invoice none of them applies, and an empty card is not left at the foot.
  const hasActions =
    (canManage && (isDraft || record.status === 'RETURNED')) ||
    record.status === 'RETURNED' ||
    (dirty && !conflict) ||
    pendingCandidates;
  const cleanImage = (documents.data?.items ?? []).find((d) => d.scanStatus === 'CLEAN');
  const blocked = busy || conflict || Boolean(sourceError);

  async function saveHeader(e: FormEvent) {
    e.preventDefault();
    if (!record || !opened.domainCode || !mayWrite()) return;
    if (!opened.payerChoice) {
      setPayerIssue('required');
      return;
    }
    locked.current = true;
    setBusy(true);
    setIssue(null);
    setPayerIssue(null);
    const frozen = { ...opened };
    try {
      let payerId: string | null = null;
      if (
        frozen.payerChoice !== '__tenant__' &&
        frozen.payerChoice !== record.payerOrganizationId
      ) {
        const fresh = await payerOptions.refetch();
        if (!stillHere() || currentEtag() !== etag) return;
        if (fresh.error) throw fresh.error;
        const named = fresh.data?.find((option) => option.id === frozen.payerChoice);
        if (!named) {
          setPayerIssue('stale');
          return;
        }
        payerId = named.id;
      } else if (frozen.payerChoice !== '__tenant__') {
        // The stored header itself is authoritative for an unchanged historical payer.
        payerId = record.payerOrganizationId ?? null;
      }
      if (!stillHere() || currentEtag() !== etag || (baseEtag !== null && baseEtag !== etag))
        return;
      const body: PatchInvoiceDraft = {
        domainCode: frozen.domainCode,
        invoiceNumber: frozen.invoiceNumber.trim(),
        invoiceDate: frozen.invoiceDate,
        lineExtensionAmount: frozen.lineExtensionAmount.trim(),
        taxAmount: frozen.taxAmount.trim(),
        payableAmount: frozen.payableAmount.trim(),
        notes: frozen.notes.trim() || null,
        payerOrganizationId: payerId,
        ...(frozen.vatRate.trim() ? { vatRate: frozen.vatRate.trim() } : {}),
      };
      const result = await patch.mutateAsync({ etag, body });
      finishWrite(result, 'header');
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setBusy(false);
      }
    }
  }

  async function attachImage() {
    if (!cleanImage || !mayWrite() || dirty) return;
    locked.current = true;
    setBusy(true);
    try {
      finishWrite(await patch.mutateAsync({ etag, body: { documentId: cleanImage.id } }), 'other');
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setBusy(false);
      }
    }
  }

  async function correct() {
    if (!record || !providerId || !mayWrite() || dirty) return;
    locked.current = true;
    setBusy(true);
    try {
      const created = await create.mutateAsync({
        providerOrganizationId: providerId,
        domainCode: record.domainCode,
        invoiceNumber: record.invoiceNumber,
        invoiceDate: record.invoiceDate,
        lineExtensionAmount: record.lineExtensionAmount,
        taxAmount: record.taxAmount,
        payableAmount: record.payableAmount,
        ...(record.vatRate ? { vatRate: record.vatRate } : {}),
        currencyCode: record.currencyCode,
        payerOrganizationId: record.payerOrganizationId ?? null,
        supersedesInvoiceId: record.id,
      });
      if (stillHere())
        void navigate({
          to: '/billing/invoices/$invoiceId',
          params: { invoiceId: created.data.id },
          search: { claims: '' },
        });
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setBusy(false);
      }
    }
  }

  async function saveAllocations(next: { claimId: string; allocatedAmount: string }[]) {
    if (!record || !canReadClaims || !providerId || !mayWrite()) return;
    locked.current = true;
    setBusy(true);
    setIssue(null);
    const frozen = next.map((item) => ({ ...item }));
    try {
      const newIds = frozen.filter((a) => !(a.claimId in persisted)).map((a) => a.claimId);
      if (newIds.length)
        await readPreparation(
          ops,
          tenantId,
          providerId,
          newIds,
          record.currencyCode,
          false,
          () => stillHere() && currentEtag() === etag,
        );
      if (!stillHere() || currentEtag() !== etag) return;
      finishWrite(
        await putAllocations.mutateAsync({ etag, body: { allocations: frozen } }),
        'allocation',
      );
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setBusy(false);
      }
    }
  }

  async function submitOrCancel(action: 'submit' | 'cancel') {
    if (!mayWrite() || dirty || (action === 'submit' && pendingCandidates)) return;
    locked.current = true;
    setBusy(true);
    setIssue(null);
    try {
      const result =
        action === 'submit' ? await submit.mutateAsync(etag) : await cancel.mutateAsync(etag);
      if (!stillHere()) return;
      if (currentEtag() !== etag && currentEtag() !== result.etag) return;
      queryClient.setQueryData(['provider', tenantId, 'billing', 'invoice', invoiceId], result);
      toast.notify({
        tone: action === 'submit' ? 'success' : 'info',
        title: t(`billing.provider.${action === 'submit' ? 'submitted' : 'cancelled'}`),
      });
    } catch (error) {
      if (stillHere()) setIssue(error);
    } finally {
      if (stillHere()) {
        locked.current = false;
        setBusy(false);
      }
    }
  }

  return (
    <div className="grid gap-4">
      <Breadcrumb
        items={[
          {
            label: t('billing.provider.invoicesTitle'),
            render: (label) => <Link to="/billing/invoices">{label}</Link>,
          },
          { label: record.invoiceNumber },
        ]}
      />
      <PageHeader
        title={`${t('billing.provider.invoice')} ${record.invoiceNumber}`}
        actions={
          <Badge
            tone={invoiceTone(record.status)}
            data-testid="invoice-status"
            data-tour="invoice-detail-status"
          >
            {t(`billing.invoiceStatus.${record.status}`)}
          </Badge>
        }
      />
      <p className="text-fg-muted text-sm">
        {t('billing.provider.batchPayerLabel')}:{' '}
        {record.payerOrganizationId
          ? record.payerName?.trim() ||
            `${t('billing.provider.batchPayerUnknown')} (${record.payerOrganizationId})`
          : t('billing.provider.batchPayerUnnamed')}
      </p>

      <InvoiceDecisionCard record={record} />

      {!sourceError ? (
        <ElectronicNumberPanel
          status={record.status}
          invoiceId={invoiceId}
          invoiceEtag={etag}
          reference={record.invoiceNumber}
        />
      ) : null}

      <Card>
        <h2 className="text-base font-semibold">{t('billing.provider.invoice')}</h2>
        <div className="mt-3">
          {!isDraft || !canManage ? (
            <HeaderSummary record={record} />
          ) : (
            <HeaderFields
              form={opened}
              set={set}
              onSubmit={saveHeader}
              disabled={!isDraft || !canManage || busy || conflict || Boolean(sourceError)}
              payerOptions={payerOptions}
              payerIssue={payerIssue}
              persistedPayer={
                record.payerOrganizationId
                  ? {
                      id: record.payerOrganizationId,
                      displayName:
                        record.payerName?.trim() ||
                        `${t('billing.provider.batchPayerUnknown')} (${record.payerOrganizationId})`,
                    }
                  : null
              }
            />
          )}
        </div>
        <ProblemAlert problem={issue ? problemOf(issue) : null} className="mt-3" />
        {sourceError ? (
          <p role="alert">{t(`billing.provider.preparation.${sourceError}`)}</p>
        ) : null}
        {conflict ? (
          <div role="alert" className="mt-3">
            <p>{t('billing.provider.detailConflict')}</p>
            <Button size="sm" variant="secondary" onClick={adopt} data-testid="invoice-reload">
              {t('billing.provider.discardAndReload')}
            </Button>
          </div>
        ) : null}
        {isDraft && canManage ? (
          <div className="mt-3">
            <Button
              size="sm"
              variant="secondary"
              onClick={(e) => saveHeader(e as unknown as FormEvent)}
              loading={busy}
              disabled={blocked}
            >
              {t('billing.provider.saveHeader')}
            </Button>
          </div>
        ) : null}
      </Card>

      <Card>
        <h2 className="text-base font-semibold">{t('billing.provider.image')}</h2>
        <p className="text-fg-muted mt-1 text-sm">{t('billing.provider.imageHint')}</p>
        <div className="mt-3">
          <DocumentsPanel
            aggregateType="INVOICE"
            aggregateId={record.id}
            requiredTypes={['INVOICE']}
            readOnly={!isDraft || !canManage || blocked || dirty}
          />
        </div>
        {isDraft && canManage && cleanImage && record.documentId !== cleanImage.id ? (
          <div className="mt-2">
            <Button
              size="sm"
              variant="secondary"
              onClick={attachImage}
              loading={busy}
              disabled={blocked || dirty}
            >
              {t('common.save')}
            </Button>
          </div>
        ) : null}
      </Card>

      <AllocationsCard
        record={record}
        editable={isDraft && canManage && canReadClaims && !sourceError}
        candidateIds={parsedSource.ids}
        amounts={draftAmounts}
        setAmount={setAmount}
        onSave={saveAllocations}
        saving={busy}
        blocked={blocked}
        providerId={providerId}
        session={session}
        onValidationStateChange={setCandidatesReady}
      />

      {hasActions ? (
        <Card data-testid="invoice-actions">
          <div className="flex flex-wrap gap-2">
            {isDraft && canManage ? (
              <Button
                onClick={() => void submitOrCancel('submit')}
                loading={busy}
                disabled={blocked || dirty || pendingCandidates}
                data-testid="invoice-submit"
              >
                {t('billing.provider.submit')}
              </Button>
            ) : null}
            {record.status === 'RETURNED' && canManage ? (
              <Button
                onClick={correct}
                loading={busy}
                disabled={blocked || dirty}
                data-testid="invoice-correct"
              >
                {t('billing.provider.correct')}
              </Button>
            ) : null}
            {canManage && (isDraft || record.status === 'RETURNED') ? (
              <Button
                variant="secondary"
                onClick={() => void submitOrCancel('cancel')}
                loading={busy}
                disabled={blocked || dirty}
              >
                {t('billing.provider.cancel')}
              </Button>
            ) : null}
          </div>
          {dirty && !conflict ? (
            <p role="status" className="text-fg-muted mt-2 text-sm">
              {t('billing.provider.saveBeforeSubmit')}
            </p>
          ) : null}
          {pendingCandidates ? (
            <p role="status" className="text-fg-muted mt-2 text-sm">
              {t('billing.provider.validateBeforeSubmit')}
            </p>
          ) : null}
          {record.status === 'RETURNED' ? (
            <p className="text-fg-muted mt-2 text-sm">{t('billing.provider.correctHint')}</p>
          ) : null}
        </Card>
      ) : null}

      {chain.data && chain.data.length > 1 ? (
        <Card>
          <h2 className="text-base font-semibold">{t('billing.provider.chain')}</h2>
          <ol className="mt-2 grid gap-1 text-sm" data-testid="invoice-chain">
            {chain.data.map((item) => (
              <li key={item.id} className="flex flex-wrap items-baseline gap-x-3">
                <Link
                  to="/billing/invoices/$invoiceId"
                  params={{ invoiceId: item.id }}
                  search={{ claims: '' }}
                  className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                >
                  {item.invoiceNumber}
                </Link>
                <span className="text-fg-muted">{formatDate(item.invoiceDate)}</span>
                <Badge tone={invoiceTone(item.status)}>
                  {t(`billing.invoiceStatus.${item.status}`)}
                </Badge>
              </li>
            ))}
          </ol>
        </Card>
      ) : null}
    </div>
  );
}

/**
 * The allocation table: the invoiceable claims the earnings view named plus whatever this
 * invoice already carries, one amount per claim, and the server's running total and
 * difference beside the payable amount after every save.
 */
function AllocationsCard({
  record,
  editable,
  candidateIds,
  amounts,
  setAmount,
  onSave,
  saving,
  blocked,
  providerId,
  session,
  onValidationStateChange,
}: {
  record: Invoice;
  editable: boolean;
  candidateIds: string[];
  amounts: Record<string, string>;
  setAmount: (id: string, value: string) => void;
  onSave: (allocations: { claimId: string; allocatedAmount: string }[]) => void;
  saving: boolean;
  blocked: boolean;
  providerId: string | null;
  session: string;
  onValidationStateChange: (ready: boolean) => void;
}) {
  const { t } = useTranslation();
  const wide = useMinWidth(768);
  const ops = useOps();
  const tenantId = useTenantId();
  const canReadClaims = usePermission('claim.read');
  const earnings = useEarnings(
    editable ? providerId : null,
    { currency: record.currencyCode },
    true,
    session,
  );
  const invoiceable =
    earnings.data?.currencies.find((c) => c.currencyCode === record.currencyCode)
      ?.invoiceableClaimIds ?? [];
  // Keep every candidate from the earnings link. Hydrate only the rows the provider opens.
  // Existing allocations come first; amounts entered on earlier rows remain in state.
  const allIds = Array.from(
    new Set([...record.allocations.map((a) => a.claimId), ...candidateIds, ...invoiceable]),
  );
  const [visibleCount, setVisibleCount] = useState(() =>
    Math.max(
      record.allocations.length,
      Math.min(3, new Set([...record.allocations.map((a) => a.claimId), ...candidateIds]).size),
    ),
  );
  const ids = editable ? allIds.slice(0, visibleCount) : record.allocations.map((a) => a.claimId);
  const hasMore = editable && visibleCount < allIds.length;
  const newIds = ids.filter((id) => !record.allocations.some((a) => a.claimId === id));
  const newWrittenIds = newIds.filter((id) => Boolean(amounts[id]?.trim()));
  const preparation = useQuery({
    queryKey: [
      'provider',
      tenantId,
      'billing',
      'invoice-detail-candidates',
      session,
      providerId,
      record.id,
      record.currencyCode,
      newIds,
    ],
    enabled: editable && canReadClaims && Boolean(providerId) && newIds.length > 0,
    retry: false,
    staleTime: 0,
    queryFn: ({ signal }) =>
      readPreparation(
        ops,
        tenantId,
        providerId!,
        newIds,
        record.currencyCode,
        true,
        () => !signal.aborted,
      ),
  });
  const summaries = new Map(
    preparation.isSuccess && !preparation.isFetching
      ? preparation.data.claims.map((row) => [row.id, row] as const)
      : [],
  );
  useEffect(() => {
    onValidationStateChange(
      preparation.isSuccess &&
        !preparation.isFetching &&
        !earnings.isFetching &&
        candidateIds.every(
          (id) =>
            record.allocations.some((allocation) => allocation.claimId === id) ||
            preparation.data?.claims.some((claim) => claim.id === id),
        ),
    );
  }, [
    candidateIds,
    earnings.isFetching,
    onValidationStateChange,
    preparation.data,
    preparation.isFetching,
    preparation.isSuccess,
    record.allocations,
  ]);

  const rows = ids.map((id) => {
    const allocated = record.allocations.find((a) => a.claimId === id);
    const summary = summaries.get(id);
    return {
      claimId: id,
      reference: allocated?.claimReference ?? summary?.reference ?? '…',
      approvedTotal: allocated?.approvedTotal ?? summary?.approvedTotal ?? null,
      status:
        allocated?.claimStatus ??
        (preparation.isSuccess && !preparation.isFetching
          ? preparation.data.statuses?.[id]
          : null) ??
        null,
      amount: amounts[id] ?? '',
    };
  });

  return (
    <Card className="min-w-0">
      <h2 className="text-base font-semibold">{t('billing.provider.allocations')}</h2>
      <p className="text-fg-muted mt-1 text-sm">
        {t(editable ? 'billing.provider.pickHint' : 'billing.provider.allocationsReadOnlyHint')}
      </p>
      {preparation.isError ? (
        <div className="mt-3">
          {preparation.error instanceof PreparationError ? (
            <p role="alert">{t(`billing.provider.preparation.${preparation.error.reason}`)}</p>
          ) : (
            <ProblemAlert problem={problemOf(preparation.error)} />
          )}
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              void earnings.refetch().then(() => preparation.refetch());
            }}
          >
            {t('common.retry')}
          </Button>
        </div>
      ) : null}
      {rows.length === 0 ? (
        hasMore ? null : (
          <p className="text-fg-muted mt-3 text-sm">{t('billing.provider.noInvoiceable')}</p>
        )
      ) : !wide ? (
        <ul className="mt-3 grid gap-2" data-testid="allocation-table">
          {rows.map((row) => (
            <li
              key={row.claimId}
              className="bg-surface-raised border-line rounded-lg border p-3"
              data-testid="allocation-row"
            >
              <div className="flex items-baseline justify-between gap-3">
                <span className="font-mono text-xs">{row.reference}</span>
                <span className="text-fg-muted text-sm">
                  {row.status ? t(`claims.status.${row.status}`) : '…'}
                </span>
              </div>
              <p className="text-fg-muted mt-1 flex justify-between text-sm">
                <span>{t('billing.provider.approvedTotal')}</span>
                <span className="text-fg font-mono tabular-nums">
                  {row.approvedTotal === null
                    ? '…'
                    : formatMoney(row.approvedTotal, record.currencyCode)}
                </span>
              </p>
              {editable ? (
                <div className="mt-2">
                  <Input
                    inputMode="decimal"
                    value={row.amount}
                    onChange={(e) => setAmount(row.claimId, e.target.value)}
                    disabled={blocked}
                    aria-label={`${t('billing.provider.allocation')} ${row.reference}`}
                    className="text-right font-mono"
                  />
                </div>
              ) : (
                <p className="mt-1 flex justify-between text-sm">
                  <span className="text-fg-muted">{t('billing.provider.allocation')}</span>
                  <span className="font-mono tabular-nums">
                    {row.amount ? formatMoney(row.amount, record.currencyCode) : '—'}
                  </span>
                </p>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <div className="relative mt-3 overflow-x-auto">
          <Table data-testid="allocation-table">
            <THead>
              <TR>
                <TH>{t('claims.title')}</TH>
                <TH>{t('billing.provider.status')}</TH>
                <TH className="text-right">{t('billing.provider.approvedTotal')}</TH>
                <TH className="text-right">{t('billing.provider.allocation')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((row) => (
                <TR key={row.claimId} data-testid="allocation-row">
                  <TD className="font-mono text-xs whitespace-nowrap">{row.reference}</TD>
                  <TD>{row.status ? t(`claims.status.${row.status}`) : '…'}</TD>
                  <TD className="text-right font-mono tabular-nums">
                    {row.approvedTotal === null
                      ? '…'
                      : formatMoney(row.approvedTotal, record.currencyCode)}
                  </TD>
                  <TD className="text-right">
                    {editable ? (
                      <Input
                        inputMode="decimal"
                        value={row.amount}
                        onChange={(e) => setAmount(row.claimId, e.target.value)}
                        disabled={blocked}
                        aria-label={`${t('billing.provider.allocation')} ${row.reference}`}
                        className="w-32 text-right font-mono"
                      />
                    ) : (
                      <span className="font-mono tabular-nums">
                        {row.amount ? formatMoney(row.amount, record.currencyCode) : '—'}
                      </span>
                    )}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      )}
      {hasMore ? (
        <Button
          size="sm"
          variant="secondary"
          className="mt-3"
          onClick={() => setVisibleCount((count) => count + 3)}
          data-testid="allocation-show-more"
        >
          {t('billing.provider.showMoreClaims')}
        </Button>
      ) : null}
      <dl
        className="mt-3 max-w-sm grid grid-cols-[max-content_minmax(0,1fr)] gap-x-6 gap-y-1 text-sm"
        data-testid="allocation-totals"
        data-tour="invoice-allocation-totals"
      >
        <dt className="text-fg-muted">{t('billing.provider.payable')}</dt>
        <dd className="text-right font-mono tabular-nums">
          {formatMoney(record.payableAmount, record.currencyCode)}
        </dd>
        <dt className="text-fg-muted">{t('billing.provider.allocationTotal')}</dt>
        <dd className="text-right font-mono tabular-nums">
          {formatMoney(record.allocationTotal, record.currencyCode)}
        </dd>
        <dt className="text-fg-muted">{t('billing.provider.difference')}</dt>
        <dd className="text-right font-mono tabular-nums" data-testid="allocation-difference">
          {formatMoney(record.allocationDifference, record.currencyCode)}
        </dd>
      </dl>
      <p className="text-fg-muted mt-1 text-xs">{t('billing.provider.differenceHint')}</p>
      {editable ? (
        <div className="mt-3">
          <Button
            size="sm"
            variant="secondary"
            onClick={() =>
              onSave(
                Object.entries(amounts)
                  .filter(([, amount]) => amount.trim() !== '')
                  .map(([claimId, amount]) => ({ claimId, allocatedAmount: amount.trim() })),
              )
            }
            loading={saving}
            disabled={
              blocked ||
              (newWrittenIds.length > 0 &&
                (earnings.isPending ||
                  earnings.isFetching ||
                  earnings.isError ||
                  preparation.isPending ||
                  preparation.isFetching ||
                  preparation.isError))
            }
          >
            {t('billing.provider.saveAllocations')}
          </Button>
        </div>
      ) : null}
    </Card>
  );
}
