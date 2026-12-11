import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDeadline, useTranslation } from '@kapsora/i18n';
import { Badge, Button, Card, FormField, Input, ProblemAlert, Select, Spinner } from '@kapsora/ui';
import { useMutation, useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { problemOf } from './problems';
import { useLinkedDocuments } from './documents';
import { useOps, useServices } from './services';

const provisionContext = (state: ReturnType<ReturnType<typeof useServices>['store']['getState']>) =>
  JSON.stringify([state.session?.actorId, state.session?.expiresAt, state.activeTenant]);

export function RequestAuthorization({ requestId }: { requestId: string }) {
  const { t } = useTranslation();
  const context = useSession(provisionContext);
  const canReadClinical = usePermission('health.clinical.read');
  const ops = useOps();
  const tenantId = useTenantId();
  const query = useQuery({
    queryKey: ['provider', context, tenantId, 'authorizations', requestId],
    queryFn: () => ops.authorizations.list(tenantId, { requestId, limit: 100 }),
  });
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
      ) : query.data?.items.length ? (
        <ul className="divide-line mt-3 divide-y">
          {query.data.items.map((authorization) => (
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
                <ProvisionReprints
                  key={context}
                  authorizationId={authorization.id}
                  requestId={requestId}
                  reference={authorization.reference}
                  rowVersion={authorization.rowVersion}
                />
              ) : null}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-fg-muted mt-2 text-sm">{t('authorization.providerEmpty')}</p>
      )}
    </Card>
  );
}

function ProvisionReprints({
  authorizationId,
  requestId,
  reference,
  rowVersion,
}: {
  authorizationId: string;
  requestId: string;
  reference: string;
  rowVersion: number;
}) {
  const { t } = useTranslation();
  const services = useServices();
  const context = useSession(provisionContext);
  const ops = useOps();
  const tenantId = useTenantId();
  const canGenerate = usePermission('provision.generate');
  const canSign = usePermission('provision.sign');
  const [error, setError] = useState<unknown>(null);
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
    queryKey: ['provider', context, tenantId, 'provisions', authorizationId],
    queryFn: () => ops.authorizations.listProvisions(tenantId, authorizationId),
  });
  const generate = useMutation({
    mutationFn: () =>
      ops.authorizations.generateProvision(
        tenantId,
        authorizationId,
        rowVersion,
        crypto.randomUUID(),
      ),
    onSuccess: () => void query.refetch(),
  });
  const signature = useMutation({
    mutationFn: ({ revision, documentId }: { revision: number; documentId: string | undefined }) =>
      ops.authorizations.recordProvisionSignature(
        tenantId,
        authorizationId,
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
    setError(null);
    try {
      const blob = await ops.authorizations.downloadProvision(tenantId, authorizationId, revision);
      if (provisionContext(services.store.getState()) !== context) return;
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = url;
      anchor.download = `provizyon-${reference}-r${revision}.pdf`;
      document.body.appendChild(anchor);
      anchor.click();
      anchor.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (failure) {
      setError(failure);
    }
  }
  return (
    <div className="w-full space-y-2 text-sm">
      {query.isPending ? <p>{t('provision.loading')}</p> : null}
      {query.error ? <ProblemAlert problem={problemOf(query.error)} /> : null}
      {query.data?.items.map((artifact) => (
        <div
          key={artifact.id}
          className="flex min-w-0 flex-wrap items-center gap-2"
          data-testid={`provision-revision-${artifact.revision}`}
        >
          <span>{t('provision.revision', { revision: artifact.revision })}</span>
          <Button size="sm" variant="secondary" onClick={() => void download(artifact.revision)}>
            {t('provision.download')}
          </Button>
          {artifact.signature ? (
            <span>{t('provision.signed', { name: artifact.signature.recipientName })}</span>
          ) : canSign ? (
            <div className="flex flex-wrap items-end gap-2">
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
      {canSign ? (
        <p className="text-fg-muted text-xs">
          {t('provision.scanTip')}{' '}
          <a className="underline" href="#request-documents">
            {t('provision.requestDocuments')}
          </a>
        </p>
      ) : null}
      {documents.error ? <ProblemAlert problem={problemOf(documents.error)} /> : null}
      {canGenerate ? (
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
      {error ? <ProblemAlert problem={problemOf(error)} /> : null}
    </div>
  );
}
