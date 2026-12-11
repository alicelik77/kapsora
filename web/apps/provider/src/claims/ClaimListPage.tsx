import type { Claim, ClaimStatus } from '@kapsora/api-client';
import { useSession, useTenantId } from '@kapsora/auth';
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

import { usePersonName } from '../health/queries';
import { canOpen } from '../access';
import { claimTone } from '../health/words';
import { problemOf } from '../problems';
import { useProviderOrganizationId } from '../queries';
import { useClaims } from './queries';

const STATUSES: ClaimStatus[] = [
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
    next: 'Sonraki',
    pages: 'Hasar sayfaları',
    clear: 'Filtreyi temizle',
    filteredEmpty: 'Bu durumda hasar dosyası bulunamadı.',
    pageEmpty: 'Bu sayfada hasar dosyası bulunamadı.',
    shown: (n: number) => `Bu sayfada ${n} hasar dosyası gösteriliyor.`,
    retained: 'Son yüklenen sayfa gösteriliyor. Açılmak istenen sayfa yüklenemedi.',
    open: 'Hasar dosyasını aç',
    detail: 'Durumu ve kullanılabilir işlemleri görmek için hasar dosyasını açın.',
    returned: 'İade gerekçesini ve düzeltme yolunu görmek için hasar dosyasını açın.',
    decided: 'Kararı ve fatura hazırlığını görmek için hasar dosyasını açın.',
    rejected: 'Ret kararını ve gerekçesini görmek için hasar dosyasını açın.',
  },
  en: {
    retry: 'Retry',
    previous: 'Previous',
    next: 'Next',
    pages: 'Claim pages',
    clear: 'Clear filter',
    filteredEmpty: 'No claims match this status.',
    pageEmpty: 'No claims on this page.',
    shown: (n: number) => `${n} claims shown on this page.`,
    retained: 'Showing the last loaded page. The requested page could not be loaded.',
    open: 'Open claim',
    detail: 'Open the claim to see its status and available actions.',
    returned: 'Open the claim to see the return reason and correction path.',
    decided: 'Open the claim to see the decision and invoice readiness.',
    rejected: 'Open the claim to see the rejection decision and reason.',
  },
};

function NameCell({ personId }: { personId: string }) {
  const name = usePersonName(personId);
  return <>{name === undefined ? '…' : (name ?? '—')}</>;
}

/**
 * The claim's approved total as the server summed it, present once every line of the current
 * version is decided. An undecided claim has no total: a dash, never a zero.
 */
function approvedTotalOf(claim: Claim): string {
  return claim.approvedTotal && claim.currencyCode
    ? formatMoney(claim.approvedTotal, claim.currencyCode)
    : '—';
}

function ClaimLink({
  claim,
  label,
  showLabel = false,
}: {
  claim: Claim;
  label: string;
  showLabel?: boolean;
}) {
  return (
    <Link
      to="/claims/$claimId"
      params={{ claimId: claim.id }}
      aria-label={`${claim.reference} ${label}`}
      className="text-primary inline-flex min-w-0 flex-wrap items-baseline gap-2 break-all text-sm font-medium underline-offset-4 hover:underline"
    >
      <span className="font-mono">{claim.reference}</span>
      {showLabel ? <span>{label}</span> : null}
    </Link>
  );
}

/** The billing desk's list: the reference, where each claim stands, and what it covers. */
export function ClaimListPage() {
  const { t, i18n } = useTranslation();
  const copy = i18n.language.startsWith('tr') ? COPY.tr : COPY.en;
  const wide = useMinWidth(768);
  const canCreate = useSession((s) => canOpen('claimNew', s.activeTenant?.permissions ?? []));
  const canReadMember = useSession(
    (s) => s.activeTenant?.permissions.includes('member.read') ?? false,
  );
  const tenantId = useTenantId();
  const actorId = useSession((s) => s.session?.actorId ?? '');
  const providerId = useProviderOrganizationId();
  const navigate = useNavigate();
  const search = useSearch({ from: '/app/claims' });
  const status = STATUSES.find((value) => value === search.status);
  const cursor =
    typeof search.cursor === 'string' &&
    search.cursor.length <= 8192 &&
    /^[A-Za-z0-9_.-]+$/.test(search.cursor)
      ? search.cursor
      : undefined;
  const baseScope = `${tenantId}:${actorId}:${providerId ?? ''}`;
  const scope = `${baseScope}:${status ?? ''}`;
  const [trail, setTrail] = useState<{ scope: string; byStatus: Record<string, string[]> }>({
    scope: baseScope,
    byStatus: {},
  });
  const cursors = trail.scope === baseScope ? (trail.byStatus[status ?? ''] ?? []) : [];
  const effectiveCursor = trail.scope === baseScope ? cursor : undefined;
  const [lastGood, setLastGood] = useState<{
    scope: string;
    rows: Claim[];
  } | null>(null);

  useEffect(() => {
    if (trail.scope !== baseScope && cursor) {
      void navigate({ to: '/claims', search: status ? { status } : {}, replace: true });
    }
  }, [baseScope, cursor, navigate, status, trail.scope]);

  const query = useClaims({
    limit: PAGE_LIMIT,
    ...(status ? { status } : {}),
    ...(effectiveCursor ? { cursor: effectiveCursor } : {}),
  });
  const retained = query.isError && !query.data && lastGood?.scope === scope ? lastGood : null;
  const rows = query.data?.items ?? retained?.rows ?? [];
  const currentIndex = effectiveCursor ? cursors.indexOf(effectiveCursor) : -1;
  const previousCursor = currentIndex > 0 ? cursors[currentIndex - 1] : undefined;
  const nextStep = (claim: Claim) => {
    if (claim.status === 'RETURNED') return copy.returned;
    if (claim.status === 'REJECTED') return copy.rejected;
    if (['APPROVED', 'PARTIALLY_APPROVED'].includes(claim.status)) return copy.decided;
    return copy.detail;
  };

  return (
    <div className="grid gap-4">
      <PageHeader
        title={t('claims.title')}
        description={t('claims.intro')}
        actions={
          canCreate ? (
            <Link to="/claims/new">
              <Button size="sm">{t('claims.new')}</Button>
            </Link>
          ) : undefined
        }
      />
      <div>
        <label className="grid justify-items-start gap-1 text-sm">
          <span className="font-medium">{t('claims.filters.status')}</span>
          <Select
            name="status"
            value={status ?? ''}
            onChange={(e) => {
              const next = e.target.value as ClaimStatus | '';
              void navigate({ to: '/claims', search: next ? { status: next } : {} });
            }}
            options={[
              { value: '', label: t('claims.filters.all') },
              ...STATUSES.map((s) => ({ value: s, label: t(`claims.status.${s}`) })),
            ]}
            className="w-full sm:w-64"
          />
        </label>
      </div>
      {query.isPending ? (
        <div className="text-fg-muted flex items-center gap-2 p-6 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : null}
      {query.isError ? (
        <ProblemAlert
          problem={problemOf(query.error)}
          actions={
            <Button
              size="sm"
              variant="secondary"
              data-testid="claim-retry"
              onClick={() => void query.refetch()}
            >
              {copy.retry}
            </Button>
          }
        />
      ) : null}
      {retained && rows.length > 0 ? (
        <p className="text-fg-muted text-sm" data-testid="claim-retained-notice">
          {copy.retained}
        </p>
      ) : null}
      {!query.isPending && rows.length === 0 ? (
        query.isError ? null : (
          <div className="grid justify-items-start gap-2">
            <EmptyState
              title={
                status ? copy.filteredEmpty : effectiveCursor ? copy.pageEmpty : t('claims.empty')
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
        )
      ) : !wide && rows.length > 0 ? (
        <ul className="grid gap-3" data-testid="claim-cards">
          {rows.map((claim) => (
            <li
              key={claim.id}
              data-status={claim.status}
              className="bg-surface-raised border-line grid min-w-0 gap-2 rounded-lg border p-4"
            >
              <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
                <ClaimLink claim={claim} label={copy.open} showLabel />
                <Badge tone={claimTone(claim.status)}>{t(`claims.status.${claim.status}`)}</Badge>
              </div>
              {canReadMember ? (
                <p className="min-w-0 break-words text-sm font-medium">
                  <NameCell personId={claim.personId} />
                </p>
              ) : null}
              <p className="text-fg-muted min-w-0 break-words text-sm">
                {formatDate(claim.serviceDateFrom)} – {formatDate(claim.serviceDateTo)} ·{' '}
                {claim.lines.length} {t('claims.columns.lines').toLowerCase()} · v
                {claim.currentVersionNo}
              </p>
              {claim.approvedTotal ? (
                <p className="flex justify-between gap-3 text-sm">
                  <span className="text-fg-muted">{t('claims.columns.total')}</span>
                  <span className="font-mono tabular-nums" data-testid="claim-approved-total">
                    {approvedTotalOf(claim)}
                  </span>
                </p>
              ) : null}
              <p className="text-fg-muted min-w-0 break-words text-sm">{nextStep(claim)}</p>
            </li>
          ))}
        </ul>
      ) : rows.length > 0 ? (
        <div className="relative overflow-x-auto">
          <Table data-testid="claim-table">
            <THead>
              <TR>
                <TH>{t('claims.columns.reference')}</TH>
                <TH>{t('claims.columns.status')}</TH>
                {canReadMember ? <TH>{t('claims.columns.member')}</TH> : null}
                <TH>{t('claims.columns.serviceDates')}</TH>
                <TH className="text-right">{t('claims.columns.lines')}</TH>
                <TH className="text-right">{t('claims.columns.version')}</TH>
                <TH className="text-right">{t('claims.columns.total')}</TH>
              </TR>
            </THead>
            <TBody>
              {rows.map((row) => (
                <TR key={row.id} data-status={row.status}>
                  <TD>
                    <ClaimLink claim={row} label={copy.open} />
                  </TD>
                  <TD>
                    <Badge tone={claimTone(row.status)}>{t(`claims.status.${row.status}`)}</Badge>
                  </TD>
                  {canReadMember ? (
                    <TD>
                      <NameCell personId={row.personId} />
                    </TD>
                  ) : null}
                  <TD>
                    {formatDate(row.serviceDateFrom)} – {formatDate(row.serviceDateTo)}
                  </TD>
                  <TD className="text-right font-mono">{row.lines.length}</TD>
                  <TD className="text-right font-mono">v{row.currentVersionNo}</TD>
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
      {effectiveCursor || (query.isSuccess && query.data.nextCursor) ? (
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
            {copy.previous}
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
