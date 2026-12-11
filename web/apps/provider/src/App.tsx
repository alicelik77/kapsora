import type { ClaimStatus, InvoiceStatus, ServiceRequestStatus } from '@kapsora/api-client';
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
  EmptyState,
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
import { useEffect, useMemo, useRef, useState, type ComponentType, type FormEvent } from 'react';
import { billingDestination, portalLanding, portalNav, type PortalArea } from './access';
import { RouteAccess } from './RouteAccess';
import { HELP_ROUTES } from './help';
import { EligibilityPage } from './EligibilityPage';
import { MyRequestsPage } from './MyRequestsPage';
import { NewRequestPage } from './NewRequestPage';
import { RequestPage } from './RequestPage';
import { ClaimListPage } from './claims/ClaimListPage';
import { ClaimNewPage } from './claims/ClaimNewPage';
import { ClaimPage } from './claims/ClaimPage';
import { CaseListPage } from './health/CaseListPage';
import { CaseOpenPage } from './health/CaseOpenPage';
import { CasePage } from './health/CasePage';
import { ReportPage } from './health/ReportPage';
import { StayPage } from './health/StayPage';
import { BatchListPage } from './billing/BatchListPage';
import { BatchNewPage, BatchPage } from './billing/BatchPage';
import { EarningsPage } from './billing/EarningsPage';
import { InvoiceListPage } from './billing/InvoiceListPage';
import { InvoiceNewPage, InvoicePage } from './billing/InvoicePage';
import { StatementPage } from './billing/StatementPage';
import { DeskPage } from './lodging/DeskPage';
import { InventoryPage } from './lodging/InventoryPage';
import { ServicesProvider, type AppServices } from './services';
import { APP_URLS } from './appUrls';
import { AppChooserPage } from './AppChooserPage';
import { canAutoStartProviderTour, providerTourLanding, providerTourSteps } from './tour';

/** Provider portal shell: routing, session bootstrap, tenant header, the desk's rail. */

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
  : DEMO_ACCOUNTS.filter((account) => account.app === 'provider' || account.app === 'both');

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
        ? afterSignIn(state.me?.tenants ?? [], 'provider')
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
      app="provider"
      demoAccounts={
        demo.enabled ? (
          <DemoAccounts
            accounts={DEMO_LIST}
            app="provider"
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
            .filter((ctx) => fitsApp(ctx, 'provider'))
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

function Shell() {
  const { t, i18n } = useTranslation();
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
  const me = useSession((s) => s.me);
  const active = useSession((s) => s.activeTenant);
  const session = useSession((s) => s.session);
  const portalEntries = portalNav(active?.permissions ?? []);
  const visible = new Set(portalEntries.map((entry) => entry.key));
  const billingPath = billingDestination(active?.permissions ?? []);
  const color = active ? tenantColor(active.tenant.code) : null;
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const [helpOpen, setHelpOpen] = useState(false);
  const landing = portalLanding(active?.permissions ?? []);
  const tourScope =
    session && active && !session.mustChangePassword
      ? { userId: session.actorId, tenantId: active.tenant.id, app: 'provider', version: '2' }
      : undefined;
  const tourSteps = providerTourSteps(portalEntries, active?.permissions ?? []);
  const workflowKey = tourSteps[0]?.id;
  const taskPageKey =
    workflowKey === 'openEligibility' || workflowKey === 'memberSearch'
      ? 'eligibility'
      : workflowKey === 'invoiceList' || workflowKey === 'invoiceStatus'
        ? 'invoices'
        : workflowKey === 'deskArrivals'
          ? 'desk'
          : undefined;
  const taskPage = taskPageKey ? helpPage('provider', taskPageKey) : undefined;
  const taskStepIndex = tourSteps.findIndex((step) => step.route === pathname);
  const taskRoutes =
    taskPageKey === 'eligibility'
      ? ['/eligibility']
      : taskPageKey === 'invoices'
        ? ['/billing/invoices']
        : taskPageKey === 'desk'
          ? ['/lodging/desk']
          : [];
  const tasks =
    taskPage && taskPageKey
      ? [
          {
            id: taskPageKey,
            title: taskPage.title,
            description: taskPage.purpose,
            steps: tourSteps.slice(Math.max(0, taskStepIndex)),
            routes: taskRoutes,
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
    canAutoStart: canAutoStartProviderTour(pathname, landing, helpOpen) && !task.active,
  });
  const tourKey = tourScope
    ? `${tourScope.userId}:${tourScope.tenantId}:${tourScope.app}:${tourScope.version}`
    : 'pending';
  const help =
    pathname === '/' && landing === '/billing/batches/new'
      ? {
          title: t('provider.batchWelcome.title', { ns: 'tour' }),
          purpose: t('provider.batchWelcome.body', { ns: 'tour' }),
        }
      : pageHelpFor('provider', pathname, HELP_ROUTES, {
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
    <div className="flex h-16 min-w-0 items-center gap-2 px-3 sm:gap-4 sm:px-6">
      <Link to="/" className="text-fg flex shrink-0 items-center gap-2.5 font-bold tracking-tight">
        <span
          aria-hidden="true"
          className="bg-nav text-nav-fg flex size-8 items-center justify-center rounded-lg text-sm"
        >
          K
        </span>
        <span className="sr-only sm:not-sr-only">{t('app.name')}</span>
      </Link>
      <span className="border-line text-fg-muted hidden border-l pl-4 text-sm sm:inline">
        {t('nav.providers')}
      </span>
      {active && color ? (
        <Badge
          style={{
            background: color.background,
            color: color.foreground,
            borderColor: color.accent,
          }}
          className="ml-1 min-w-0 max-w-[7rem] shrink sm:max-w-64"
          title={active.tenant.displayName}
        >
          <span className="min-w-0 truncate">{active.tenant.displayName}</span>
        </Badge>
      ) : null}
      <HelpButton
        data-tour="provider-help"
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
      <span className="text-fg-muted hidden truncate text-sm sm:inline">{me?.displayName}</span>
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
  const item =
    'text-nav-muted hover:bg-nav-active hover:text-nav-fg aria-[current=page]:bg-nav-active aria-[current=page]:text-nav-fg flex min-h-10 items-center gap-3 rounded-lg px-3 py-2 font-medium transition-colors focus-visible:outline-focus focus-visible:outline-2';
  const groupLabel = (en: string, tr: string) => (i18n.language.startsWith('tr') ? tr : en);
  // A group is drawn only when the role has a link in it; the rule between groups belongs
  // to every group but the first one drawn, so no heading stands over nothing.
  const group = 'border-white/10 border-t pt-4 first:border-t-0 first:pt-0';
  const nav = (
    <nav
      className="bg-nav text-nav-fg min-h-full space-y-5 p-3 pt-6 text-sm"
      aria-label={t('provider.title')}
    >
      {visible.has('newRequest') || visible.has('myRequests') || visible.has('eligibility') ? (
        <div className={group}>
          <p className="text-nav-muted px-3 pb-2 text-xs font-semibold tracking-[0.16em] uppercase">
            {groupLabel('Workspace', 'Çalışma alanı')}
          </p>
          {visible.has('newRequest') ? (
            <Link to="/" className={item} activeOptions={{ exact: true }}>
              <AppIcon name="newRequest" className="size-5 shrink-0" />
              {t('provider.nav.newRequest')}
            </Link>
          ) : null}
          {visible.has('myRequests') ? (
            <Link to="/requests" className={item}>
              <AppIcon name="myRequests" className="size-5 shrink-0" />
              {t('provider.nav.myRequests')}
            </Link>
          ) : null}
          {visible.has('eligibility') ? (
            <Link to="/eligibility" className={item} data-tour="provider-nav-eligibility">
              <AppIcon name="eligibility" className="size-5 shrink-0" />
              {t('provider.nav.eligibility')}
            </Link>
          ) : null}
        </div>
      ) : null}
      {visible.has('cases') || visible.has('claims') ? (
        <div className={group}>
          {/* The heading names what the role actually gets under it: a clinic desk without
              claims sees "Klinik", a billing desk without cases "Hasar takibi". */}
          <p className="text-nav-muted px-3 pb-2 text-xs font-semibold tracking-[0.16em] uppercase">
            {visible.has('cases') && visible.has('claims')
              ? groupLabel('Clinical & claims', 'Klinik ve hasarlar')
              : visible.has('cases')
                ? groupLabel('Clinical', 'Klinik')
                : groupLabel('Claim tracking', 'Hasar takibi')}
          </p>
          {visible.has('cases') ? (
            <Link to="/cases" className={item}>
              <AppIcon name="cases" className="size-5 shrink-0" />
              {t('provider.nav.cases')}
            </Link>
          ) : null}
          {visible.has('claims') ? (
            <Link to="/claims" className={item}>
              <AppIcon name="claims" className="size-5 shrink-0" />
              {t('provider.nav.claims')}
            </Link>
          ) : null}
        </div>
      ) : null}
      {visible.has('inventory') || visible.has('desk') || billingPath ? (
        <div className={group}>
          <p className="text-nav-muted px-3 pb-2 text-xs font-semibold tracking-[0.16em] uppercase">
            {groupLabel('Operations', 'Operasyonlar')}
          </p>
          {visible.has('inventory') ? (
            <Link to="/lodging/inventory" className={item}>
              <AppIcon name="inventory" className="size-5 shrink-0" />
              {t('provider.nav.inventory')}
            </Link>
          ) : null}
          {visible.has('desk') ? (
            <Link to="/lodging/desk" className={item}>
              <AppIcon name="desk" className="size-5 shrink-0" />
              {t('provider.nav.desk')}
            </Link>
          ) : null}
          {billingPath ? (
            <Link to={billingPath} className={item}>
              <AppIcon name="billing" className="size-5 shrink-0" />
              {t('provider.nav.billing')}
            </Link>
          ) : null}
        </div>
      ) : null}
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
      <Outlet />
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

/** The root is the request desk for clinical staff and a safe landing for other roles. */
function HomeEntry() {
  const { t } = useTranslation();
  const permissions = useSession((s) => s.activeTenant?.permissions ?? []);
  const navigate = useNavigate();
  const destination = portalLanding(permissions);
  useEffect(() => {
    if (destination && providerTourLanding(destination) !== '/')
      void navigate({ href: destination, replace: true });
  }, [destination, navigate]);
  if (destination === '/')
    return (
      <RouteAccess area="newRequest">
        <NewRequestPage />
      </RouteAccess>
    );
  if (destination === '/billing/batches/new')
    return (
      <div className="mx-auto w-full max-w-2xl p-4 sm:p-6" data-testid="provider-batch-welcome">
        <Card className="space-y-4">
          <h1 className="text-xl font-semibold">
            {t('provider.batchWelcome.title', { ns: 'tour' })}
          </h1>
          <p className="text-fg-muted text-sm leading-6">
            {t('provider.batchWelcome.body', { ns: 'tour' })}
          </p>
          <Button onClick={() => void navigate({ href: '/billing/batches/new' })}>
            {t('provider.batchWelcome.action', { ns: 'tour' })}
          </Button>
        </Card>
      </div>
    );
  if (destination) return null;
  return (
    <div data-testid="provider-route-denied">
      <EmptyState title={t('problems.PERMISSION_DENIED')} />
    </div>
  );
}

function guarded(area: PortalArea, Page: ComponentType) {
  return function GuardedPage() {
    return (
      <RouteAccess area={area}>
        <Page />
      </RouteAccess>
    );
  };
}

function CaseOpenEntry() {
  const search = useSearch({ from: '/app/cases/new' });
  return (
    <RouteAccess area="caseOpen" fromRequest={Boolean(search.requestId)}>
      <CaseOpenPage />
    </RouteAccess>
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
      'provider',
    ),
  component: Shell,
});
const homeRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/',
  component: HomeEntry,
});
function recordFilterSearch(raw: Record<string, unknown>) {
  const date = (key: string) =>
    typeof raw[key] === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(raw[key])
      ? (raw[key] as string)
      : undefined;
  const creatorId =
    typeof raw['creatorId'] === 'string' && /^[0-9a-f]{8}-[0-9a-f-]{27,}$/i.test(raw['creatorId'])
      ? raw['creatorId']
      : undefined;
  const createdDateFrom = date('createdDateFrom');
  const createdDateTo = date('createdDateTo');
  return {
    ...(createdDateFrom ? { createdDateFrom } : {}),
    ...(createdDateTo ? { createdDateTo } : {}),
    ...(creatorId ? { creatorId } : {}),
  };
}
const myRequestsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/requests',
  validateSearch: (
    raw: Record<string, unknown>,
  ): {
    status?: ServiceRequestStatus;
    cursor?: string;
    createdDateFrom?: string;
    createdDateTo?: string;
    creatorId?: string;
  } => {
    const statuses = [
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
    ] as const;
    const status = statuses.find((value) => value === raw['status']);
    const cursor =
      typeof raw['cursor'] === 'string' && raw['cursor'] !== '' ? raw['cursor'] : undefined;
    return {
      ...(status ? { status } : {}),
      ...(cursor ? { cursor } : {}),
      ...recordFilterSearch(raw),
    };
  },
  component: guarded('requests', MyRequestsPage),
});
const requestRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/requests/$requestId',
  component: guarded('requests', RequestPage),
});
const eligibilityRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/eligibility',
  component: guarded('eligibility', EligibilityPage),
});
function idSearch<K extends string>(key: K) {
  return (raw: Record<string, unknown>): Partial<Record<K, string>> =>
    typeof raw[key] === 'string' && raw[key] !== ''
      ? ({ [key]: raw[key] } as Partial<Record<K, string>>)
      : {};
}
const casesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/cases',
  validateSearch: (raw: Record<string, unknown>): { status?: 'OPEN' | 'CLOSED' | 'ALL' } =>
    raw.status === 'OPEN' || raw.status === 'CLOSED' || raw.status === 'ALL'
      ? { status: raw.status }
      : {},
  component: guarded('cases', CaseListPage),
});
const caseOpenRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/cases/new',
  validateSearch: (
    raw: Record<string, unknown>,
  ): { requestId?: string; eligibilityDraft?: string } => ({
    ...idSearch('requestId')(raw),
    ...idSearch('eligibilityDraft')(raw),
  }),
  component: CaseOpenEntry,
});
const caseRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/cases/$caseId',
  validateSearch: (raw: Record<string, unknown>): { status?: 'OPEN' | 'CLOSED' | 'ALL' } =>
    raw.status === 'OPEN' || raw.status === 'CLOSED' || raw.status === 'ALL'
      ? { status: raw.status }
      : {},
  component: guarded('cases', CasePage),
});
const reportRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/reports/$reportId',
  component: guarded('report', ReportPage),
});
const stayRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/stays/$stayId',
  component: guarded('stay', StayPage),
});
const claimsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/claims',
  validateSearch: (raw: Record<string, unknown>): { status?: ClaimStatus; cursor?: string } => {
    const statuses: ClaimStatus[] = [
      'DRAFT',
      'SUBMITTED',
      'AUTO_ADJUDICATED',
      'PENDING_MEDICAL',
      'PENDING_FINANCIAL',
      'RETURNED',
      'PARTIALLY_APPROVED',
      'APPROVED',
      'REJECTED',
      'INVOICED',
      'BATCHED',
      'SETTLED',
      'CLOSED_UNPAID',
      'CANCELLED',
    ];
    const status = statuses.find((value) => value === raw['status']);
    const cursor =
      typeof raw['cursor'] === 'string' &&
      raw['cursor'].length <= 8192 &&
      /^[A-Za-z0-9_.-]+$/.test(raw['cursor'])
        ? raw['cursor']
        : undefined;
    return { ...(status ? { status } : {}), ...(cursor ? { cursor } : {}) };
  },
  component: guarded('claims', ClaimListPage),
});
const claimNewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/claims/new',
  validateSearch: (raw: Record<string, unknown>) => ({
    ...idSearch('caseId')(raw),
    ...idSearch('repeatClaimId')(raw),
  }),
  component: guarded('claimNew', ClaimNewPage),
});
const claimRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/claims/$claimId',
  component: guarded('claims', ClaimPage),
});
const inventoryRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/lodging/inventory',
  component: guarded('inventory', InventoryPage),
});
const deskRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/lodging/desk',
  component: guarded('desk', DeskPage),
});
function billingSearch(raw: Record<string, unknown>): {
  currency?: string;
  claims?: string;
  supersedes?: string;
} {
  const out: { currency?: string; claims?: string; supersedes?: string } = {};
  if (typeof raw['currency'] === 'string' && raw['currency'] !== '') out.currency = raw['currency'];
  if (typeof raw['claims'] === 'string') out.claims = raw['claims'];
  if (typeof raw['supersedes'] === 'string' && raw['supersedes'] !== '')
    out.supersedes = raw['supersedes'];
  return out;
}
const earningsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing',
  validateSearch: (raw: Record<string, unknown>): { claimId?: string } =>
    typeof raw['claimId'] === 'string' &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
      raw['claimId'],
    )
      ? { claimId: raw['claimId'] }
      : {},
  component: guarded('earnings', EarningsPage),
});
const invoicesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/invoices',
  validateSearch: (
    raw: Record<string, unknown>,
  ): {
    status?: InvoiceStatus;
    cursor?: string;
    createdDateFrom?: string;
    createdDateTo?: string;
    creatorId?: string;
  } => {
    const statuses: InvoiceStatus[] = [
      'DRAFT',
      'SUBMITTED',
      'IN_BATCH',
      'RETURNED',
      'APPROVED',
      'PARTIALLY_APPROVED',
      'REJECTED',
      'SETTLED',
      'CANCELLED',
    ];
    const status = statuses.find((value) => value === raw['status']);
    const cursor =
      typeof raw['cursor'] === 'string' &&
      raw['cursor'].length <= 8192 &&
      /^[A-Za-z0-9_.-]+$/.test(raw['cursor'])
        ? raw['cursor']
        : undefined;
    return {
      ...(status ? { status } : {}),
      ...(cursor ? { cursor } : {}),
      ...recordFilterSearch(raw),
    };
  },
  component: guarded('invoices', InvoiceListPage),
});
const invoiceNewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/invoices/new',
  validateSearch: billingSearch,
  component: guarded('invoiceNew', InvoiceNewPage),
});
const invoiceRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/invoices/$invoiceId',
  validateSearch: billingSearch,
  component: guarded('invoices', InvoicePage),
});
const batchesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/batches',
  component: guarded('batches', BatchListPage),
});
const batchNewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/batches/new',
  component: guarded('batchNew', BatchNewPage),
});
const batchRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/batches/$batchId',
  component: guarded('batches', BatchPage),
});
const statementRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/billing/statement',
  component: guarded('statement', StatementPage),
});
const routeTree = rootRoute.addChildren([
  loginRoute,
  tenantRoute,
  passwordRoute,
  appChooserRoute,
  appRoute.addChildren([
    homeRoute,
    myRequestsRoute,
    requestRoute,
    eligibilityRoute,
    casesRoute,
    caseOpenRoute,
    caseRoute,
    reportRoute,
    stayRoute,
    claimsRoute,
    claimNewRoute,
    claimRoute,
    inventoryRoute,
    deskRoute,
    earningsRoute,
    invoicesRoute,
    invoiceNewRoute,
    invoiceRoute,
    batchesRoute,
    batchNewRoute,
    batchRoute,
    statementRoute,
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
    <ServicesProvider services={services}>
      <QueryClientProvider client={services.queryClient}>
        <SessionProvider store={services.store}>
          <ToastProvider>
            <RouterProvider router={router} />
          </ToastProvider>
        </SessionProvider>
      </QueryClientProvider>
    </ServicesProvider>
  );
}
