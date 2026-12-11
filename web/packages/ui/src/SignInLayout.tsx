import { useTranslation } from '@kapsora/i18n';
import type { ReactNode } from 'react';

import type { AppKind } from './AppChooser';
import { cn } from './cn';

const APPS: readonly AppKind[] = ['backoffice', 'provider', 'member'];

export interface SignInLayoutProps {
  app: AppKind;
  children: ReactNode;
  demoAccounts?: ReactNode;
}

export function SignInLayout({ app, children, demoAccounts }: SignInLayoutProps) {
  const { t } = useTranslation();
  return (
    <main
      id="main"
      className={cn(
        'min-h-dvh',
        demoAccounts
          ? 'bg-surface text-fg'
          : 'bg-nav lg:grid lg:grid-cols-[minmax(0,1fr)_minmax(27rem,0.85fr)]',
      )}
    >
      {demoAccounts ? (
        <header className="bg-nav text-nav-fg">
          <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-5 gap-y-2 px-4 py-4 sm:px-8 sm:py-5">
            <div className="flex items-center gap-3">
              <span
                aria-hidden="true"
                className="bg-primary grid size-9 place-items-center rounded-lg font-bold"
              >
                K
              </span>
              <h1 className="text-xl font-bold tracking-tight">{t('app.name')}</h1>
            </div>
            <p className="text-nav-muted text-sm">{t(`auth.apps.${app}`)}</p>
          </div>
        </header>
      ) : (
        <section className="text-nav-fg relative overflow-hidden px-5 py-7 sm:px-10 lg:flex lg:min-h-dvh lg:flex-col lg:justify-start lg:px-12 lg:py-12 xl:px-20">
          <div className="relative z-10">
            <div className="flex items-center gap-3">
              <span
                aria-hidden="true"
                className="bg-primary flex size-10 items-center justify-center rounded-xl text-lg font-bold shadow-lg shadow-black/10"
              >
                K
              </span>
              <h1 className="text-2xl font-bold tracking-tight">{t('app.name')}</h1>
            </div>
            <p className="text-nav-muted mt-1 pl-[3.25rem] text-xs font-medium tracking-[0.16em] uppercase">
              {t('auth.tagline')}
            </p>
          </div>

          <div className="relative z-10 mt-9 max-w-xl lg:mt-20 xl:mt-24">
            <span className="text-nav-muted hidden text-xs font-semibold tracking-[0.2em] uppercase lg:block">
              {t(`auth.apps.${app}`)}
            </span>
            <p className="mt-3 text-2xl font-semibold leading-tight tracking-tight sm:text-3xl lg:text-4xl xl:text-5xl">
              {t(`auth.appLines.${app}`)}
            </p>
            <p className="text-nav-muted mt-5 hidden max-w-[55ch] text-base leading-7 lg:block">
              {t('auth.welcome')}
            </p>
            <p className="text-nav-muted mt-3 text-sm lg:hidden">{t(`auth.apps.${app}`)}</p>
          </div>

          <dl className="relative z-10 mt-5 hidden max-w-xl border-t border-white/15 pt-5 lg:mt-14 lg:block">
            {APPS.map((one) => (
              <div
                key={one}
                className={cn(
                  'flex items-baseline justify-between gap-4 py-2',
                  one === app ? 'text-nav-fg' : 'text-nav-muted',
                )}
              >
                <dt className="text-sm font-medium">
                  {t(`auth.apps.${one}`)}
                  {one === app ? (
                    <span className="ml-3 text-xs font-semibold text-blue-300">
                      {t('auth.youAreHere')}
                    </span>
                  ) : null}
                </dt>
                <dd className="sr-only">{t(`auth.appLines.${one}`)}</dd>
              </div>
            ))}
          </dl>
          <div
            aria-hidden="true"
            className="pointer-events-none absolute -right-28 -bottom-28 hidden size-96 rounded-full border border-white/10 lg:block"
          />
          <div
            aria-hidden="true"
            className="pointer-events-none absolute -right-10 -bottom-10 hidden size-64 rounded-full border border-white/10 lg:block"
          />
        </section>
      )}

      <div
        className={cn(
          demoAccounts
            ? 'mx-auto grid max-w-6xl items-start gap-5 px-4 py-5 sm:px-8 sm:py-8 md:grid-cols-[minmax(0,1.35fr)_minmax(0,1fr)] md:gap-7 lg:gap-10'
            : 'bg-surface text-fg flex min-w-0 flex-col px-4 py-7 sm:px-8 lg:min-h-dvh lg:justify-center lg:px-12 lg:py-12 xl:px-20',
        )}
      >
        {demoAccounts ? (
          <div className="min-w-0">
            <a
              href="#sign-in-form"
              className="text-primary mb-3 inline-flex min-h-11 items-center text-sm font-semibold underline underline-offset-4 md:hidden"
            >
              {t('auth.signInWithCredentials')}
            </a>
            {demoAccounts}
          </div>
        ) : null}
        <section
          id="sign-in-form"
          tabIndex={-1}
          className={cn(
            demoAccounts ? 'min-w-0 scroll-mt-4 md:sticky md:top-6' : 'mx-auto w-full max-w-md',
          )}
        >
          {demoAccounts ? null : (
            <p className="text-primary mb-4 text-xs font-semibold tracking-[0.16em] uppercase">
              {t(`auth.apps.${app}`)}
            </p>
          )}
          {children}
        </section>
      </div>
    </main>
  );
}
