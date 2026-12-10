import { tenantColor, useAccountWatch, useSession, useSessionStore } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import {
  AppShell,
  AppIcon,
  Badge,
  Button,
  DropdownMenu,
  GuidedTour,
  HelpButton,
  HelpDrawer,
  HelpTaskLauncher,
  cn,
  pageHelpFor,
  tasksForPath,
  useHelpTask,
  useToast,
  useOnboardingTour,
} from '@kapsora/ui';
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router';
import { useState } from 'react';
import { helpRoutesForLocation } from '../help';
import { backofficeHelpTasks } from '../help-tasks';
import { groupedNavEntries, visibleNavEntries } from '../nav';
import { presentationCopy } from '../presentationCopy';
import { currentTheme, toggleTheme } from '../theme';
import { backofficeTourSteps } from '../tour';

/** Header + sidebar shell for every signed-in screen. */
/** Drawn icons for the theme toggle: one stroke weight, no glyph standing in for them. */
function SunIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <circle cx="10" cy="10" r="3.5" stroke="currentColor" strokeWidth="1.75" />
      <path
        d="M10 2v2M10 16v2M2 10h2M16 10h2M4.3 4.3l1.4 1.4M14.3 14.3l1.4 1.4M4.3 15.7l1.4-1.4M14.3 5.7l1.4-1.4"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="round"
      />
    </svg>
  );
}
function MoonIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path
        d="M15.5 12.5A6.5 6.5 0 0 1 7.5 4.5a6.5 6.5 0 1 0 8 8Z"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function AppLayout() {
  const { t, i18n } = useTranslation();
  const copy = presentationCopy(i18n.language);
  const navigate = useNavigate();
  const store = useSessionStore();
  // The session is shared by every tab and app: when this tab comes back to the front, make
  // sure it is still the same account's before it shows or does anything more.
  const toast = useToast();
  useAccountWatch((result) => {
    if (result === 'changed') {
      toast.notify({ tone: 'info', title: t('auth.accountChanged') });
      void navigate({ to: '/' });
    } else {
      toast.notify({ tone: 'info', title: t('auth.signedOutElsewhere') });
      void navigate({ to: '/auth/login', search: {} });
    }
  });
  const me = useSession((s) => s.me);
  const session = useSession((s) => s.session);
  const active = useSession((s) => s.activeTenant);
  const [theme, setTheme] = useState(() => currentTheme());
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const search = useRouterState({ select: (s) => s.location.search });
  const [helpOpen, setHelpOpen] = useState(false);
  const help = pageHelpFor('backoffice', pathname, helpRoutesForLocation(pathname, search), {
    title: t('help.open'),
    purpose: t('help.none'),
  });

  const color = active ? tenantColor(active.tenant.code) : null;
  const multiTenant = (me?.tenants.length ?? 0) > 1;
  const entries = visibleNavEntries(
    active?.permissions ?? [],
    active?.canReadTenantUsers === true,
    active?.canManageTenantRoles === true,
    active?.canReadTenantSettings === true,
    active?.canReadHealthFinancePolicy === true,
  );
  const tourScope =
    session && active && !session.mustChangePassword
      ? { userId: session.actorId, tenantId: active.tenant.id, app: 'backoffice', version: '2' }
      : undefined;
  const tourSteps = backofficeTourSteps(entries, active?.permissions ?? []);
  const tasks = backofficeHelpTasks(
    active?.permissions ?? [],
    active?.canManageTenantUsers === true,
    pathname,
  );
  const taskScope = tourScope
    ? `${tourScope.userId}:${tourScope.tenantId}:${active?.canManageTenantUsers === true}:${(active?.permissions ?? []).slice().sort().join(',')}`
    : undefined;
  const task = useHelpTask(taskScope, tasks);
  const tour = useOnboardingTour({
    scope: tourScope,
    enabled: Boolean(tourScope),
    canAutoStart: pathname === '/' && !helpOpen && !task.active,
  });
  const tourKey = tourScope
    ? `${tourScope.userId}:${tourScope.tenantId}:${tourScope.app}:${tourScope.version}`
    : 'pending';
  const currentEntry = entries
    .filter((entry) =>
      entry.path === '/' ? pathname === '/' : pathname.startsWith(entry.match ?? entry.path),
    )
    .sort((a, b) => (b.match ?? b.path).length - (a.match ?? a.path).length)[0]?.key;
  const contextualTasks = tasksForPath(pathname, tasks);
  const orderedTasks = [
    ...contextualTasks,
    ...tasks.filter(
      (candidate) => !contextualTasks.some((contextual) => contextual.id === candidate.id),
    ),
  ];
  function startTask(id: string) {
    tour.skip();
    setHelpOpen(false);
    task.start(id);
  }

  async function logout() {
    try {
      await store.logout();
    } finally {
      await navigate({ to: '/auth/logout' });
    }
  }

  const header = (
    <div className="flex h-16 items-center gap-2 px-3 sm:gap-4 sm:px-4 md:px-6">
      <Link
        to="/"
        activeOptions={{ exact: true }}
        className="shrink-0 text-base font-semibold tracking-tight sm:text-lg"
      >
        {t('app.name')}
      </Link>
      {active && color ? (
        <Badge
          style={{
            background: color.background,
            color: color.foreground,
            borderColor: color.accent,
          }}
          title={t('header.tenantBadge', {
            name: active.tenant.displayName,
            code: active.tenant.code,
          })}
          className="max-w-[9.5rem] shrink-0 truncate sm:max-w-64"
        >
          <span
            aria-hidden="true"
            className="mr-1.5 inline-block size-2 rounded-full"
            style={{ background: color.accent }}
          />
          {active.tenant.displayName}
          {/* The code is dropped below sm on purpose, not clipped. */}
          <span className="hidden sm:inline"> · {active.tenant.code}</span>
        </Badge>
      ) : null}
      <div className="ml-auto flex min-w-0 shrink-0 items-center gap-2">
        <div className="hidden sm:block">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setTheme(toggleTheme())}
            aria-label={`${t('header.theme')}: ${theme === 'dark' ? t('header.themeDark') : t('header.themeLight')}`}
          >
            {theme === 'dark' ? <MoonIcon /> : <SunIcon />}
          </Button>
        </div>
        <HelpButton
          label={t('help.open')}
          expanded={helpOpen}
          onClick={() => {
            if (tour.open) tour.skip();
            task.stop();
            setHelpOpen(true);
          }}
        />
        <HelpDrawer
          open={helpOpen}
          onOpenChange={setHelpOpen}
          page={help}
          onReplayOnboarding={() => {
            task.stop();
            tour.start();
          }}
        >
          <HelpTaskLauncher
            tasks={orderedTasks}
            primaryTaskIds={contextualTasks.map((entry) => entry.id)}
            onStart={startTask}
          />
        </HelpDrawer>
        <DropdownMenu
          trigger={
            <Button variant="secondary" size="sm" aria-label={t('header.userMenu')}>
              <span className="hidden sm:inline">{me?.displayName ?? '…'}</span>
              <span className="sm:hidden">{t('header.account')}</span>
            </Button>
          }
          heading={me?.email ?? me?.displayName}
          items={[
            {
              key: 'profile',
              label: t('nav.profile'),
              onSelect: () => void navigate({ to: '/profile' }),
            },
            ...(multiTenant
              ? [
                  {
                    key: 'tenant',
                    label: t('auth.switchTenant'),
                    onSelect: () =>
                      void navigate({ to: '/auth/tenant', search: { returnTo: pathname } }),
                  },
                ]
              : []),
            { key: 'logout', label: t('auth.logout'), onSelect: () => void logout(), danger: true },
          ]}
        />
      </div>
    </div>
  );

  const nav = (
    <nav aria-label={t('nav.mainMenu')} className="bg-nav text-nav-fg min-h-full px-3 py-5">
      <div className="px-3 pb-4 text-xs font-semibold tracking-[0.14em] text-nav-muted uppercase">
        {copy.workspace}
      </div>
      <Link
        to="/"
        activeOptions={{ exact: true }}
        aria-current={currentEntry === 'home' ? 'page' : undefined}
        className={cn(
          'flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-medium transition-colors',
          currentEntry === 'home'
            ? 'bg-nav-active text-nav-fg'
            : 'text-nav-muted hover:bg-nav-active hover:text-nav-fg',
        )}
      >
        <AppIcon name="home" className="size-[18px] shrink-0" />
        {t('nav.home')}
      </Link>
      {groupedNavEntries(entries).map((group) => (
        <div key={group.key} className="mt-5">
          <h2 className="px-3 pb-1.5 text-xs font-semibold tracking-[0.12em] text-nav-muted uppercase">
            {copy.sections[group.key]}
          </h2>
          <ul className="grid gap-0.5">
            {group.entries.map((entry) => {
              const current = entry.key === currentEntry;
              return (
                <li key={entry.key}>
                  <Link
                    to={entry.path}
                    activeOptions={{ exact: true }}
                    aria-current={current ? 'page' : undefined}
                    className={cn(
                      'flex min-h-9 items-center gap-3 rounded-lg px-3 py-2 text-[13px] transition-colors',
                      current
                        ? 'bg-nav-active font-semibold text-nav-fg'
                        : 'text-nav-muted hover:bg-nav-active hover:text-nav-fg',
                    )}
                  >
                    <AppIcon name={entry.key} className="size-[17px] shrink-0" />
                    <span className="min-w-0 leading-5">
                      {entry.key === 'claims' ? copy.claimsLabel : t(entry.labelKey)}
                    </span>
                  </Link>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );

  return (
    <AppShell
      header={header}
      nav={nav}
      skipLinkLabel={t('app.skipToContent')}
      menuLabel={t('app.menu')}
      {...(color ? { accent: color.accent } : {})}
    >
      {/* Signing out clears the tenant a frame before the route changes. Every screen in
          here is tenant-scoped and would throw on that frame, so hold the outlet back. */}
      {active ? <Outlet /> : null}
      <GuidedTour
        key={tourKey}
        open={tour.open}
        steps={tourSteps}
        onSkip={tour.skip}
        onFinish={tour.finish}
        onNavigate={(path) => {
          void navigate({ href: path });
        }}
      />
      <GuidedTour
        key={`${taskScope ?? 'pending'}:${task.active?.id ?? 'none'}`}
        open={Boolean(task.active)}
        steps={task.active?.steps ?? []}
        onSkip={task.stop}
        onFinish={task.stop}
        onNavigate={(path) => {
          void navigate({ href: path });
        }}
      />
    </AppShell>
  );
}
