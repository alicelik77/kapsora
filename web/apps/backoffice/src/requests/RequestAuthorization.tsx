import {
  ApiError,
  type Authorization,
  type CreateAuthorization,
  type ServiceRequest,
} from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDateTime, formatDeadline, useTranslation } from '@kapsora/i18n';
import { Badge, Button, Card, FormField, Input, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';

import { useOps, useServices } from '../api';
import { problemOf } from '../problems';
import { useLinkedDocuments } from '../documents/queries';

/** Medical approval and reserving the member's entitlement are separate decisions. */
const provisionContext = (state: ReturnType<ReturnType<typeof useServices>['store']['getState']>) =>
  JSON.stringify([state.session?.actorId, state.session?.expiresAt, state.activeTenant]);

export function RequestAuthorization({ request }: { request: ServiceRequest }) {
  const { t } = useTranslation();
  const context = useSession(provisionContext);
  const canReadClinical = usePermission('health.clinical.read');
  const ops = useOps();
  const tenantId = useTenantId();
  const canManage = usePermission('authorization.manage');
  const [validTo, setValidTo] = useState('');
  const [dateError, setDateError] = useState(false);
  const [attempt, setAttempt] = useState<CreateAuthorization | null>(null);
  const query = useQuery({
    queryKey: ['authorizations', context, tenantId, request.id],
    queryFn: () => ops.authorizations.list(tenantId, { requestId: request.id, limit: 100 }),
  });
  const create = useMutation({
    mutationFn: (body: CreateAuthorization) =>
      ops.authorizations.create(
        tenantId,
        body,
        `request-authorization:${request.id}:v${request.currentVersionNo}`,
      ),
    onError: (error) => {
      // A rejected validation can be corrected; a network failure may have committed.
      if (error instanceof ApiError && error.status === 422) setAttempt(null);
    },
    onSettled: () => query.refetch(),
  });
  const listed = query.data?.items ?? [];
  const confirmed = create.data?.data;
  // A successful command is authoritative even if a following read is temporarily stale.
  const authorizations =
    confirmed && !listed.some((a) => a.id === confirmed.id) ? [confirmed, ...listed] : listed;
  const approved = request.status === 'APPROVED' || request.status === 'PARTIALLY_APPROVED';

  function submit(event: FormEvent) {
    event.preventDefault();
    const deadline = new Date(validTo);
    if (!attempt && (!Number.isFinite(deadline.getTime()) || deadline.getTime() <= Date.now())) {
      setDateError(true);
      return;
    }
    // Freeze an uncertain submission, including across the automatic list refresh.
    // The deterministic key also prevents a refresh/double click creating another hold.
    const body = attempt ?? { requestId: request.id, validTo: deadline.toISOString() };
    setAttempt(body);
    setDateError(false);
    create.mutate(body);
  }

  return (
    <Card data-testid="request-authorization">
      <h2 className="text-base font-semibold">{t('authorization.title')}</h2>
      {query.isPending ? (
        <p className="text-fg-muted mt-3 flex items-center gap-2 text-sm" role="status">
          <Spinner /> {t('common.loading')}
        </p>
      ) : query.error ? (
        <div className="mt-3">
          <ProblemAlert
            problem={problemOf(query.error)}
            actions={
              <Button size="sm" variant="secondary" onClick={() => void query.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        </div>
      ) : authorizations.length ? (
        <ul className="divide-line mt-3 divide-y">
          {authorizations.map((authorization) => (
            <li
              key={authorization.id}
              className="flex flex-wrap items-start justify-between gap-3 py-3 first:pt-0 last:pb-0"
            >
              <div className="min-w-0">
                <p className="break-words font-mono text-sm">{authorization.reference}</p>
                <p className="text-fg-muted mt-1 text-sm">
                  {t('authorization.validUntil', { date: formatDeadline(authorization.validTo) })}
                </p>
              </div>
              <Badge
                tone={
                  authorization.status === 'CANCELLED' || authorization.status === 'EXPIRED'
                    ? 'neutral'
                    : 'info'
                }
              >
                {t(`authorization.status.${authorization.status}`)}
              </Badge>
              {canReadClinical ? (
                <ProvisionActions
                  key={context}
                  authorization={authorization}
                  requestId={request.id}
                />
              ) : null}
            </li>
          ))}
        </ul>
      ) : (
        <>
          <p className="text-fg-muted mt-2 text-sm">
            {t(approved ? 'authorization.empty' : 'authorization.none')}
          </p>
          {approved && canManage ? (
            <form
              className="mt-4 grid gap-3 sm:grid-cols-[minmax(0,20rem)_max-content] sm:items-end"
              onSubmit={submit}
            >
              <FormField
                label={t('authorization.deadline')}
                required
                error={dateError ? t('authorization.futureDate') : undefined}
              >
                <Input
                  type="datetime-local"
                  required
                  value={validTo}
                  disabled={create.isPending || attempt !== null}
                  onChange={(event) => {
                    setValidTo(event.target.value);
                    setDateError(false);
                  }}
                />
              </FormField>
              <Button type="submit" disabled={create.isPending || query.isFetching}>
                {create.isPending
                  ? t('authorization.reserving')
                  : attempt
                    ? t('authorization.retry')
                    : t('authorization.reserve')}
              </Button>
              <p className="text-fg-muted text-sm sm:col-span-2">{t('authorization.effect')}</p>
              {create.error ? (
                <div className="sm:col-span-2">
                  <ProblemAlert problem={problemOf(create.error)} />
                </div>
              ) : null}
            </form>
          ) : null}
        </>
      )}
    </Card>
  );
}

function ProvisionActions({
  authorization,
  requestId,
}: {
  authorization: Authorization;
  requestId: string;
}) {
  const { t } = useTranslation();
  const services = useServices();
  const context = useSession(provisionContext);
  const ops = useOps();
  const tenantId = useTenantId();
  const canManage = usePermission('authorization.manage');
  const [downloadError, setDownloadError] = useState<unknown>(null);
  const [recipientName, setRecipientName] = useState('');
  const [selectedDocuments, setSelectedDocuments] = useState<Record<number, string>>({});
  const documents = useLinkedDocuments('SERVICE_REQUEST', requestId);
  const signedDocuments = (documents.data?.items ?? []).filter(
    (doc) =>
      doc.scanStatus === 'CLEAN' &&
      doc.downloadable &&
      doc.classification === 'HEALTH' &&
      doc.links.some(
        (link) =>
          link.aggregateType === 'SERVICE_REQUEST' &&
          link.aggregateId === requestId &&
          link.documentTypeCode === 'SIGNED_PROVISION',
      ),
  );
  const query = useQuery({
    queryKey: ['provisions', context, tenantId, authorization.id],
    queryFn: () => ops.authorizations.listProvisions(tenantId, authorization.id),
  });
  const generate = useMutation({
    mutationFn: () =>
      ops.authorizations.generateProvision(
        tenantId,
        authorization.id,
        authorization.rowVersion,
        crypto.randomUUID(),
      ),
    onSuccess: () => void query.refetch(),
  });
  const signature = useMutation({
    mutationFn: ({ revision, documentId }: { revision: number; documentId: string | undefined }) =>
      ops.authorizations.recordProvisionSignature(
        tenantId,
        authorization.id,
        revision,
        {
          recipientName: recipientName.trim(),
          ...(documentId ? { signedDocumentId: documentId } : {}),
        },
        crypto.randomUUID(),
      ),
    onSuccess: () => {
      setRecipientName('');
      setSelectedDocuments({});
      void query.refetch();
    },
  });
  async function download(revision: number) {
    setDownloadError(null);
    try {
      const blob = await ops.authorizations.downloadProvision(tenantId, authorization.id, revision);
      if (provisionContext(services.store.getState()) !== context) return;
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = `provizyon-${authorization.reference}-r${revision}.pdf`;
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (error) {
      setDownloadError(error);
    }
  }
  return (
    <div className="w-full space-y-2 text-sm">
      <p className="font-medium">{t('provision.title')}</p>
      {query.isPending ? <p>{t('provision.loading')}</p> : null}
      {query.error ? <ProblemAlert problem={problemOf(query.error)} /> : null}
      {query.data?.items.map((artifact) => (
        <div
          key={artifact.id}
          className="border-line rounded border p-2"
          data-testid={`provision-revision-${artifact.revision}`}
        >
          <p>
            {t('provision.revision', { revision: artifact.revision })} ·{' '}
            {formatDateTime(artifact.generatedAt)}
          </p>
          <Button size="sm" variant="secondary" onClick={() => void download(artifact.revision)}>
            {t('provision.download')}
          </Button>
          {artifact.signature ? (
            <p>{t('provision.signed', { name: artifact.signature.recipientName })}</p>
          ) : canManage ? (
            <div className="mt-2 flex flex-wrap items-end gap-2">
              <FormField label={t('provision.recipient')}>
                <Input
                  maxLength={200}
                  value={recipientName}
                  onChange={(event) => setRecipientName(event.target.value)}
                />
              </FormField>
              <FormField label={t('provision.signedScanOptional')}>
                <Select
                  value={selectedDocuments[artifact.revision] ?? ''}
                  onChange={(event) =>
                    setSelectedDocuments((previous) => ({
                      ...previous,
                      [artifact.revision]: event.target.value,
                    }))
                  }
                  placeholder={t('provision.noSignedScan')}
                  options={signedDocuments.map((doc) => ({
                    value: doc.id,
                    label: doc.originalFilename,
                  }))}
                />
              </FormField>
              <Button
                size="sm"
                disabled={
                  !recipientName.trim() ||
                  signature.isPending ||
                  Boolean(
                    selectedDocuments[artifact.revision] &&
                    !signedDocuments.some((doc) => doc.id === selectedDocuments[artifact.revision]),
                  )
                }
                onClick={() =>
                  signature.mutate({
                    revision: artifact.revision,
                    documentId: selectedDocuments[artifact.revision],
                  })
                }
              >
                {t('provision.recordSignature')}
              </Button>
              {selectedDocuments[artifact.revision] &&
              !signedDocuments.some((doc) => doc.id === selectedDocuments[artifact.revision]) ? (
                <p className="text-warning text-xs">{t('provision.scanUnavailable')}</p>
              ) : null}
            </div>
          ) : null}
        </div>
      ))}
      {canManage ? (
        <p className="text-fg-muted text-xs">
          {t('provision.scanTip')}{' '}
          <a className="underline" href="#request-documents-section">
            {t('provision.requestDocuments')}
          </a>
        </p>
      ) : null}
      {documents.error ? <ProblemAlert problem={problemOf(documents.error)} /> : null}
      {canManage ? (
        <Button
          size="sm"
          variant="secondary"
          disabled={generate.isPending}
          onClick={() => generate.mutate()}
        >
          {t('provision.generate')}
        </Button>
      ) : null}
      {generate.error ? <ProblemAlert problem={problemOf(generate.error)} /> : null}
      {signature.error ? <ProblemAlert problem={problemOf(signature.error)} /> : null}
      {downloadError ? <ProblemAlert problem={problemOf(downloadError)} /> : null}
    </div>
  );
}
