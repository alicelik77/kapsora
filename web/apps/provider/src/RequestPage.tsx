import { formatDate, formatDateTime, useTranslation } from '@kapsora/i18n';
import type { ServiceRequest } from '@kapsora/api-client';
import { usePermission, useSession } from '@kapsora/auth';
import {
  Badge,
  Breadcrumb,
  Button,
  Card,
  PageHeader,
  ProblemAlert,
  ServiceLabel,
  Spinner,
} from '@kapsora/ui';
import { Link, useParams } from '@tanstack/react-router';

import { useState } from 'react';
import { RequestCancel } from './RequestCancel';
import { RequestCorrection } from './RequestCorrection';
import { RequestAuthorization } from './RequestAuthorization';
import { DocumentsPanel } from './documents';
import { useRequest, useServiceName } from './queries';
import { problemOf } from './problems';
import { canOpen } from './access';
import { requestDetailCopy } from './requestDetailCopy';
import { qty } from './health/words';
import { useOpenCasesOfPerson } from './health/queries';

function RequestedServiceLine({ item }: { item: ServiceRequest['items'][number] }) {
  const { t, i18n } = useTranslation();
  const copy = requestDetailCopy(i18n.resolvedLanguage ?? i18n.language);
  // The line carries the catalogue name; a line without it falls back to the catalogue read.
  const lookedUp = useServiceName(item.serviceName ? null : item.serviceDefinitionId);
  const name = item.serviceName ?? lookedUp;
  return (
    <li className="min-w-0 break-words">
      <ServiceLabel
        name={name}
        code={item.serviceCode}
        pending={name === undefined}
        fallback={copy.unknownService}
      />{' '}
      · {copy.quantity}: {qty(item.requestedQuantity)} {t(`units.${item.unitType}`)}
    </li>
  );
}

/**
 * One of the provider's requests: what it is, what it is waiting for, and — when it is
 * waiting for a document — the place to attach it. The state a file is in is shown as
 * the server reports it; nothing here is optimistic.
 */
export function RequestPage() {
  const { t, i18n } = useTranslation();
  const copy = requestDetailCopy(i18n.resolvedLanguage ?? i18n.language);
  const { requestId } = useParams({ from: '/app/requests/$requestId' });
  const query = useRequest(requestId);
  const [editorEpoch, setEditorEpoch] = useState(0);
  const canEdit = usePermission('service_request.create');
  const canSubmit = usePermission('service_request.submit');
  const canOpenCase = useSession((s) =>
    canOpen('caseOpen', s.activeTenant?.permissions ?? [], true),
  );
  // The name is on the row (WP-I5-05 section 2.6); the request is read once either way.
  const personName = query.data?.data.personDisplayName;
  const firstItem = query.data?.data.items[0];
  const lookedUpService = useServiceName(
    firstItem?.serviceName ? null : firstItem?.serviceDefinitionId,
  );
  const serviceName = firstItem?.serviceName ?? lookedUpService;
  const loaded = query.data?.data;
  const isApproved = loaded?.status === 'APPROVED' || loaded?.status === 'PARTIALLY_APPROVED';
  // The request carries no case reference: an approved request asks once which cases of
  // its person are open here, so its next step never offers a case that already exists.
  const openCases = useOpenCasesOfPerson(loaded?.personId, isApproved && canOpenCase);

  if (query.isPending) {
    return (
      <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
        <Spinner /> {t('common.loading')}
      </div>
    );
  }
  if (query.error || !query.data) {
    return (
      <ProblemAlert
        page
        problem={problemOf(query.error)}
        actions={
          <Button size="sm" variant="secondary" onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
    );
  }
  const request = query.data.data;
  const waiting = request.status === 'PENDING_DOCUMENT';
  const closed =
    request.status === 'REJECTED' ||
    request.status === 'CANCELLED' ||
    request.status === 'EXPIRED' ||
    request.status === 'CLOSED';
  const approved = isApproved;
  const cases = openCases.data?.items ?? [];
  const linkedCase = cases.find((c) => c.serviceRequestId === request.id);
  const existingCase = linkedCase ?? cases.find((c) => c.enrollmentId === request.enrollmentId);
  // While the lookup is out the action waits rather than changing under the cursor; a failed
  // lookup falls back to opening a case, which the server still checks.
  const caseLookupPending = approved && canOpenCase && openCases.isPending;
  const draftDescription =
    canEdit && canSubmit
      ? request.returnReasonCode
        ? copy.returned
        : copy.draft
      : canEdit
        ? request.returnReasonCode
          ? copy.returnedEdit
          : copy.draftEdit
        : canSubmit
          ? request.returnReasonCode
            ? copy.returnedSubmit
            : copy.draftSubmit
          : copy.draftReadOnly;
  const nextDescription =
    request.status === 'DRAFT'
      ? draftDescription
      : request.status === 'PENDING_DOCUMENT'
        ? copy.document
        : request.status === 'PENDING_REVIEW'
          ? copy.review
          : request.status === 'SUBMITTED'
            ? copy.submitted
            : approved
              ? canOpenCase
                ? linkedCase
                  ? copy.approvedLinkedCase
                  : existingCase
                    ? copy.approvedOpenCase
                    : copy.approvedCase
                : copy.approved
              : request.status === 'ELIGIBILITY_FAILED'
                ? copy.failed
                : request.status === 'REJECTED'
                  ? copy.rejected
                  : request.status === 'CANCELLED'
                    ? copy.cancelled
                    : request.status === 'EXPIRED'
                      ? copy.expired
                      : copy.closed;
  const actionClass =
    'inline-flex min-h-10 max-w-full items-center justify-center rounded-lg border border-primary bg-primary px-4 text-center text-sm font-semibold text-primary-fg shadow-sm transition-colors hover:border-primary-strong hover:bg-primary-strong';

  return (
    <>
      <PageHeader
        title={request.reference}
        description={[personName, serviceName].filter(Boolean).join(' · ') || undefined}
        breadcrumb={
          <Breadcrumb
            items={[
              {
                label: t('provider.myRequests.title'),
                render: (label) => <Link to="/requests">{label}</Link>,
              },
              { label: request.reference },
            ]}
          />
        }
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <RequestCancel key={request.id} current={query.data} />
            <Badge tone={waiting ? 'warning' : request.status === 'REJECTED' ? 'danger' : 'info'}>
              {t(`requests.status.${request.status}`)}
            </Badge>
          </div>
        }
      />
      <div className="grid min-w-0 gap-4">
        <Card data-testid="request-next-action" className="min-w-0">
          <h2 className="text-base font-semibold">{copy.nextStep}</h2>
          <p className="text-fg-muted mt-1 break-words text-sm">{nextDescription}</p>
          {request.status === 'DRAFT' ? (
            <a href="#request-correction" className={`${actionClass} mt-4`}>
              {canEdit || canSubmit ? copy.correctionAction : copy.draftReadOnlyAction}
            </a>
          ) : waiting ? (
            <a href="#request-documents" className={`${actionClass} mt-4`}>
              {copy.documentAction}
            </a>
          ) : caseLookupPending ? null : approved && canOpenCase && existingCase ? (
            <Link
              to="/cases/$caseId"
              params={{ caseId: existingCase.id }}
              className={`${actionClass} mt-4`}
            >
              {copy.viewCaseAction}
            </Link>
          ) : approved && canOpenCase ? (
            <Link
              to="/cases/new"
              search={{ requestId: request.id }}
              className={`${actionClass} mt-4`}
            >
              {copy.caseAction}
            </Link>
          ) : approved ? (
            <a href="#request-authorization" className={`${actionClass} mt-4`}>
              {copy.authorizationAction}
            </a>
          ) : null}
          {request.status === 'DRAFT' || (approved && canOpenCase) ? (
            <div className="mt-3 flex flex-wrap gap-x-4 gap-y-2 text-sm">
              {request.status === 'DRAFT' ? (
                <a
                  className="text-primary underline-offset-2 hover:underline"
                  href="#request-documents"
                >
                  {copy.documentAction}
                </a>
              ) : (
                <>
                  <a
                    className="text-primary underline-offset-2 hover:underline"
                    href="#request-authorization"
                  >
                    {copy.authorizationAction}
                  </a>
                  {existingCase && !linkedCase ? (
                    <Link
                      to="/cases/new"
                      search={{ requestId: request.id }}
                      className="text-primary underline-offset-2 hover:underline"
                    >
                      {copy.separateCaseAction}
                    </Link>
                  ) : null}
                </>
              )}
            </div>
          ) : null}
        </Card>
        <Card className="min-w-0">
          <dl className="grid grid-cols-[max-content_minmax(0,1fr)] [&>dd]:min-w-0 [&>dd]:break-words gap-x-6 gap-y-1 text-sm">
            <dt className="text-fg-muted">{t('provider.myRequests.waitingFor')}</dt>
            <dd className={waiting ? 'font-medium' : undefined}>
              {t(`provider.myRequests.waiting.${request.status}`)}
            </dd>
            <dt className="text-fg-muted">{copy.person}</dt>
            <dd>{request.personDisplayName}</dd>
            <dt className="text-fg-muted">{copy.service}</dt>
            <dd>
              <ul className="grid min-w-0 gap-1">
                {request.items.map((item) => (
                  <RequestedServiceLine key={item.id} item={item} />
                ))}
              </ul>
            </dd>
            <dt className="text-fg-muted">{t('requests.columns.serviceDate')}</dt>
            <dd>{formatDate(request.serviceDate)}</dd>
            {request.submittedAt ? (
              <>
                <dt className="text-fg-muted">{t('requests.columns.submittedAt')}</dt>
                <dd>{formatDateTime(request.submittedAt)}</dd>
              </>
            ) : null}
            {request.returnReasonCode ? (
              <>
                <dt className="text-fg-muted">{t('requests.reasonCode')}</dt>
                <dd>
                  <code className="font-mono text-xs">{request.returnReasonCode}</code>
                </dd>
              </>
            ) : null}
            {request.rejectReasonCode ? (
              <>
                <dt className="text-fg-muted">{t('requests.reasonCode')}</dt>
                <dd>
                  <code className="font-mono text-xs">{request.rejectReasonCode}</code>
                </dd>
              </>
            ) : null}
          </dl>
        </Card>
        {approved || closed ? (
          <section id="request-authorization" className="min-w-0 scroll-mt-24">
            <RequestAuthorization key={request.id} requestId={request.id} />
          </section>
        ) : null}
        {request.status === 'DRAFT' ? (
          <section id="request-correction" className="min-w-0 scroll-mt-24">
            <RequestCorrection
              key={`${request.id}:${editorEpoch}`}
              current={query.data}
              reload={async () => {
                const result = await query.refetch();
                if (!result.error) setEditorEpoch((value) => value + 1);
              }}
            />
          </section>
        ) : null}
        <Card id="request-documents" className="min-w-0 scroll-mt-24">
          <h2 className="text-base font-semibold">{t('provider.upload.title')}</h2>
          {waiting ? (
            <p className="text-fg-muted mb-3 mt-1 text-sm">{t('provider.upload.intro')}</p>
          ) : null}
          {closed ? (
            <p className="text-fg-muted mb-3 mt-1 text-sm">{t('documents.readOnly')}</p>
          ) : null}
          <DocumentsPanel
            aggregateType="SERVICE_REQUEST"
            aggregateId={request.id}
            requiredTypes={request.requiredDocumentTypes}
            additionalTypes={['SIGNED_PROVISION']}
            readOnly={closed}
          />
        </Card>
      </div>
    </>
  );
}
