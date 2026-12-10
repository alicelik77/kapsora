import { useEffect, useRef, useState, type HTMLAttributes, type ReactNode } from 'react';
import { AppIcon } from './AppIcon';
import { cn } from './cn';

export interface AppShellProps {
  /** Top bar: brand, tenant badge, user menu. */
  header: ReactNode;
  /** Side navigation: a sidebar from `md` up, a drawer below it; optional for the member PWA. */
  nav?: ReactNode;
  children: ReactNode;
  skipLinkLabel?: string;
  /** Accessible name of the drawer toggle shown below `md`. */
  menuLabel?: string;
  /** Accent stripe colour (tenant colour) shown under the header. */
  accent?: string;
}

/**
 * Application frame: skip link, header, navigation, main landmark. From `md` up the
 * navigation is a sidebar; below it the same navigation is a drawer opened from the
 * header, so no viewport is left without a way to move. Escape and the backdrop close it.
 */
export function AppShell({
  header,
  nav,
  children,
  skipLinkLabel = 'İçeriğe geç',
  menuLabel = 'Menü',
  accent,
}: AppShellProps) {
  const [open, setOpen] = useState(false);
  const toggleRef = useRef<HTMLButtonElement>(null);
  const drawerRef = useRef<HTMLElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
        return;
      }
      if (e.key !== 'Tab' || !drawerRef.current) return;
      const focusable = Array.from(
        drawerRef.current.querySelectorAll<HTMLElement>(
          'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])',
        ),
      );
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last?.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first?.focus();
      }
    };
    const previousOverflow = document.body.style.overflow;
    const toggle = toggleRef.current;
    document.body.style.overflow = 'hidden';
    closeRef.current?.focus();
    window.addEventListener('keydown', onKey);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener('keydown', onKey);
      toggle?.focus();
    };
  }, [open]);

  useEffect(() => {
    if (!open || !window.matchMedia) return undefined;
    const desktop = window.matchMedia('(min-width: 768px)');
    const closeOnDesktop = () => {
      if (desktop.matches) setOpen(false);
    };
    desktop.addEventListener('change', closeOnDesktop);
    closeOnDesktop();
    return () => desktop.removeEventListener('change', closeOnDesktop);
  }, [open]);

  return (
    <div className="bg-surface text-fg flex min-h-dvh flex-col">
      <a
        href="#main"
        className="bg-primary text-primary-fg sr-only z-50 rounded px-3 py-2 focus:not-sr-only focus:absolute focus:top-2 focus:left-2"
      >
        {skipLinkLabel}
      </a>
      <header
        className="bg-surface-raised border-line sticky top-0 z-30 min-h-16 border-b shadow-[0_1px_2px_rgb(16_36_62_/_0.03)]"
        style={accent ? { boxShadow: `inset 0 -3px 0 ${accent}` } : undefined}
      >
        <div className="flex min-h-16 items-center">
          {nav ? (
            <button
              ref={toggleRef}
              type="button"
              className="text-fg hover:bg-surface-sunken ml-3 inline-flex size-10 items-center justify-center rounded-lg md:hidden"
              aria-label={menuLabel}
              aria-expanded={open}
              aria-controls="app-drawer"
              data-tour="navigation-toggle"
              onClick={() => setOpen((v) => !v)}
            >
              <AppIcon name={open ? 'close' : 'menu'} />
            </button>
          ) : null}
          <div className="min-w-0 flex-1">{header}</div>
        </div>
      </header>
      <div className="flex min-w-0 flex-1 items-stretch">
        {nav ? (
          <aside className="bg-nav text-nav-fg sticky top-16 hidden h-[calc(100dvh-4rem)] w-64 shrink-0 overflow-y-auto border-r border-white/10 md:block">
            {nav}
          </aside>
        ) : null}
        {nav && open ? (
          <div className="fixed inset-0 z-40 md:hidden" role="presentation">
            <button
              type="button"
              className="absolute inset-0 bg-slate-950/65"
              aria-label={menuLabel}
              onClick={() => setOpen(false)}
            />
            <aside
              ref={drawerRef}
              id="app-drawer"
              role="dialog"
              aria-modal="true"
              aria-label={menuLabel}
              className="bg-nav text-nav-fg absolute inset-y-0 left-0 flex w-72 max-w-[85vw] flex-col overflow-y-auto shadow-2xl"
              onClick={(e) => {
                // A choice made in the drawer closes it; the link itself still navigates.
                if ((e.target as HTMLElement).closest('a')) setOpen(false);
              }}
            >
              <div className="flex h-16 shrink-0 items-center justify-end border-b border-white/10 px-4">
                <button
                  ref={closeRef}
                  type="button"
                  className="text-nav-fg hover:bg-nav-active inline-flex size-10 items-center justify-center rounded-lg"
                  aria-label={menuLabel}
                  onClick={() => setOpen(false)}
                >
                  <AppIcon name="close" />
                </button>
              </div>
              {nav}
            </aside>
          </div>
        ) : null}
        <main id="main" tabIndex={-1} className="min-w-0 flex-1 px-4 py-6 sm:px-6 lg:px-8 lg:py-8">
          {children}
        </main>
      </div>
    </div>
  );
}

export interface PageHeaderProps {
  title: string;
  description?: string | undefined;
  actions?: ReactNode | undefined;
  breadcrumb?: ReactNode | undefined;
}

/** Page title block with optional breadcrumb and actions. */
export function PageHeader({ title, description, actions, breadcrumb }: PageHeaderProps) {
  return (
    <div className="mb-7">
      {breadcrumb}
      <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
        <div className="min-w-0">
          <h1 className="text-[clamp(1.65rem,2.3vw,2.15rem)] leading-tight font-semibold tracking-tight text-balance">
            {title}
          </h1>
          {description ? (
            <p className="text-fg-muted mt-2 max-w-3xl text-sm leading-6">{description}</p>
          ) : null}
        </div>
        {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
      </div>
    </div>
  );
}

export interface BreadcrumbItem {
  label: string;
  href?: string;
  /** Provided by the app so links go through the router. */
  render?: (label: string) => ReactNode;
}

export function Breadcrumb({
  items,
  ariaLabel = 'Gezinti yolu',
}: {
  items: BreadcrumbItem[];
  ariaLabel?: string;
}) {
  return (
    <nav aria-label={ariaLabel} className="text-fg-muted mb-3 text-xs font-medium">
      <ol className="flex flex-wrap items-center gap-2">
        {items.map((item, i) => {
          const last = i === items.length - 1;
          return (
            <li key={`${item.label}-${i}`} className="flex items-center gap-2">
              {item.render ? (
                item.render(item.label)
              ) : (
                <span aria-current={last ? 'page' : undefined}>{item.label}</span>
              )}
              {!last ? (
                <span className="text-fg-subtle" aria-hidden="true">
                  /
                </span>
              ) : null}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

export function Card({
  children,
  className,
  ...rest
}: HTMLAttributes<HTMLElement> & { children: ReactNode }) {
  return (
    <section
      {...rest}
      className={cn(
        'bg-surface-raised border-line shadow-card min-w-0 rounded-xl border p-5 md:p-6',
        className,
      )}
    >
      {children}
    </section>
  );
}
