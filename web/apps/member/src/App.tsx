import {
  SessionProvider,
  afterSignIn,
  browser,
  useAccountWatch,
  fitsApp,
  pendingOrganizationNames,
  requireAuthenticated,
  requireTenant,
  safeReturnTo,
  tenantColor,
  useSession,
  useSessionStore,
} from '@kapsora/auth';
import { helpPage, useTranslation } from '@kapsora/i18n';
import {
  AppShell,
  AppIcon,
  Badge,
  Button,
  Card,
  DemoAccounts,
  FormField,
  GuidedTour,
  HelpButton,
  HelpDrawer,
  HelpTaskLauncher,
  Input,
  PasswordInput,
  PasswordChangeForm,
  ProblemAlert,
  SignInLayout,
  ToastProvider,
  pageHelpFor,
  taskForPath,
  useHelpTask,
  useToast,
  useMinWidth,
  DEMO_ACCOUNTS,
  DEMO_PASSWORD,
  selectDemoAccount,
  useDemoAvailability,
  useOnboardingTour,
} from '@kapsora/ui';
import { QueryClientProvider } from '@tanstack/react-query';
import {
  Link,
  Outlet,
  RouterProvider,
  createRootRouteWithContext,
  createRoute,
  createRouter,
  redirect,
  useNavigate,
  useRouterState,
  useSearch,
  type RouterHistory,
} from '@tanstack/react-router';
import { useMemo, useRef, useState, type FormEvent } from 'react';
import { HELP_ROUTES } from './help';
import { BookingPage } from './lodging/BookingPage';
import { BookingsPage } from './lodging/BookingsPage';
import { HomePage } from './lodging/HomePage';
import { SearchPage } from './lodging/SearchPage';
import { NewReimbursementPage } from './reimbursement/NewReimbursementPage';
import { ReimbursementPage } from './reimbursement/ReimbursementPage';
import { ReimbursementsPage } from './reimbursement/ReimbursementsPage';
import { ServicesProvider, type AppServices } from './services';
import { APP_URLS } from './appUrls';
import { AppChooserPage } from './AppChooserPage';
import { memberTourSteps } from './tour';

/**
 * Member PWA shell (mobile-first): routing, session bootstrap, the tenant header and the
 * four tabs — Haklarım · Konaklama ara · Rezervasyonlarım · Geri ödemelerim — on a phone and
 * standing in the header on a wide screen.
 */

interface RouterContext {
  services: AppServices;
}

interface ProblemView {
  code: string;
  title: string;
  status: number;
  traceId: string;
}

const rootRoute = createRootRouteWithContext<RouterContext>()({ component: () => <Outlet /> });

function returnToSearch(raw: Record<string, unknown>): { returnTo?: string } {
  return typeof raw['returnTo'] === 'string' ? { returnTo: raw['returnTo'] } : {};
}

/** Demo account visibility is enabled locally or by the same-origin runtime capability endpoint. */
// The hand-over between apps is a page load into another origin, and it only means anything
// where they share a session. The demo launcher runs the three apps on their own in-browser
// worlds and sets VITE_SINGLE_SIGN_IN=false, so there an account stays where it signed in and
// the chooser does the telling instead.
const HANDS_OVER = import.meta.env['VITE_SINGLE_SIGN_IN'] !== 'false';

// With the hand-over off every app is its own world, so the list offers only the accounts that
// can work in this one: tapping somebody else's account would sign in and then be told it is the
// wrong app, which is a dead end this screen invited.
const DEMO_LIST = HANDS_OVER
  ? DEMO_ACCOUNTS
  : DEMO_ACCOUNTS.filter((account) => account.app === 'member' || account.app === 'both');

function LoginPage() {
  const { t } = useTranslation();
  const store = useSessionStore();
  const navigate = useNavigate();
  const search = useSearch({ from: '/auth/login' });
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ProblemView | null>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const demo = useDemoAvailability(import.meta.env.DEV);
  const [selectedDemoUsername, setSelectedDemoUsername] = useState<string>();

  function submit(e: FormEvent) {
    e.preventDefault();
    void signIn(username.trim(), password);
  }

  async function signIn(user: string, pass: string) {
    setBusy(true);
    setProblem(null);
    try {
      const state = await store.login(user, pass);
      setPassword('');
      const target = safeReturnTo(search.returnTo, '/');
      if (pendingOrganizationNames(state.me?.tenants ?? []).length > 0) {
        await navigate({ href: `/auth/apps?returnTo=${encodeURIComponent(target)}` });
        return;
      }
      // The single sign-in: an account whose only app is another one goes there, one with
      // several chooses, one with none is told (APP_CHOOSER_PATH).
      const next = HANDS_OVER
        ? afterSignIn(state.me?.tenants ?? [], 'member')
        : ({ kind: 'stay' } as const);
      if (next.kind === 'go') {
        browser.assign(APP_URLS[next.app]);
        return;
      }
      if (next.kind !== 'stay') {
        await navigate({ href: `/auth/apps?returnTo=${encodeURIComponent(target)}` });
        return;
      }
      await navigate({ href: target });
    } catch (err) {
      const p = (err as { problem?: ProblemView }).problem;
      setProblem(p ?? { code: 'UNKNOWN', title: '', status: 0, traceId: '' });
    } finally {
      setBusy(false);
    }
  }

  return (
    <SignInLayout
      app="member"
      demoAccounts={
        demo.enabled ? (
          <DemoAccounts
            accounts={DEMO_LIST}
            app="member"
            busy={busy}
            passwordRequired={!import.meta.env.DEV || demo.loginMode !== 'direct'}
            selectedUsername={selectedDemoUsername}
            onPick={(user) => {
              setSelectedDemoUsername(user);
              setProblem(null);
              selectDemoAccount({
                username: user,
                isDevelopment: import.meta.env.DEV,
                loginMode: demo.loginMode,
                setUsername,
                clearPassword: () => setPassword(''),
                signInDirectly: import.meta.env.DEV
                  ? (selected) => void signIn(selected, DEMO_PASSWORD)
                  : () => undefined,
                focusPassword: () => passwordRef.current?.focus(),
              });
            }}
          />
        ) : null
      }
    >
      <Card className="w-full border-line rounded-2xl p-6 shadow-card sm:p-8">
        <h2 className="text-2xl font-semibold tracking-tight">{t('auth.loginTitle')}</h2>
        <form onSubmit={submit} className="mt-7 grid gap-5" noValidate>
          <FormField label={t('auth.username')} required requiredLabel={t('common.requiredMark')}>
            <Input
              name="username"
              autoComplete="username"
              value={username}
              onChange={(e) => {
                setUsername(e.target.value);
                setSelectedDemoUsername(undefined);
              }}
              required
            />
          </FormField>
          <FormField label={t('auth.password')} required requiredLabel={t('common.requiredMark')}>
            <PasswordInput
              ref={passwordRef}
              name="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
          </FormField>
          <ProblemAlert problem={problem} />
          <Button
            type="submit"
            className="mt-2 w-full"
            loading={busy}
            disabled={username.trim() === '' || password === ''}
          >
            {t('auth.submit')}
          </Button>
        </form>
      </Card>
    </SignInLayout>
  );
}

function TenantPage() {
  const { t } = useTranslation();
  const store = useSessionStore();
  const navigate = useNavigate();
  const search = useSearch({ from: '/auth/tenant' });
  const me = useSession((s) => s.me);
  return (
    <main id="main" className="flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-md">
        <h1 className="text-xl font-semibold">{t('auth.tenantPickerTitle')}</h1>
        <ul className="mt-4 grid gap-2">
          {(me?.tenants ?? [])
            .filter((ctx) => fitsApp(ctx, 'member'))
            .map((ctx) => (
              <li key={ctx.tenant.id} className="flex items-center gap-3">
                <span className="flex-1">{ctx.tenant.displayName}</span>
                <Button
                  size="sm"
                  onClick={() =>
                    void store
                      .switchTenant(ctx.tenant.id)
                      .then(() => navigate({ href: safeReturnTo(search.returnTo, '/') }))
                  }
                >
                  {t('auth.tenantSelect')}
                </Button>
              </li>
            ))}
        </ul>
      </Card>
    </main>
  );
}

function PasswordPage() {
  const store = useSessionStore();
  const forced = useSession((state) => state.session?.mustChangePassword === true);
  const navigate = useNavigate();
  return (
    <PasswordChangeForm
      forced={forced}
      onChange={async (current, next) => {
        await store.changePassword(current, next);
        await navigate({ to: '/' });
      }}
      onLogout={() =>
        void store.logout().finally(() => navigate({ to: '/auth/login', search: {} }))
      }
    />
  );
}

function Tabs({ wide }: { wide: boolean }) {
  const { t } = useTranslation();
  const tab = wide
    ? 'text-fg-muted hover:text-fg aria-[current=page]:text-primary aria-[current=page]:border-primary flex min-h-14 items-center gap-2 border-b-[3px] border-transparent px-4 text-sm font-medium transition-colors'
    : 'text-fg-muted aria-[current=page]:text-primary aria-[current=page]:bg-primary-soft flex min-h-16 min-w-0 flex-1 flex-col items-center justify-center gap-1 rounded-lg px-1 py-1.5 text-center text-xs leading-tight font-medium';
  return (
    <nav
      aria-label={t('member.nav')}
      data-testid="member-tabs"
      className={
        wide
          ? 'flex items-center gap-1'
          : 'bg-surface-raised border-line fixed inset-x-0 bottom-0 z-30 flex gap-1 border-t px-2 pt-1.5 pb-[calc(env(safe-area-inset-bottom)+0.375rem)] shadow-[0_-8px_24px_rgb(16_36_62_/_0.07)]'
      }
    >
      <Link to="/" className={tab} activeOptions={{ exact: true }}>
        <AppIcon name="home" className="size-5 shrink-0" />
        {t('member.home')}
      </Link>
      <Link to="/search" className={tab}>
        <AppIcon name="search" className="size-5 shrink-0" />
        {t('member.search')}
      </Link>
      <Link to="/bookings" className={tab}>
        <AppIcon name="bookings" className="size-5 shrink-0" />
        {t('member.bookings')}
      </Link>
      <Link to="/reimbursements" className={tab} data-tour="member-nav-reimbursements">
        <AppIcon name="reimbursements" className="size-5 shrink-0" />
        {t('member.reimbursements')}
      </Link>
    </nav>
  );
}

function Shell() {
  const { t } = useTranslation();
  const store = useSessionStore();
  const navigate = useNavigate();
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
  const wide = useMinWidth(1024);
  const active = useSession((s) => s.activeTenant);
  const session = useSession((s) => s.session);
  const color = active ? tenantColor(active.tenant.code) : null;
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const [helpOpen, setHelpOpen] = useState(false);
  const tourScope =
    session && active && !session.mustChangePassword
      ? { userId: session.actorId, tenantId: active.tenant.id, app: 'member', version: '2' }
      : undefined;
  const tourKey = tourScope
    ? `${tourScope.userId}:${tourScope.tenantId}:${tourScope.app}:${tourScope.version}`
    : 'pending';
  const reimbursementHelp = helpPage('member', 'reimbursementNew');
  const reimbursementSteps = memberTourSteps();
  const reimbursementStepIndex = reimbursementSteps.findIndex((step) => step.route === pathname);
  const tasks = reimbursementHelp
    ? [
        {
          id: 'reimbursement',
          title: reimbursementHelp.title,
          description: reimbursementHelp.purpose,
          steps: reimbursementSteps.slice(Math.max(0, reimbursementStepIndex)),
          routes: ['/reimbursements', '/reimbursements/new'],
        },
      ]
    : [];
  const taskScope = tourScope
    ? `${tourScope.userId}:${tourScope.tenantId}:${(active?.permissions ?? []).slice().sort().join(',')}`
    : undefined;
  const task = useHelpTask(taskScope, tasks);
  const tour = useOnboardingTour({
    scope: tourScope,
    enabled: Boolean(tourScope),
    canAutoStart: pathname === '/' && !helpOpen && !task.active,
  });
  const help = pageHelpFor('member', pathname, HELP_ROUTES, {
    title: t('help.open'),
    purpose: t('help.none'),
  });
  const contextualTask = taskForPath(pathname, tasks);
  function startTask(id: string) {
    tour.skip();
    setHelpOpen(false);
    task.start(id);
  }
  const header = (
    <div className="flex h-16 items-center gap-3 px-4 lg:px-6">
      <Link to="/" className="flex items-center gap-2.5 font-bold tracking-tight">
        <span
          aria-hidden="true"
          className="bg-nav text-nav-fg flex size-8 items-center justify-center rounded-lg text-sm"
        >
          K
        </span>
        <span className="sr-only sm:not-sr-only">{t('app.name')}</span>
      </Link>
      {active && color ? (
        <Badge
          style={{
            background: color.background,
            color: color.foreground,
            borderColor: color.accent,
          }}
        >
          {active.tenant.displayName}
        </Badge>
      ) : null}
      {wide ? (
        <div className="ml-5 self-stretch">
          <Tabs wide />
        </div>
      ) : null}
      <HelpButton
        label={t('help.open')}
        expanded={helpOpen}
        className="ml-auto"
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
          tasks={tasks}
          primaryTaskIds={contextualTask ? [contextualTask.id] : []}
          onStart={startTask}
        />
      </HelpDrawer>
      <Button
        size="sm"
        variant="secondary"
        onClick={() => {
          void store.logout().finally(() => navigate({ to: '/auth/login', search: {} }));
        }}
      >
        {t('auth.logout')}
      </Button>
      <Link to="/auth/password" className="text-primary text-xs underline">
        {t('auth.changePassword', { defaultValue: 'Change password' })}
      </Link>
    </div>
  );
  return (
    <AppShell
      header={header}
      skipLinkLabel={t('app.skipToContent')}
      {...(color ? { accent: color.accent } : {})}
    >
      <div className={wide ? 'mx-auto w-full max-w-6xl' : 'pb-24'}>
        <Outlet />
      </div>
      {!wide ? <Tabs wide={false} /> : null}
      <GuidedTour
        key={tourKey}
        open={tour.open}
        steps={memberTourSteps()}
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

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/auth/login',
  validateSearch: returnToSearch,
  beforeLoad: async ({ context }) => {
    const s = await context.services.store.bootstrap();
    if (s.status === 'authenticated') throw redirect({ to: '/' });
  },
  component: LoginPage,
});
const tenantRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/auth/tenant',
  validateSearch: returnToSearch,
  component: TenantPage,
});
const passwordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/auth/password',
  beforeLoad: ({ context, location }) =>
    requireAuthenticated(context.services.store, {
      pathname: location.pathname,
      searchStr: location.searchStr,
    }),
  component: PasswordPage,
});
const appChooserRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/auth/apps',
  validateSearch: returnToSearch,
  beforeLoad: ({ context, location }) =>
    requireAuthenticated(context.services.store, {
      pathname: location.pathname,
      searchStr: location.searchStr,
    }),
  component: AppChooserPage,
});
const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  beforeLoad: ({ context, location }) =>
    requireTenant(
      context.services.store,
      {
        pathname: location.pathname,
        searchStr: location.searchStr,
      },
      'member',
    ),
  component: Shell,
});
const homeRoute = createRoute({ getParentRoute: () => appRoute, path: '/', component: HomePage });
const searchRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/search',
  component: SearchPage,
});
const bookingsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/bookings',
  component: BookingsPage,
});
const bookingRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/bookings/$bookingId',
  component: BookingPage,
});
const reimbursementsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/reimbursements',
  component: ReimbursementsPage,
});
const reimbursementNewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/reimbursements/new',
  component: NewReimbursementPage,
});
const reimbursementRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/reimbursements/$reimbursementId',
  component: ReimbursementPage,
});
const routeTree = rootRoute.addChildren([
  loginRoute,
  tenantRoute,
  passwordRoute,
  appChooserRoute,
  appRoute.addChildren([
    homeRoute,
    searchRoute,
    bookingsRoute,
    bookingRoute,
    reimbursementsRoute,
    reimbursementNewRoute,
    reimbursementRoute,
  ]),
]);

export function createAppRouter(services: AppServices, history?: RouterHistory) {
  // BASE_URL is / on the development server and the deployed path in a build (vite.config.ts).
  return createRouter({
    routeTree,
    basepath: import.meta.env.BASE_URL,
    context: { services },
    ...(history ? { history } : {}),
  });
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>;
  }
}

export function App({ services, history }: { services: AppServices; history?: RouterHistory }) {
  const router = useMemo(() => createAppRouter(services, history), [services, history]);
  return (
    <QueryClientProvider client={services.queryClient}>
      <ServicesProvider services={services}>
        <SessionProvider store={services.store}>
          <ToastProvider>
            <RouterProvider router={router} />
          </ToastProvider>
        </SessionProvider>
      </ServicesProvider>
    </QueryClientProvider>
  );
}
