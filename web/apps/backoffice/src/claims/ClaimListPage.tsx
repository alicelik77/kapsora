import type { Claim, ClaimStatus } from '@kapsora/api-client';
import { usePermission, useSession, useTenantId } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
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
import { useEffect, useState } from 'react';

import { directoryContextKey } from '../api';
import { problemOf } from '../problems';
import { useOrganizationName, usePersonName } from './names';
import { useClaims } from './queries';
import { claimTone } from './status';

export interface ClaimListSearch {
  status?: ClaimStatus;
  cursor?: string;
}

export const CLAIM_STATUSES: ClaimStatus[] = [
  'DRAFT',
  'SUBMITTED',
  'AUTO_ADJUDICATED',
  'PENDING_MEDICAL',
  'PENDING_FINANCIAL',
  'RETURNED',
  'APPROVED',
  'PARTIALLY_APPROVED',
  'REJECTED',
  'INVOICED',
  'BATCHED',
  'SETTLED',
  'CLOSED_UNPAID',
  'CANCELLED',
];
const PAGE_LIMIT = 50;

const COPY = {
  tr: {
    retry: 'Yeniden dene',
    previous: 'Önceki',
    first: 'İlk sayfa',
    next: 'Sonraki',
    pages: 'Hasar sayfaları',
    clear: 'Filtreyi temizle',
    filteredEmpty: 'Bu durumda hasar dosyası bulunamadı.',
    pageEmpty: 'Bu sayfada hasar dosyası bulunamadı.',
    shown: (count: number) => `Bu sayfada ${count} hasar dosyası gösteriliyor.`,
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    accessDenied: 'Hasarları görüntüleme yetkiniz yok.',
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    first: 'First page',
    next: 'Next',
    pages: 'Claim pages',
    clear: 'Clear filter',
    filteredEmpty: 'No claims match this status.',
    pageEmpty: 'No claims on this page.',
    shown: (count: number) => `${count} claims shown on this page.`,
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    accessDenied: 'You do not have permission to view claims.',
  },
};

function PersonCell({ personId }: { personId: string }) {
  const name = usePersonName(personId);
  return <>{name === undefined ? '…' : (name ?? '—')}</>;
}
/**
 * The claim's approved total as the server summed it. It is on the row only once every line of
 * the current version is decided; until then the claim has no total and the cell says so with
 * a dash rather than a zero that would read as a refusal.
 */
function approvedTotalOf(claim: Claim): string {
  return claim.approvedTotal && claim.currencyCode
    ? formatMoney(claim.approvedTotal, claim.currencyCode)
    : '—';
}

function ProviderCell({ organizationId }: { organizationId: string }) {
  const name = useOrganizationName(organizationId);
  return <>{name === undefined ? '…' : (name ?? '—')}</>;
}

/** The claims of the tenant, densest first: the reference, where it stands, whose, from whom. */
export function ClaimListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const tenantId = useTenantId();
  const readContext = useSession(directoryContextKey);
  const canReadClaims = usePermission('claim.read');
  const canReadMembers = usePermission('member.read');
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/claims' });
  const canReadOrganizations = usePermission('organization.read');
  const status = CLAIM_STATUSES.find((value) => value === search.status);
  const cursor =
    typeof search.cursor === 'string' &&
    search.cursor.length <= 8192 &&
    /^[A-Za-z0-9_.-]+$/.test(search.cursor)
      ? search.cursor
      : undefined;
  const baseScope = `${tenantId}:${readContext}`;
  const scope = `${baseScope}:${status ?? ''}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope: baseScope,
    byStatus: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byStatus[status ?? ''] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{ scope: string; rows: Claim[] } | null>(null);

  useEffect(() => {
    if (trail.scope !== baseScope && cursor)
      void navigate({ to: '/claims', search: status ? { status } : {}, replace: true });
  }, [baseScope, cursor, navigate, status, trail.scope]);

  const query = useClaims(
    {
      ...(status ? { status } : {}),
      ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
      limit: PAGE_LIMIT,
    },
    canReadClaims,
  );
  const readProblem = !canReadClaims
    ? {
        type: 'about:blank',
        code: 'PERMISSION_DENIED',
        status: 403,
        title: copy.accessDenied,
        traceId: '',
      }
    : query.isError
      ? problemOf(query.error)
      : null;
  const mayShowKnownRows =
    canReadClaims &&
    readProblem !== null &&
    (readProblem.status === 0 ||
      readProblem.status === 408 ||
      readProblem.status === 429 ||
      readProblem.status >= 500);
  const retained = mayShowKnownRows && lastGood?.scope === scope ? lastGood : null;
  // A refusal is authoritative even when React Query still has a successful old page.
  const rows = !canReadClaims
    ? []
    : query.isError
      ? mayShowKnownRows
        ? (query.data?.items ?? retained?.rows ?? [])
        : []
      : (query.data?.items ?? []);
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;

  return (
    <div className="grid gap-4">
      <PageHeader title={t('claims.title')} description={t('claims.intro')} />
      <div className="flex flex-wrap items-end gap-3">
        <label className="grid gap-1 text-sm">
          <span className="font-medium">{t('claims.filters.status')}</span>
          <Select
            data-tour="inpatient-claim-status-filter"
            name="status"
            value={status ?? ''}
            onChange={(e) =>
              void navigate({
                to: '/claims',
                search: e.target.value ? { status: e.target.value as ClaimStatus } : {},
              })
            }
            options={[
              { value: '', label: t('claims.filters.all') },
              ...CLAIM_STATUSES.map((s) => ({ value: s, label: t(`claims.status.${s}`) })),
            ]}
            className="w-full sm:w-64"
          />
        </label>
      </div>
      {canReadClaims && query.isPending && rows.length === 0 ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : null}
      {readProblem ? (
        <ProblemAlert
          problem={readProblem}
          actions={
            canReadClaims ? (
              <Button
                size="sm"
                variant="secondary"
                data-testid="claim-retry"
                onClick={() => void query.refetch()}
              >
                {copy.retry}
              </Button>
            ) : undefined
          }
        />
      ) : null}
      {query.isError && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="claim-retained-notice">
          {copy.retained}
        </p>
      ) : null}
      {canReadClaims && !query.isPending && !query.isError && rows.length === 0 ? (
        <div className="grid justify-items-start gap-2">
          <EmptyState
            title={
              effectiveCursor ? copy.pageEmpty : status ? copy.filteredEmpty : t('claims.empty')
            }
          />
          {status ? (
            <Button
              size="sm"
              variant="secondary"
              data-testid="claim-clear-filter"
              onClick={() => void navigate({ to: '/claims', search: {} })}
            >
              {copy.clear}
            </Button>
          ) : null}
        </div>
      ) : null}
      {!wide && rows.length > 0 ? (
        <ul className="grid gap-3" data-testid="claim-cards" data-tour="claim-results">
          {rows.map((row) => (
            <li
              key={row.id}
              data-status={row.status}
              className="bg-surface-raised border-line grid min-w-0 gap-2 rounded-lg border p-4"
            >
              <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
                <Link
                  data-tour={row.status === 'PENDING_MEDICAL' ? 'inpatient-medical-row' : undefined}
                  to="/claims/$claimId"
                  params={{ claimId: row.id }}
                  className="text-primary min-w-0 break-all font-mono font-medium underline underline-offset-4"
                >
                  {row.reference}
                </Link>
                <Badge tone={claimTone(row.status)}>{t(`claims.status.${row.status}`)}</Badge>
              </div>
              {canReadMembers ? (
                <p className="text-sm">
                  <PersonCell personId={row.personId} />
                </p>
              ) : null}
              {canReadOrganizations ? (
                <p className="text-sm">
                  <ProviderCell organizationId={row.providerOrganizationId} />
                </p>
              ) : null}
              <p className="text-fg-muted text-sm">
                {formatDate(row.serviceDateFrom)} – {formatDate(row.serviceDateTo)} ·{' '}
                {row.lines.length} {t('claims.columns.lines').toLowerCase()}
              </p>
              {row.approvedTotal ? (
                <p className="flex justify-between gap-3 text-sm">
                  <span className="text-fg-muted">{t('claims.columns.total')}</span>
                  <span className="font-mono tabular-nums" data-testid="claim-approved-total">
                    {approvedTotalOf(row)}
                  </span>
                </p>
              ) : null}
            </li>
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto" data-tour="claim-results">
          <Table data-testid="claim-table">
            <THead>
              <TR>
                <TH>{t('claims.columns.reference')}</TH>
                <TH>{t('claims.columns.status')}</TH>
                {canReadMembers ? <TH>{t('claims.columns.member')}</TH> : null}
                {canReadOrganizations ? <TH>{t('claims.columns.provider')}</TH> : null}
                <TH>{t('claims.columns.serviceDates')}</TH>
                <TH className="text-right">{t('claims.columns.lines')}</TH>
                <TH className="text-right">{t('claims.columns.total')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((row) => (
                <TR key={row.id} data-status={row.status}>
                  <TD>
                    <Link
                      data-tour={
                        row.status === 'PENDING_MEDICAL' ? 'inpatient-medical-row' : undefined
                      }
                      to="/claims/$claimId"
                      params={{ claimId: row.id }}
                      className="text-primary font-mono font-medium underline underline-offset-4"
                    >
                      {row.reference}
                    </Link>
                  </TD>
                  <TD>
                    <Badge tone={claimTone(row.status)}>{t(`claims.status.${row.status}`)}</Badge>
                  </TD>
                  {canReadMembers ? (
                    <TD>
                      <PersonCell personId={row.personId} />
                    </TD>
                  ) : null}
                  {canReadOrganizations ? (
                    <TD>
                      <ProviderCell organizationId={row.providerOrganizationId} />
                    </TD>
                  ) : null}
                  <TD>
                    {formatDate(row.serviceDateFrom)} – {formatDate(row.serviceDateTo)}
                  </TD>
                  <TD className="text-right font-mono">{row.lines.length}</TD>
                  <TD
                    className="text-right font-mono whitespace-nowrap tabular-nums"
                    data-testid="claim-approved-total"
                  >
                    {approvedTotalOf(row)}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      ) : null}
      {rows.length > 0 ? <p className="text-fg-muted text-sm">{copy.shown(rows.length)}</p> : null}
      {canReadClaims &&
      (!query.isError || mayShowKnownRows) &&
      (effectiveCursor || (query.isSuccess && query.data.nextCursor)) ? (
        <nav className="flex items-center justify-between gap-3" aria-label={copy.pages}>
          <Button
            size="sm"
            variant="secondary"
            data-testid="claim-previous"
            disabled={!effectiveCursor}
            onClick={() =>
              void navigate({
                to: '/claims',
                search: {
                  ...(status ? { status } : {}),
                  ...(previousCursor ? { cursor: previousCursor } : {}),
                },
              })
            }
          >
            {currentIndex < 0 && effectiveCursor ? copy.first : copy.previous}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            data-testid="claim-next"
            disabled={!query.isSuccess || !query.data.nextCursor}
            onClick={() => {
              const nextCursor = query.data?.nextCursor;
              if (!nextCursor || !query.data) return;
              setLastGood({ scope, rows: query.data.items });
              setTrail((current) => ({
                scope: baseScope,
                byStatus: {
                  ...(current.scope === baseScope ? current.byStatus : {}),
                  [status ?? '']: [
                    ...cursors.slice(0, currentIndex + 1),
                    ...(effectiveCursor && currentIndex < 0 ? [effectiveCursor] : []),
                    nextCursor,
                  ],
                },
              }));
              void navigate({
                to: '/claims',
                search: { ...(status ? { status } : {}), cursor: nextCursor },
              });
            }}
          >
            {copy.next}
          </Button>
        </nav>
      ) : null}
    </div>
  );
}
