import type {
  ServiceRequest,
  ServiceRequestChannel,
  ServiceRequestStatus,
} from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, useTranslation } from '@kapsora/i18n';
import {
  Badge,
  Button,
  EmptyState,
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
import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { useState } from 'react';

import { problemOf } from '../problems';
import { useRequests } from './queries';
import { useOps, directoryContextKey } from '../api';
import {
  RecordSearchFilters,
  activeRecordFilters,
  type RecordFilters,
} from '../RecordSearchFilters';
import { requestReviewCopy } from './reviewCopy';
import { requestTone } from './status';

export interface RequestListSearch {
  status?: ServiceRequestStatus;
  channel?: ServiceRequestChannel;
  cursor?: string;
  createdDateFrom?: string;
  createdDateTo?: string;
  creatorId?: string;
}

const PAGE_SIZE = 50;
export const REQUEST_STATUSES: ServiceRequestStatus[] = [
  'DRAFT',
  'PENDING_DOCUMENT',
  'PENDING_REVIEW',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'ELIGIBILITY_FAILED',
  'REJECTED',
  'CANCELLED',
  'EXPIRED',
  'CLOSED',
];
export const REQUEST_CHANNELS: ServiceRequestChannel[] = [
  'BACKOFFICE',
  'PROVIDER_PORTAL',
  'MEMBER_PORTAL',
  'API',
  'BATCH_IMPORT',
  'CALL_CENTER',
];

/**
 * The two name cells. Both read the name the wire now carries (WP-I5-05 section 2.6)
 * rather than resolving it per row: fifty rows used to be fifty extra reads, and a list
 * that named nobody until they all came back.
 *
 * The cell semantics are unchanged, and are still worth keeping: a name that has not
 * arrived is '…' and one the caller may not see is '—'. On this screen the first no longer
 * happens, because the name arrives with the row.
 */
function NameCell({ displayName }: { displayName: string | null | undefined }) {
  return <>{displayName === undefined ? '…' : (displayName ?? '—')}</>;
}

function ProviderCell({
  organizationId,
  displayName,
}: {
  organizationId: string | null | undefined;
  displayName: string | null | undefined;
}) {
  const { t } = useTranslation();
  if (!organizationId) return <span className="text-fg-muted">{t('common.none')}</span>;
  return <>{displayName === undefined ? '…' : (displayName ?? '—')}</>;
}

/** Requests, as a list an operator filters down to what needs them today. */
export function RequestListPage() {
  const { t, i18n } = useTranslation();
  const copy = requestReviewCopy(i18n.resolvedLanguage ?? i18n.language);
  const wide = useMinWidth(768);
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/requests' });
  const canCreate = usePermission('service_request.create');
  const [trail, setTrail] = useState<string[]>([]);
  const tenantId = useTenantId();
  const context = useSession(directoryContextKey);
  const ops = useOps();
  const filters: RecordFilters = {
    createdDateFrom: search.createdDateFrom ?? '',
    createdDateTo: search.createdDateTo ?? '',
    creatorId: search.creatorId ?? '',
  };

  const query = useRequests({
    ...(search.status ? { status: search.status } : {}),
    ...(search.channel ? { channel: search.channel } : {}),
    ...(search.cursor ? { cursor: search.cursor } : {}),
    ...activeRecordFilters(filters),
    limit: PAGE_SIZE,
  });

  function setFilter(next: { [K in keyof RequestListSearch]?: RequestListSearch[K] | undefined }) {
    setTrail([]);
    const merged = { ...search, ...next };
    const { cursor: _cursor, ...rest } = merged;
    void navigate({
      to: '/requests',
      search: Object.fromEntries(Object.entries(rest).filter(([, v]) => v)) as RequestListSearch,
    });
  }

  function goNext() {
    const next = query.data?.nextCursor;
    if (!next) return;
    setTrail((previous) => [...previous, search.cursor ?? '']);
    void navigate({ to: '/requests', search: { ...search, cursor: next } });
  }

  function goPrevious() {
    const previous = trail[trail.length - 1];
    setTrail((rest) => rest.slice(0, -1));
    const { cursor: _cursor, ...others } = search;
    void navigate({
      to: '/requests',
      search: previous ? { ...others, cursor: previous } : others,
    });
  }

  const rows: ServiceRequest[] = query.isPlaceholderData ? [] : (query.data?.items ?? []);

  return (
    <>
      <PageHeader
        title={t('requests.title')}
        description={t('requests.intro')}
        actions={
          canCreate ? (
            <Link
              to="/requests/new"
              className="bg-primary text-primary-fg hover:bg-primary-strong inline-flex h-10 items-center rounded-md px-4 text-sm font-medium"
            >
              {t('requests.new')}
            </Link>
          ) : null
        }
      />

      <fieldset
        className="mb-4 flex flex-wrap items-center gap-2"
        data-testid="request-status-presets"
      >
        <legend className="mb-2 text-sm font-medium">{copy.presets}</legend>
        {(
          [
            ['', copy.all],
            ['PENDING_REVIEW', copy.review],
            ['PENDING_DOCUMENT', copy.documents],
            ['DRAFT', copy.draft],
          ] as const
        ).map(([status, label]) => (
          <Button
            key={status}
            data-status={status || 'all'}
            type="button"
            size="sm"
            variant={(search.status ?? '') === status ? 'primary' : 'secondary'}
            aria-pressed={(search.status ?? '') === status}
            onClick={() => setFilter({ status: status || undefined })}
          >
            {label}
          </Button>
        ))}
      </fieldset>

      <form
        className="mb-4 flex flex-wrap items-end gap-2"
        role="search"
        onSubmit={(e) => e.preventDefault()}
      >
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('requests.filters.status')}</span>
          <Select
            name="status"
            value={search.status ?? ''}
            onChange={(e) =>
              setFilter({
                status: (e.target.value || undefined) as ServiceRequestStatus | undefined,
              })
            }
            placeholder={t('requests.filters.all')}
            options={REQUEST_STATUSES.map((s) => ({ value: s, label: t(`requests.status.${s}`) }))}
            className="w-52"
          />
        </label>
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('requests.filters.channel')}</span>
          <Select
            name="channel"
            value={search.channel ?? ''}
            onChange={(e) =>
              setFilter({
                channel: (e.target.value || undefined) as ServiceRequestChannel | undefined,
              })
            }
            placeholder={t('requests.filters.all')}
            options={REQUEST_CHANNELS.map((c) => ({ value: c, label: t(`requests.channel.${c}`) }))}
            className="w-52"
          />
        </label>
        <RecordSearchFilters
          key={`${tenantId}:${context}`}
          value={filters}
          scope={`${tenantId}:${context}`}
          kind="requests"
          load={(q, cursor) =>
            ops.requests.listCreators(tenantId, { q, ...(cursor ? { cursor } : {}), limit: 50 })
          }
          onChange={(next) => setFilter(next)}
        />
        {search.status ||
        search.channel ||
        search.createdDateFrom ||
        search.createdDateTo ||
        search.creatorId ? (
          <Button
            variant="ghost"
            onClick={() =>
              setFilter({
                status: undefined,
                channel: undefined,
                createdDateFrom: undefined,
                createdDateTo: undefined,
                creatorId: undefined,
              })
            }
          >
            {t('common.clear')}
          </Button>
        ) : null}
      </form>

      <ProblemAlert
        page
        problem={query.error ? problemOf(query.error) : null}
        className="mb-4"
        actions={
          <Button size="sm" variant="secondary" onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />

      {query.isPending || query.isPlaceholderData ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : query.isError ? null : rows.length === 0 ? (
        <EmptyState title={t('requests.empty')} />
      ) : (
        <>
          {wide ? (
            <Table aria-busy={query.isFetching || undefined} data-testid="request-table">
              <THead>
                <TR>
                  <TH>{t('requests.columns.reference')}</TH>
                  <TH>{t('requests.columns.status')}</TH>
                  <TH>{t('requests.columns.person')}</TH>
                  <TH>{t('requests.columns.serviceDate')}</TH>
                </TR>
              </THead>
              <TBody>
                {rows.map((request) => (
                  <TR key={request.id}>
                    <TD>
                      <Link
                        to="/requests/$requestId"
                        params={{ requestId: request.id }}
                        className="font-mono text-xs font-medium underline-offset-2 hover:underline"
                      >
                        {request.reference}
                      </Link>
                      <div className="text-fg-muted mt-1 text-xs">
                        {t(`requests.type.${request.requestType}`)} ·{' '}
                        {t(`requests.channel.${request.channel}`)}
                      </div>
                    </TD>
                    <TD>
                      <Badge tone={requestTone(request.status)}>
                        {t(`requests.status.${request.status}`)}
                      </Badge>
                    </TD>
                    <TD>
                      <NameCell displayName={request.personDisplayName} />
                      <div className="text-fg-muted mt-1 text-xs">
                        <ProviderCell
                          organizationId={request.providerOrganizationId}
                          displayName={request.providerDisplayName}
                        />
                      </div>
                    </TD>
                    <TD>{formatDate(request.serviceDate)}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          ) : (
            <ul
              className="grid gap-3"
              data-testid="request-cards"
              aria-busy={query.isFetching || undefined}
            >
              {rows.map((request) => (
                <li
                  key={request.id}
                  className="bg-surface-raised border-line min-w-0 rounded-lg border p-4 text-sm"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <span className="min-w-0 break-all font-mono text-xs font-semibold">
                      {request.reference}
                    </span>
                    <Badge tone={requestTone(request.status)}>
                      {t(`requests.status.${request.status}`)}
                    </Badge>
                  </div>
                  <p className="mt-2 break-words font-medium">
                    <NameCell displayName={request.personDisplayName} />
                  </p>
                  <p className="text-fg-muted mt-1 break-words text-xs">
                    <ProviderCell
                      organizationId={request.providerOrganizationId}
                      displayName={request.providerDisplayName}
                    />
                  </p>
                  <p className="text-fg-muted mt-2 break-words text-xs">
                    {t(`requests.type.${request.requestType}`)} ·{' '}
                    {t(`requests.channel.${request.channel}`)} · {formatDate(request.serviceDate)}
                  </p>
                  <Link
                    to="/requests/$requestId"
                    params={{ requestId: request.id }}
                    data-testid="request-open"
                    className="text-primary mt-3 inline-flex min-h-10 items-center font-medium underline-offset-2 hover:underline"
                  >
                    {copy.open}
                  </Link>
                </li>
              ))}
            </ul>
          )}
          <nav className="mt-3 flex items-center justify-between text-sm" aria-label="Sayfalama">
            <span className="text-fg-muted">
              {t('organizations.page', { n: trail.length + 1 })}
            </span>
            <div className="flex gap-2">
              <Button
                variant="secondary"
                size="sm"
                onClick={goPrevious}
                disabled={trail.length === 0}
              >
                {t('organizations.prevPage')}
              </Button>
              <Button
                variant="secondary"
                size="sm"
                onClick={goNext}
                disabled={!query.data?.nextCursor}
              >
                {t('organizations.nextPage')}
              </Button>
            </div>
          </nav>
        </>
      )}
    </>
  );
}
