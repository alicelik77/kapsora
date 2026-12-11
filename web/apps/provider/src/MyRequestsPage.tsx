import type { ServiceRequest, ServiceRequestStatus } from '@kapsora/api-client';
import { useSession, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  EmptyState,
  FormField,
  PageHeader,
  ProblemAlert,
  Select,
  ServiceLabel,
  Spinner,
  TBody,
  TD,
  TH,
  THead,
  TR,
  Table,
  useMinWidth,
  type BadgeTone,
} from '@kapsora/ui';
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useMemo, useState } from 'react';
import { useMyRequests, useProviderOrganizationId, useServiceName } from './queries';
import { problemOf } from './problems';
import { useOps } from './services';
import {
  RecordSearchFilters,
  activeRecordFilters,
  type RecordFilters,
} from './RecordSearchFilters';

const STATUSES: ServiceRequestStatus[] = [
  'DRAFT',
  'SUBMITTED',
  'ELIGIBILITY_FAILED',
  'PENDING_DOCUMENT',
  'PENDING_REVIEW',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'REJECTED',
  'CANCELLED',
  'EXPIRED',
  'CLOSED',
];
const PAGE_LIMIT = 50;

function tone(status: ServiceRequestStatus): BadgeTone {
  switch (status) {
    case 'PENDING_DOCUMENT':
      return 'warning';
    case 'APPROVED':
    case 'PARTIALLY_APPROVED':
      return 'success';
    case 'REJECTED':
    case 'ELIGIBILITY_FAILED':
      return 'danger';
    case 'PENDING_REVIEW':
      return 'info';
    default:
      return 'neutral';
  }
}

function PersonCell({ displayName }: { displayName: string | null | undefined }) {
  return <>{displayName === undefined ? '…' : (displayName ?? '—')}</>;
}

function ServiceCell({ request }: { request: ServiceRequest }) {
  const item = request.items[0];
  // The row carries the catalogue name; only a row without it asks the catalogue.
  const lookedUp = useServiceName(item?.serviceName ? null : item?.serviceDefinitionId);
  const name = item?.serviceName ?? lookedUp;
  return <ServiceLabel name={name} code={item?.serviceCode} pending={name === undefined} />;
}

function OpenRequest({ request }: { request: ServiceRequest }) {
  const { t } = useTranslation();
  return (
    <Link
      to="/requests/$requestId"
      params={{ requestId: request.id }}
      data-tour="request-open"
      className="text-primary inline-flex min-w-0 flex-wrap items-center gap-2 break-all text-sm font-medium underline-offset-2 hover:underline"
    >
      <span className="font-mono text-xs">{request.reference}</span>
      <span>{t('provider.myRequests.open')}</span>
    </Link>
  );
}

/** The server scopes each page to the signed-in provider and tenant. */
export function MyRequestsPage() {
  const { t } = useTranslation();
  const wide = useMinWidth(768);
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/requests' });
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const providerOrganizationId = useProviderOrganizationId();
  const ops = useOps();
  const status = search.status;
  const cursor = search.cursor;
  const createdDateFrom = search.createdDateFrom ?? '';
  const createdDateTo = search.createdDateTo ?? '';
  const creatorId = search.creatorId ?? '';
  const filters: RecordFilters = { createdDateFrom, createdDateTo, creatorId };
  const filterSearch = useMemo(
    () => ({
      ...(status ? { status } : {}),
      ...Object.fromEntries(
        Object.entries({ createdDateFrom, createdDateTo, creatorId }).filter(([, v]) => v),
      ),
    }),
    [createdDateFrom, createdDateTo, creatorId, status],
  );
  const scope = `${tenantId}:${actorId}:${providerOrganizationId ?? ''}:${JSON.stringify(filterSearch)}`;
  const [trail, setTrail] = useState<{ scope: string; cursors: string[] }>({ scope, cursors: [] });
  const cursors = trail.scope === scope ? trail.cursors : [];
  const effectiveCursor = trail.scope === scope ? cursor : undefined;
  useEffect(() => {
    if (trail.scope !== scope && cursor)
      void navigate({ to: '/requests', search: filterSearch, replace: true });
  }, [cursor, filterSearch, navigate, scope, trail.scope]);
  const query = useMyRequests({
    limit: PAGE_LIMIT,
    ...(status ? { status } : {}),
    ...activeRecordFilters(filters),
    ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
  });
  const rows = query.data?.items ?? [];
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;

  return (
    <div className="grid gap-4">
      <PageHeader
        title={t('provider.myRequests.title')}
        description={t('provider.myRequests.intro')}
      />
      <FormField label={t('provider.myRequests.statusFilter')}>
        <Select
          name="status"
          data-tour="request-status-filter"
          value={status ?? ''}
          onChange={(event) => {
            const next = event.target.value as ServiceRequestStatus | '';
            setTrail({
              scope: `${tenantId}:${actorId}:${providerOrganizationId ?? ''}:${JSON.stringify({ ...filterSearch, status: next || undefined })}`,
              cursors: [],
            });
            void navigate({
              to: '/requests',
              search: { ...activeRecordFilters(filters), ...(next ? { status: next } : {}) },
            });
          }}
          options={STATUSES.map((value) => ({
            value,
            label: t(`provider.myRequests.waiting.${value}`),
          }))}
          placeholder={t('provider.myRequests.allStatuses')}
          className="w-full sm:w-64"
        />
      </FormField>
      <RecordSearchFilters
        key={`${tenantId}:${actorId}:${providerOrganizationId ?? ''}`}
        value={filters}
        scope={`${tenantId}:${actorId}:${providerOrganizationId ?? ''}`}
        kind="requests"
        load={(q, pageCursor) =>
          ops.requests.listCreators(tenantId, {
            q,
            ...(pageCursor ? { cursor: pageCursor } : {}),
            limit: 50,
          })
        }
        onChange={(next) => {
          setTrail({ scope: '', cursors: [] });
          void navigate({
            to: '/requests',
            search: { ...(status ? { status } : {}), ...activeRecordFilters(next) },
          });
        }}
      />
      {query.isPending ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : query.isError ? (
        <ProblemAlert
          page
          problem={problemOf(query.error)}
          actions={
            <Button size="sm" variant="secondary" onClick={() => void query.refetch()}>
              {t('common.retry')}
            </Button>
          }
        />
      ) : rows.length === 0 ? (
        <EmptyState
          title={status ? t('provider.myRequests.filteredEmpty') : t('provider.myRequests.empty')}
        />
      ) : wide ? (
        <Table data-testid="my-requests-table">
          <THead>
            <TR>
              <TH>{t('requests.columns.reference')}</TH>
              <TH>{t('requests.columns.status')}</TH>
              <TH>{t('requests.columns.person')}</TH>
              <TH>{t('provider.newRequest.service')}</TH>
              <TH>{t('requests.columns.serviceDate')}</TH>
            </TR>
          </THead>
          <TBody>
            {rows.map((request) => (
              <TR key={request.id} data-status={request.status}>
                <TD>
                  <OpenRequest request={request} />
                </TD>
                <TD>
                  <Badge tone={tone(request.status)}>
                    {t(`provider.myRequests.waiting.${request.status}`)}
                  </Badge>
                </TD>
                <TD>
                  <PersonCell displayName={request.personDisplayName} />
                </TD>
                <TD>
                  <ServiceCell request={request} />
                </TD>
                <TD>{formatDate(request.serviceDate)}</TD>
              </TR>
            ))}
          </TBody>
        </Table>
      ) : (
        <ul className="grid gap-3" data-testid="my-requests-cards">
          {rows.map((request) => (
            <li
              key={request.id}
              data-status={request.status}
              className="bg-surface-raised border-line grid min-w-0 gap-2 rounded-lg border p-4"
            >
              <div className="flex flex-wrap items-start justify-between gap-2">
                <OpenRequest request={request} />
                <Badge tone={tone(request.status)}>
                  {t(`provider.myRequests.waiting.${request.status}`)}
                </Badge>
              </div>
              <p className="min-w-0 break-words text-sm font-medium">
                <PersonCell displayName={request.personDisplayName} />
              </p>
              <p className="text-fg-muted min-w-0 break-words text-sm">
                <ServiceCell request={request} /> · {formatDate(request.serviceDate)}
              </p>
            </li>
          ))}
        </ul>
      )}
      {effectiveCursor || (query.isSuccess && query.data.nextCursor) ? (
        <nav
          className="flex items-center justify-between gap-3"
          aria-label={t('provider.myRequests.pages')}
        >
          <Button
            size="sm"
            variant="secondary"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/requests',
                search: {
                  ...filterSearch,
                  ...(previousCursor ? { cursor: previousCursor } : {}),
                },
              })
            }
          >
            {t('provider.myRequests.previous')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={!query.isSuccess || !query.data.nextCursor}
            onClick={() => {
              const nextCursor = query.data?.nextCursor;
              if (!nextCursor) return;
              setTrail({
                scope,
                cursors: [
                  ...cursors.slice(0, currentIndex + 1),
                  ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                  nextCursor,
                ],
              });
              void navigate({
                to: '/requests',
                search: { ...filterSearch, cursor: nextCursor },
              });
            }}
          >
            {t('provider.myRequests.next')}
          </Button>
        </nav>
      ) : null}
    </div>
  );
}
