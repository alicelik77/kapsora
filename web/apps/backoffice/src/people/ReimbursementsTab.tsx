import { usePermission } from '@kapsora/auth';
import { formatDate, formatMoney, useTranslation } from '@kapsora/i18n';
import { Badge, ProblemAlert, Spinner, TBody, TD, TH, THead, TR, Table } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';

import { useReimbursements } from '../billing/queries';
import { reimbursementTone } from '../billing/status';
import { problemOf } from '../problems';

/**
 * Geri ödemeler: the person's reimbursement requests, as they are — what each was for and where.
 * The list endpoint requires `claim.financial.review`; the page shows this tab only with it, and
 * the read is gated on the same grant so a stale tab never asks for a refusal.
 */
export function ReimbursementsTab({ personId }: { personId: string }) {
  const { t } = useTranslation();
  const canRead = usePermission('claim.financial.review');
  const rows = useReimbursements({ personId }, canRead);
  const items = rows.data?.items ?? [];
  // The names come with each record; a column no row carries does not exist.
  const showService = items.some((r) => r.serviceName);
  const showProvider = items.some((r) => r.providerName);

  if (!canRead) return null;
  return (
    <div className="grid min-w-0 gap-4" data-testid="reimbursements-tab">
      <p className="text-fg-muted text-sm">{t('billing.office.reimbursementsIntro')}</p>
      {rows.isPending ? (
        <div className="text-fg-muted flex items-center gap-2 text-sm" aria-busy="true">
          <Spinner /> {t('common.loading')}
        </div>
      ) : rows.isError ? (
        <ProblemAlert problem={problemOf(rows.error)} />
      ) : items.length === 0 ? (
        <p className="text-fg-muted text-sm">{t('billing.office.reimbursementsEmpty')}</p>
      ) : (
        <div className="relative overflow-x-auto">
          <Table>
            <THead>
              <TR>
                <TH>{t('billing.office.reference')}</TH>
                <TH>{t('billing.office.serviceDate')}</TH>
                {showService ? <TH>{t('billing.member.service')}</TH> : null}
                {showProvider ? <TH>{t('billing.member.provider')}</TH> : null}
                <TH>{t('billing.office.status')}</TH>
                <TH className="text-right">{t('billing.office.requested')}</TH>
                <TH className="text-right">{t('billing.office.approved')}</TH>
              </TR>
            </THead>
            <TBody>
              {items.map((r) => (
                <TR key={r.id}>
                  <TD>
                    <Link
                      to="/billing/reimbursements/$reimbursementId"
                      params={{ reimbursementId: r.id }}
                      className="text-primary font-mono text-xs underline-offset-4 hover:underline"
                    >
                      {r.reference}
                    </Link>
                  </TD>
                  <TD className="whitespace-nowrap">{formatDate(r.serviceDate)}</TD>
                  {showService ? <TD>{r.serviceName ?? '—'}</TD> : null}
                  {showProvider ? <TD>{r.providerName ?? '—'}</TD> : null}
                  <TD>
                    <Badge tone={reimbursementTone(r.status)}>
                      {t(`billing.reimbursementStatus.${r.status}`)}
                    </Badge>
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {formatMoney(r.requestedAmount, r.currencyCode)}
                  </TD>
                  <TD className="text-right font-mono tabular-nums">
                    {r.approvedAmount ? formatMoney(r.approvedAmount, r.currencyCode) : '—'}
                  </TD>
                </TR>
              ))}
            </TBody>
          </Table>
        </div>
      )}
    </div>
  );
}
