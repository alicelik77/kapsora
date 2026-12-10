import type { Document, FiscalInboxItem } from '@kapsora/api-client';
import { usePermission, useSession, useSessionStore, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  EmptyState,
  FormField,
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
  useMinWidth,
} from '@kapsora/ui';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useState, type FormEvent } from 'react';
import { directoryContextKey, useOps } from '../api';
import { problemOf } from '../problems';
import { useFiscalImport, useFiscalInbox } from './queries';
import { MockMailboxLink } from './MockMailboxLink';
import { SyntheticMatchLink } from './SyntheticMatchLink';

function isCleanXml(document: Document) {
  return (
    document.scanStatus === 'CLEAN' &&
    document.downloadable &&
    (/^(application|text)\/([\w.+-]*\+)?xml$/i.test(document.contentType) ||
      /\.xml$/i.test(document.originalFilename))
  );
}

const MAX_XML_BYTES = 2 * 1024 * 1024;
const SCAN_POLL_MS = 2 * 60 * 1000;

export function FiscalInboxListPage() {
  const { t } = useTranslation();
  const ops = useOps();
  const tenantId = useTenantId();
  const sessionStore = useSessionStore();
  const context = useSession(directoryContextKey);
  const canImport = usePermission('fiscal.edocument.import');
  const canReadDocuments = usePermission('document.read');
  const canUploadDocuments = usePermission('document.upload');
  const canReadProviders = usePermission('provider.read');
  const wide = useMinWidth(768);
  const search: Record<string, unknown> = useSearch({ strict: false });
  const status =
    search['reviewStatus'] === 'UNMATCHED' || search['reviewStatus'] === 'LINKED_TO_MANUAL_INVOICE'
      ? search['reviewStatus']
      : undefined;
  const cursor = typeof search['cursor'] === 'string' ? search['cursor'] : undefined;
  const navigate = useNavigate();
  const [trail, setTrail] = useState<string[]>([]);
  const [documentCursor, setDocumentCursor] = useState<string | undefined>();
  const [providerCursor, setProviderCursor] = useState<string | undefined>();
  const [documentId, setDocumentId] = useState('');
  const [providerId, setProviderId] = useState('');
  const [formError, setFormError] = useState('');
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadedId, setUploadedId] = useState('');
  const [pollExpired, setPollExpired] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  useEffect(() => {
    if (!uploadedId) return;
    const timeout = window.setTimeout(() => setPollExpired(true), SCAN_POLL_MS);
    return () => window.clearTimeout(timeout);
  }, [uploadedId]);
  const inbox = useFiscalInbox(status, cursor);
  const documents = useQuery({
    queryKey: ['fiscal-import-documents', tenantId, context, documentCursor],
    queryFn: () =>
      ops.documents.list(tenantId, {
        scanStatus: 'CLEAN',
        limit: 100,
        ...(documentCursor ? { cursor: documentCursor } : {}),
      }),
    enabled: importOpen && canImport && canReadDocuments,
  });
  const providers = useQuery({
    queryKey: ['fiscal-import-providers', tenantId, context, providerCursor],
    queryFn: () =>
      ops.providers.list(tenantId, {
        limit: 100,
        ...(providerCursor ? { cursor: providerCursor } : {}),
      }),
    enabled: importOpen && canImport && canReadProviders,
  });
  const runImport = useFiscalImport();
  const uploaded = useQuery({
    queryKey: ['fiscal-uploaded-document', tenantId, context, uploadedId],
    queryFn: () => ops.documents.get(tenantId, uploadedId),
    enabled: importOpen && Boolean(uploadedId),
    refetchInterval: (query) =>
      !pollExpired &&
      (query.state.data?.data.scanStatus === 'PENDING' ||
        query.state.data?.data.scanStatus === 'SCANNING')
        ? 2_000
        : false,
  });
  const upload = useMutation({
    mutationFn: async ({
      file,
      ownerOrganizationId,
    }: {
      file: File;
      ownerOrganizationId: string;
    }) => {
      const reserved = await ops.documents.createUpload(tenantId, {
        originalFilename: file.name,
        contentType: file.type || 'application/xml',
        byteSize: file.size,
        classification: 'INTERNAL',
        ownerOrganizationId,
      });
      const target = reserved.upload;
      if (target) {
        const put = await fetch(target.url, {
          method: target.method,
          credentials: 'same-origin',
          headers: target.url.startsWith('/api/v1/documents/')
            ? {
                ...target.headers,
                'X-Tenant-ID': tenantId,
                'X-Kapsora-App': 'backoffice',
                'X-CSRF-Token': sessionStore.getState().csrfToken ?? '',
              }
            : (target.headers as Record<string, string>),
          body: file,
        });
        if (!put.ok) throw new Error(`upload refused by storage: ${put.status}`);
      }
      const bytes =
        typeof file.arrayBuffer === 'function'
          ? await file.arrayBuffer()
          : await new Promise<ArrayBuffer>((resolve, reject) => {
              const reader = new FileReader();
              reader.onload = () => resolve(reader.result as ArrayBuffer);
              reader.onerror = () => reject(reader.error ?? new Error('read failed'));
              reader.readAsArrayBuffer(file);
            });
      const digest = await crypto.subtle.digest('SHA-256', bytes);
      const sha256 = Array.from(new Uint8Array(digest), (byte) =>
        byte.toString(16).padStart(2, '0'),
      ).join('');
      return (
        await ops.documents.completeUpload(tenantId, reserved.document.id, {
          byteSize: file.size,
          sha256,
        })
      ).data;
    },
    onSuccess: (document) => {
      setUploadedId(document.id);
      setPollExpired(false);
      setDocumentId(document.id);
    },
  });
  const cleanDocuments = [
    ...(!documents.isError && !uploaded.isError && canReadDocuments
      ? (documents.data?.items ?? [])
      : []),
    ...(!uploaded.isError && !documents.isError && canReadDocuments && uploaded.data?.data
      ? [uploaded.data.data]
      : []),
  ]
    .filter((document) => isCleanXml(document) && document.ownerOrganizationId === providerId)
    .filter((document, index, all) => all.findIndex((other) => other.id === document.id) === index);
  const providerOptions = (providers.isError ? [] : (providers.data?.items ?? [])).filter(
    (provider) => provider.status === 'ACTIVE',
  );
  const selectedDocument = cleanDocuments.find((document) => document.id === documentId);
  const selectedProvider = providerOptions.find(
    (provider) => provider.tenantOrganizationId === providerId,
  );

  async function submit(event: FormEvent) {
    event.preventDefault();
    setFormError('');
    if (!selectedDocument) {
      setFormError(t('fiscalInbox.documentNotClean'));
      return;
    }
    if (!selectedProvider) {
      setFormError(t('fiscalInbox.chooseProvider'));
      return;
    }
    try {
      const imported = await runImport.mutateAsync({
        documentId,
        providerOrganizationId: providerId,
      });
      setDocumentId('');
      void navigate({ to: '/fiscal/inbox/$inboxId', params: { inboxId: imported.id } });
    } catch {
      // The server problem remains visible with the form.
    }
  }
  function startUpload() {
    setFormError('');
    if (!uploadFile || !/\.xml$/i.test(uploadFile.name) || !providerId) {
      setFormError(t('fiscalInbox.chooseDocument'));
      return;
    }
    if (uploadFile.size > MAX_XML_BYTES) {
      setFormError(t('fiscalInbox.xmlTooLarge'));
      return;
    }
    void upload
      .mutateAsync({ file: uploadFile, ownerOrganizationId: providerId })
      .catch(() => undefined);
  }

  function changeStatus(next: string) {
    setTrail([]);
    void navigate({ to: '/fiscal/inbox', search: next ? { reviewStatus: next } : {} });
  }
  function nextPage() {
    if (!inbox.data?.nextCursor) return;
    setTrail((current) => [...current, cursor ?? '']);
    void navigate({
      to: '/fiscal/inbox',
      search: { ...(status ? { reviewStatus: status } : {}), cursor: inbox.data.nextCursor },
    });
  }
  function previousPage() {
    const next = trail.at(-1);
    setTrail((current) => current.slice(0, -1));
    void navigate({
      to: '/fiscal/inbox',
      search: { ...(status ? { reviewStatus: status } : {}), ...(next ? { cursor: next } : {}) },
    });
  }
  const rows = inbox.isError ? [] : (inbox.data?.items ?? []);
  return (
    <div className="grid gap-4">
      <PageHeader title={t('fiscalInbox.title')} description={t('fiscalInbox.intro')} />
      <MockMailboxLink />
      <SyntheticMatchLink />
      <div
        className="border-line bg-surface-raised rounded-lg border p-4 text-sm"
        role="note"
        data-testid="fiscal-trust-notice"
      >
        {t('fiscalInbox.trustNotice')}
      </div>
      {canImport && canReadDocuments && canReadProviders ? (
        <>
          <Button
            variant="secondary"
            aria-expanded={importOpen}
            aria-controls="fiscal-import-panel"
            className="justify-self-start"
            onClick={() => setImportOpen((open) => !open)}
          >
            {t('fiscalInbox.addXml')}
          </Button>
          {importOpen ? (
            <section
              id="fiscal-import-panel"
              className="border-line bg-surface-raised rounded-xl border p-4 sm:p-5"
              aria-labelledby="fiscal-import-title"
            >
              <h2 id="fiscal-import-title" className="text-lg font-semibold">
                {t('fiscalInbox.importTitle')}
              </h2>
              <p className="text-fg-muted mt-1 text-sm">{t('fiscalInbox.importGuidance')}</p>
              <FormField label={t('fiscalInbox.provider')} className="mt-4 max-w-lg">
                <Select
                  value={providerId}
                  onChange={(event) => {
                    setProviderId(event.target.value);
                    setDocumentId('');
                    setUploadedId('');
                  }}
                  placeholder={t('fiscalInbox.chooseProvider')}
                  options={providerOptions.map((provider) => ({
                    value: provider.tenantOrganizationId,
                    label: provider.organizationName,
                  }))}
                />
              </FormField>
              {canUploadDocuments ? (
                <div className="mt-4 flex flex-col gap-3 sm:flex-row sm:items-end">
                  <div className="min-w-0 flex-1 text-sm">
                    <span className="font-medium">{t('fiscalInbox.uploadXml')}</span>
                    <label className="border-line focus-within:ring-primary relative mt-2 flex min-h-10 cursor-pointer items-center gap-3 rounded-md border px-3 focus-within:ring-2">
                      <span>{t('fiscalInbox.chooseFile')}</span>
                      <span className="text-fg-muted min-w-0 truncate">
                        {uploadFile?.name ?? t('fiscalInbox.noFile')}
                      </span>
                      <input
                        type="file"
                        aria-label={t('fiscalInbox.uploadXml')}
                        accept=".xml,application/xml,text/xml"
                        onChange={(event) => setUploadFile(event.target.files?.[0] ?? null)}
                        className="absolute h-8 w-8 opacity-0"
                      />
                    </label>
                  </div>
                  <Button
                    variant="secondary"
                    onClick={startUpload}
                    disabled={upload.isPending || !uploadFile || !providerId}
                  >
                    {t('fiscalInbox.uploadXml')}
                  </Button>
                </div>
              ) : null}
              {upload.isError ? <ProblemAlert problem={problemOf(upload.error)} /> : null}
              {uploadedId &&
              (uploaded.data?.data.scanStatus === 'PENDING' ||
                uploaded.data?.data.scanStatus === 'SCANNING') &&
              !pollExpired ? (
                <p role="status" className="text-fg-muted mt-2 text-sm">
                  {t('fiscalInbox.scanPending')}
                </p>
              ) : null}
              {uploadedId &&
              (uploaded.data?.data.scanStatus === 'PENDING' ||
                uploaded.data?.data.scanStatus === 'SCANNING') &&
              pollExpired ? (
                <div
                  role="status"
                  className="text-fg-muted mt-2 flex flex-wrap items-center gap-2 text-sm"
                >
                  <span>{t('fiscalInbox.scanStillPending')}</span>
                  <Button size="sm" variant="secondary" onClick={() => void uploaded.refetch()}>
                    {t('fiscalInbox.checkScan')}
                  </Button>
                </div>
              ) : null}
              {uploaded.data?.data.scanStatus === 'INFECTED' ||
              uploaded.data?.data.scanStatus === 'FAILED' ? (
                <p role="alert" className="text-danger mt-2 text-sm">
                  {t('fiscalInbox.scanFailed')}
                </p>
              ) : null}
              {uploaded.isError ? <ProblemAlert problem={problemOf(uploaded.error)} /> : null}
              <form onSubmit={submit} className="mt-4 flex flex-col gap-3 sm:flex-row sm:items-end">
                <FormField label={t('fiscalInbox.document')} className="min-w-0 flex-1">
                  <Select
                    value={documentId}
                    onChange={(event) => setDocumentId(event.target.value)}
                    placeholder={t('fiscalInbox.chooseDocument')}
                    options={cleanDocuments.map((document) => ({
                      value: document.id,
                      label: document.originalFilename,
                    }))}
                  />
                </FormField>
                <Button
                  type="submit"
                  disabled={runImport.isPending || !selectedDocument || !providerId}
                >
                  {t('fiscalInbox.import')}
                </Button>
              </form>
              {documents.isPending || providers.isPending ? <Spinner /> : null}
              {documents.isError ? <ProblemAlert problem={problemOf(documents.error)} /> : null}
              {providers.isError ? <ProblemAlert problem={problemOf(providers.error)} /> : null}
              {formError ? (
                <p role="alert" className="text-danger text-sm mt-2">
                  {formError}
                </p>
              ) : null}
              {runImport.isError ? <ProblemAlert problem={problemOf(runImport.error)} /> : null}
              {!documents.isPending && !documents.isError && cleanDocuments.length === 0 ? (
                <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.noDocuments')}</p>
              ) : null}
              {!providers.isPending && !providers.isError && providerOptions.length === 0 ? (
                <p className="text-fg-muted mt-2 text-sm">{t('fiscalInbox.noProviders')}</p>
              ) : null}
              <div className="mt-3 flex gap-2">
                {documents.data?.nextCursor ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => {
                      setDocumentCursor(documents.data?.nextCursor ?? undefined);
                      setDocumentId('');
                    }}
                  >
                    {t('fiscalInbox.next')}
                  </Button>
                ) : null}
                {providers.data?.nextCursor ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() => {
                      setProviderCursor(providers.data?.nextCursor ?? undefined);
                      setProviderId('');
                    }}
                  >
                    {t('fiscalInbox.next')}
                  </Button>
                ) : null}
              </div>
            </section>
          ) : null}
        </>
      ) : null}
      <FormField label={t('fiscalInbox.reviewStatus')} className="max-w-xs">
        <Select
          value={status ?? ''}
          onChange={(event) => changeStatus(event.target.value)}
          options={[
            { value: '', label: t('fiscalInbox.all') },
            { value: 'UNMATCHED', label: t('fiscalInbox.unmatched') },
            { value: 'LINKED_TO_MANUAL_INVOICE', label: t('fiscalInbox.linked') },
          ]}
        />
      </FormField>
      {inbox.isPending ? <Spinner /> : null}
      {inbox.isError ? (
        <ProblemAlert
          problem={problemOf(inbox.error)}
          actions={
            <Button variant="secondary" onClick={() => void inbox.refetch()}>
              {t('fiscalInbox.retry')}
            </Button>
          }
        />
      ) : null}
      {!inbox.isPending && !inbox.isError && rows.length === 0 ? (
        <EmptyState title={t('fiscalInbox.empty')} />
      ) : null}
      {rows.length ? (
        wide ? (
          <Table data-testid="fiscal-inbox-table">
            <THead>
              <TR>
                <TH>{t('fiscalInbox.number')}</TH>
                <TH>{t('fiscalInbox.issueDate')}</TH>
                <TH>{t('fiscalInbox.payable')}</TH>
                <TH>{t('fiscalInbox.reviewStatus')}</TH>
                <TH>{t('fiscalInbox.actions')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((item) => (
                <InboxRow key={item.id} item={item} />
              ))}
            </TBody>
          </Table>
        ) : (
          <div className="grid gap-3">
            {rows.map((item) => (
              <div key={item.id} className="border-line bg-surface-raised rounded-lg border p-4">
                <div className="font-medium break-all">{item.invoiceNumber}</div>
                <div className="text-fg-muted text-sm">
                  {formatDate(item.issueDate)} ·{' '}
                  {formatMoney(item.payableAmount, item.currencyCode)}
                </div>
                <Badge tone={item.reviewStatus === 'UNMATCHED' ? 'warning' : 'info'}>
                  {t(
                    item.reviewStatus === 'UNMATCHED'
                      ? 'fiscalInbox.unmatched'
                      : 'fiscalInbox.linked',
                  )}
                </Badge>
                <div className="mt-2">
                  <Link to="/fiscal/inbox/$inboxId" params={{ inboxId: item.id }}>
                    {t('fiscalInbox.open')}
                  </Link>
                </div>
              </div>
            ))}
          </div>
        )
      ) : null}
      <div className="flex gap-2">
        {cursor ? (
          <Button variant="secondary" onClick={previousPage}>
            {t('fiscalInbox.previous')}
          </Button>
        ) : null}
        {inbox.data?.nextCursor ? (
          <Button variant="secondary" onClick={nextPage}>
            {t('fiscalInbox.next')}
          </Button>
        ) : null}
      </div>
    </div>
  );
}

function InboxRow({ item }: { item: FiscalInboxItem }) {
  const { t } = useTranslation();
  return (
    <TR>
      <TD className="break-all">{item.invoiceNumber}</TD>
      <TD>{formatDate(item.issueDate)}</TD>
      <TD>{formatMoney(item.payableAmount, item.currencyCode)}</TD>
      <TD>
        <Badge tone={item.reviewStatus === 'UNMATCHED' ? 'warning' : 'info'}>
          {t(item.reviewStatus === 'UNMATCHED' ? 'fiscalInbox.unmatched' : 'fiscalInbox.linked')}
        </Badge>
      </TD>
      <TD>
        <Link to="/fiscal/inbox/$inboxId" params={{ inboxId: item.id }}>
          {t('fiscalInbox.open')}
        </Link>
      </TD>
    </TR>
  );
}
