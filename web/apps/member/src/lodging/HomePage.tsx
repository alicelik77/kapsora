import { useSession } from '@kapsora/auth';
import { formatDate, formatExclusiveEnd, useTranslation } from '@kapsora/i18n';
import { AppIcon, Badge, Button, Card, HelpHint, ProblemAlert } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';

import { problemOf } from '../problems';
import { Loading } from './Loading';
import { useBookings, useMyEntitlements, useMyPersonId } from './queries';
import { bookingTone, exactQuantity, isLive, money, stayDates, unitWord } from './words';
import { usePropertyNames } from './names';

const BUTTON_LINK =
  'bg-primary text-primary-fg hover:bg-primary-hover inline-flex min-h-11 items-center justify-center gap-2 rounded-lg px-5 py-2.5 text-sm font-semibold transition-colors focus-visible:outline-focus focus-visible:outline-2';

export function HomePage() {
  const { t, i18n } = useTranslation();
  const me = useSession((s) => s.me);
  const personId = useMyPersonId();
  const entitlements = useMyEntitlements(personId);
  const bookings = useBookings();
  const names = usePropertyNames();

  const live = (bookings.data?.items ?? [])
    .filter(isLive)
    .sort((a, b) => a.checkIn.localeCompare(b.checkIn));
  const next = live.find((b) => b.status !== 'HOLD') ?? live[0];
  const hold = live.find((b) => b.status === 'HOLD');
  const bookingsIncomplete = bookings.isSuccess && bookings.data.nextCursor != null;
  const walletReady = entitlements.isSuccess && !entitlements.isFetching;
  const balance = (value: string, unitType: string, currencyCode: string | null | undefined) =>
    `${exactQuantity(value, i18n.language, unitType === 'MONEY' ? 2 : 0)}${unitType === 'MONEY' && currencyCode ? ` ${currencyCode}` : ''}`;

  return (
    <div className="grid gap-5 py-2 sm:gap-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="text-fg-muted text-xs font-semibold tracking-[0.14em] uppercase">
            {t('member.home')}
          </p>
          <h1 className="text-fg mt-1 text-2xl font-semibold tracking-tight sm:text-3xl">
            {me?.displayName}
          </h1>
        </div>
        {personId !== null ? (
          <Link to="/search" className={BUTTON_LINK} data-testid="home-search">
            <AppIcon name="search" className="size-4" />
            {t('lodging.home.search')}
          </Link>
        ) : null}
      </div>

      {personId === null ? (
        <Card>
          <p className="text-sm">{t('lodging.home.unbound')}</p>
        </Card>
      ) : (
        <Card className="overflow-hidden p-0 md:p-0">
          <div className="border-line flex flex-wrap items-start justify-between gap-4 border-b px-5 py-5 sm:px-7">
            <div>
              <div className="flex items-center gap-2">
                <span className="bg-primary-soft text-primary flex size-9 items-center justify-center rounded-lg">
                  <AppIcon name="wallet" className="size-5" />
                </span>
                <h2 className="text-lg font-semibold tracking-tight">
                  {t('lodging.home.remaining')}
                </h2>
                <HelpHint term="hakCuzdani" />
              </div>
              <p className="text-fg-muted mt-2 text-sm leading-5">
                {t('lodging.home.remainingHint')}
              </p>
            </div>
          </div>
          <div className="px-5 py-5 sm:px-7 sm:py-6">
            {entitlements.isFetching && !entitlements.isError ? (
              <p className="text-sm" role="status">
                {t(entitlements.data ? 'lodging.home.refreshing' : 'lodging.home.loading')}
              </p>
            ) : entitlements.isPending ? (
              <Loading />
            ) : entitlements.isError ? (
              <div className="grid justify-items-start gap-3">
                <ProblemAlert problem={problemOf(entitlements.error)} />
                <Button size="sm" variant="secondary" onClick={() => void entitlements.refetch()}>
                  {t('common.retry')}
                </Button>
              </div>
            ) : walletReady && entitlements.data.length === 0 ? (
              <p className="text-sm">{t('lodging.home.noEntitlements')}</p>
            ) : walletReady ? (
              <div className="grid gap-3 lg:grid-cols-2" data-testid="remaining-list">
                {entitlements.data.map((account) => (
                  <section
                    key={account.id}
                    className="border-line bg-surface rounded-xl border p-4 sm:p-5"
                    data-testid="remaining-row"
                  >
                    <h3 className="font-semibold">{account.definition.name}</h3>
                    <p className="text-fg-muted mt-1 text-xs leading-5">
                      {t('lodging.home.period')}: {formatDate(account.benefitPeriodFrom)}
                      {account.benefitPeriodTo
                        ? ` – ${formatExclusiveEnd(account.benefitPeriodTo)}`
                        : ''}
                      {account.shared ? ` · ${t('lodging.home.shared')}` : ''}
                    </p>
                    <dl className="mt-5 grid grid-cols-2 gap-x-4 gap-y-4">
                      <div className="col-span-2 border-line border-b pb-4">
                        <dt className="text-fg-muted text-xs font-medium">
                          {t('lodging.home.available')}
                        </dt>
                        <dd
                          className="text-fg mt-1 font-mono text-3xl font-semibold tracking-tight tabular-nums"
                          data-testid="balance-available"
                        >
                          {balance(
                            account.available,
                            account.definition.unitType,
                            account.definition.currencyCode,
                          )}
                          {account.definition.unitType === 'MONEY'
                            ? ''
                            : ` ${unitWord(t, account.definition.unitType)}`}
                        </dd>
                      </div>
                      {(['reserved', 'consumed'] as const).map((field) => (
                        <div key={field}>
                          <dt className="text-fg-muted text-xs font-medium">
                            {t(`lodging.home.${field}`)}
                          </dt>
                          <dd
                            className="mt-1 font-mono text-sm font-semibold tabular-nums"
                            data-testid={`balance-${field}`}
                          >
                            {balance(
                              account[field],
                              account.definition.unitType,
                              account.definition.currencyCode,
                            )}
                            {account.definition.unitType === 'MONEY'
                              ? ''
                              : ` ${unitWord(t, account.definition.unitType)}`}
                          </dd>
                        </div>
                      ))}
                    </dl>
                  </section>
                ))}
              </div>
            ) : null}
          </div>
        </Card>
      )}

      <div className="grid gap-5 lg:grid-cols-2">
        <Card className="flex flex-col">
          <div className="flex items-center gap-2">
            <AppIcon name="bookings" className="text-primary size-5" />
            <h2 className="text-base font-semibold">
              {bookingsIncomplete ? t('lodging.booking.list') : t('lodging.home.next')}
            </h2>
          </div>
          <div className="mt-4 flex-1">
            {bookings.isPending ? (
              <Loading />
            ) : bookings.isError ? (
              <ProblemAlert problem={problemOf(bookings.error)} />
            ) : bookingsIncomplete ? (
              <p className="text-fg-muted text-sm">{t('lodging.home.incompleteBookings')}</p>
            ) : !next ? (
              <p className="text-fg-muted text-sm">{t('lodging.home.none')}</p>
            ) : (
              <Link
                to="/bookings/$bookingId"
                params={{ bookingId: next.id }}
                className="border-line hover:border-line-strong block rounded-lg border p-4 focus-visible:outline-2"
                data-testid="next-booking"
              >
                <span className="flex items-baseline justify-between gap-3">
                  <span className="text-sm font-semibold">{names.get(next.propertyId) ?? '…'}</span>
                  <Badge tone={bookingTone(next.status)}>
                    {t(`lodging.booking.status.${next.status}`)}
                  </Badge>
                </span>
                <span className="text-fg-muted mt-2 block text-sm">
                  {stayDates(next.checkIn, next.checkOut)} ·{' '}
                  {t('lodging.search.nights', { count: next.nights })}
                </span>
                <span className="mt-2 block font-mono text-sm tabular-nums">
                  {t('lodging.receipt.member')}{' '}
                  {money(next.quoteSnapshot.memberAmount, next.quoteSnapshot.currencyCode)}
                </span>
              </Link>
            )}
          </div>
          {bookings.isSuccess ? (
            <Link
              to="/bookings"
              className="text-primary mt-4 inline-flex items-center gap-1.5 text-sm font-semibold"
              data-testid="home-all-bookings"
            >
              {t('lodging.home.allBookings')} <AppIcon name="arrow-right" className="size-4" />
            </Link>
          ) : null}
          {bookings.isSuccess && !bookingsIncomplete && hold && hold !== next ? (
            <Link
              to="/bookings/$bookingId"
              params={{ bookingId: hold.id }}
              className="text-primary mt-3 block text-sm underline underline-offset-4"
            >
              {t('lodging.home.hold')}
            </Link>
          ) : null}
        </Card>

        {personId !== null ? (
          <Card className="flex flex-col">
            <div className="flex items-center gap-2">
              <AppIcon name="reimbursements" className="text-primary size-5" />
              <h2 className="text-base font-semibold">{t('billing.member.title')}</h2>
            </div>
            <p className="text-fg-muted mt-4 flex-1 text-sm leading-6">
              {t('billing.member.intro')}
            </p>
            <Link
              to="/reimbursements"
              className="text-primary mt-4 inline-flex items-center gap-1.5 text-sm font-semibold"
              data-testid="home-reimbursements"
            >
              {t('billing.member.title')} <AppIcon name="arrow-right" className="size-4" />
            </Link>
          </Card>
        ) : null}
      </div>
    </div>
  );
}
