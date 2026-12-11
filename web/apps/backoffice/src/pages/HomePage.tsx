import { usePermission, useSession } from '@kapsora/auth';
import { useTranslation } from '@kapsora/i18n';
import { AppIcon } from '@kapsora/ui';
import { Link } from '@tanstack/react-router';
import { Dashboard } from '../billing/Dashboard';
import { groupedNavEntries, visibleNavEntries } from '../nav';
import { presentationCopy } from '../presentationCopy';
import { homeTasks } from './homeTasks';

export function HomePage() {
  const { t, i18n } = useTranslation();
  const copy = presentationCopy(i18n.language);
  const active = useSession((s) => s.activeTenant);
  const canReadReports = usePermission('report.read');
  const entries = visibleNavEntries(
    active?.permissions ?? [],
    active?.canReadTenantUsers === true,
    active?.canManageTenantRoles === true,
    active?.canReadTenantSettings === true,
    active?.canReadHealthFinancePolicy === true,
  ).filter((entry) => entry.implemented && entry.key !== 'home');
  const featured = homeTasks(entries, active?.permissions ?? []);
  const featuredKeys = new Set(featured.map((task) => task.entry.key));
  const directory = groupedNavEntries(entries)
    .map((group) => ({
      ...group,
      entries: group.entries.filter((entry) => !featuredKeys.has(entry.key)),
    }))
    .filter((group) => group.entries.length > 0);

  return (
    <div className="mx-auto max-w-7xl space-y-8">
      <header>
        <h1 className="text-fg text-2xl font-semibold tracking-tight sm:text-3xl">
          {copy.greeting}
        </h1>
      </header>

      {featured.length > 0 ? (
        <section aria-labelledby="home-priority-heading">
          <h2 id="home-priority-heading" className="text-fg mb-3 text-sm font-semibold">
            {copy.priority}
          </h2>
          <div className="grid gap-3 md:grid-cols-3">
            {featured.map(({ entry, copyKey }, index) => {
              const taskCopy = copy.tasks[copyKey];
              const primary = index === 0;
              const title = copyKey === 'openArea' ? t(entry.labelKey) : taskCopy.title;
              return (
                <Link
                  key={entry.key}
                  to={entry.path}
                  search={
                    copyKey === 'reviewMedicalClaims'
                      ? { status: 'PENDING_MEDICAL' }
                      : copyKey === 'reviewFinancialClaims'
                        ? { status: 'PENDING_FINANCIAL' }
                        : {}
                  }
                  data-tour={`home-${entry.key}`}
                  className={`group flex items-center gap-3 rounded-xl border p-4 transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:p-5 ${primary ? 'border-primary bg-primary text-primary-fg hover:bg-primary-strong' : 'border-line bg-surface-raised text-fg hover:border-primary/50'}`}
                >
                  <AppIcon
                    name={entry.key}
                    className={`size-5 shrink-0 ${primary ? '' : 'text-primary'}`}
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block font-semibold">{title}</span>
                    <span
                      className={`mt-1 block text-sm ${primary ? 'text-primary-fg' : 'text-fg-muted'}`}
                    >
                      {taskCopy.purpose}
                    </span>
                  </span>
                  <span className="shrink-0" aria-hidden="true">
                    →
                  </span>
                </Link>
              );
            })}
          </div>
        </section>
      ) : (
        <p className="text-fg-muted text-sm">{copy.noTasks}</p>
      )}

      {canReadReports ? <Dashboard /> : null}

      <section aria-labelledby="home-directory-heading" className="border-line border-t pt-6">
        <div className="mb-4">
          <h2 id="home-directory-heading" className="text-fg text-base font-semibold">
            {copy.directory}
          </h2>
        </div>
        <div className="grid gap-5 md:grid-cols-2 xl:grid-cols-4">
          {directory.map((group) => (
            <div key={group.key}>
              <h3 className="text-fg-muted mb-2 text-xs font-semibold tracking-wide uppercase">
                {copy.sections[group.key]}
              </h3>
              <ul className="space-y-0.5">
                {group.entries.map((entry) => (
                  <li key={entry.key}>
                    <Link
                      to={entry.path}
                      data-tour={`home-${entry.key}`}
                      className="text-fg hover:bg-surface-raised hover:text-primary flex items-center gap-2 rounded-md px-2 py-1.5 text-sm transition-colors"
                    >
                      <AppIcon name={entry.key} className="text-fg-muted size-4 shrink-0" />
                      {entry.key === 'claims' ? copy.claimsLabel : t(entry.labelKey)}
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
        <Link
          to="/profile"
          data-tour="home-profile"
          className="text-fg hover:bg-surface-raised hover:text-primary mt-5 inline-flex items-center gap-2 rounded-md px-2 py-1.5 text-sm"
        >
          <AppIcon name="profile" className="text-fg-muted size-4" />
          {copy.profile}
        </Link>
      </section>
    </div>
  );
}
