import { formatDate, useTranslation } from '@kapsora/i18n';
import { Badge, Button, Card, HelpHint, ProblemAlert } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';

import { Loading } from '../lodging/Loading';
import { money } from '../lodging/words';
import { problemOf } from '../problems';
import { useMyReimbursements } from './queries';
import { reimbursementTone } from './words';

/** A link that reads as the page's one action; the classes are the primary button's. */
const BUTTON_LINK =
  'bg-primary text-primary-fg hover:bg-primary-hover inline-flex items-center justify-center rounded-md px-4 py-2 text-sm font-medium';

/** Geri ödemelerim: every request, newest first, with what was asked and what was agreed. */
export function ReimbursementsPage() {
  const { t } = useTranslation();
  const rows = useMyReimbursements();
  const seen = new Set<string>();
  const items =
    rows.data?.pages.flatMap((page) =>
      page.items.filter((item) => {
        if (seen.has(item.id)) return false;
        seen.add(item.id);
        return true;
      }),
    ) ?? [];

  return (
    <div className="grid gap-4 p-4">
      <Link to="/" className="text-primary text-sm underline-offset-4 hover:underline">
        ← {t('billing.member.back')}
      </Link>
      <div className="flex items-center gap-1.5">
        <h1 className="text-xl font-semibold">{t('billing.member.title')}</h1>
        <HelpHint term="geriOdeme" />
      </div>
      <p className="text-fg-muted text-sm">{t('billing.member.intro')}</p>
      <Link
        to="/reimbursements/new"
        className={`${BUTTON_LINK} justify-self-start`}
        data-testid="new-reimbursement"
        data-tour="new-reimbursement"
      >
        {t('billing.member.new')}
      </Link>
      {rows.isPending ? (
        <Loading />
      ) : rows.isError && !rows.data ? (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(rows.error)} />
          <Button variant="secondary" onClick={() => void rows.refetch()}>
            {t('billing.member.retryList')}
          </Button>
        </div>
      ) : items.length === 0 ? (
        <Card>
          <p className="text-sm">{t('billing.member.empty')}</p>
        </Card>
      ) : (
        <ul className="grid gap-2 md:grid-cols-2" data-testid="reimbursement-list">
          {items.map((r) => (
            <li key={r.id}>
              <Link
                to="/reimbursements/$reimbursementId"
                params={{ reimbursementId: r.id }}
                className="bg-surface-raised border-line block h-full rounded-lg border p-3 focus-visible:outline-2"
                data-testid="reimbursement-row"
              >
                <span className="flex flex-wrap items-baseline justify-between gap-2">
                  <span className="font-mono text-xs">{r.reference}</span>
                  <Badge tone={reimbursementTone(r.status)}>
                    {t(`billing.reimbursementStatus.${r.status}`)}
                  </Badge>
                </span>
                {r.serviceName ? (
                  <span className="mt-1 block text-sm font-medium">{r.serviceName}</span>
                ) : null}
                <span className="text-fg-muted mt-1 block text-sm">
                  {formatDate(r.serviceDate)}
                  {r.providerName ? ` · ${r.providerName}` : ''}
                </span>
                <span className="mt-1 grid gap-0.5 text-sm">
                  <span className="flex flex-wrap justify-between gap-x-3">
                    <span>{t('billing.member.requested')}</span>
                    <span className="font-mono tabular-nums">
                      {money(r.requestedAmount, r.currencyCode)}
                    </span>
                  </span>
                  {r.approvedAmount != null ? (
                    <span className="flex flex-wrap justify-between gap-x-3">
                      <span>{t('billing.member.approved')}</span>
                      <span className="font-mono tabular-nums">
                        {money(r.approvedAmount, r.currencyCode)}
                      </span>
                    </span>
                  ) : null}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {rows.isFetchNextPageError ? (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(rows.error)} />
          <Button variant="secondary" onClick={() => void rows.fetchNextPage()}>
            {t('billing.member.retryMore')}
          </Button>
        </div>
      ) : rows.isRefetchError && rows.data ? (
        <div className="grid justify-items-start gap-2">
          <ProblemAlert problem={problemOf(rows.error)} />
          <Button variant="secondary" onClick={() => void rows.refetch()}>
            {t('billing.member.retryList')}
          </Button>
        </div>
      ) : rows.hasNextPage ? (
        <Button
          variant="secondary"
          className="justify-self-start"
          loading={rows.isFetchingNextPage}
          onClick={() => void rows.fetchNextPage()}
          data-testid="reimbursements-more"
        >
          {t('billing.member.loadMore')}
        </Button>
      ) : null}
    </div>
  );
}
