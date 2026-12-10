import { useTranslation } from '@kapsora/i18n';

import type { AppKind } from './AppChooser';
import { cn } from './cn';

/** Which app an account works in; `both` is an account that works in two of them. */
export type DemoAccountApp = AppKind | 'both';

export interface DemoAccount {
  username: string;
  /** The display name the sample data gives the account. */
  name: string;
  /** What the account does, in a few words. The app is the group it sits under. */
  role: string;
  app: DemoAccountApp;
}

/** The password every demo account is seeded with (scripts/dev.ps1 seed-demo, the mock world). */
export const DEMO_PASSWORD = 'demo parola 2026 kapsora';

/**
 * Every demo account, whichever app it belongs to. The single sign-in sends each to its own
 * app, so every sign-in screen lists them all — grouped by the app, because five accounts that
 * each repeated "Yönetim paneli ·" said the same thing five times.
 */
export const DEMO_ACCOUNTS: DemoAccount[] = [
  {
    username: 'financial.reviewer',
    name: 'Fuat Mali Değerlendirici',
    role: 'İcmal, geri ödeme, mutabakat, dışa aktarım',
    app: 'backoffice',
  },
  {
    username: 'payer.approver',
    name: 'Pınar Ödeyici Onaylayıcı',
    role: 'Ödeme mutabakatı onayı ve ödeme kaydı',
    app: 'backoffice',
  },
  {
    username: 'admin.a',
    name: 'Ayşe Yönetici',
    role: 'Kurumlar, hak sahipleri, programlar, sözleşmeler',
    app: 'backoffice',
  },
  {
    username: 'doctor.a',
    name: 'Demet Tıbbi Değerlendirici',
    role: 'Tıbbi rapor ve başvuru incelemesi',
    app: 'backoffice',
  },
  {
    username: 'sponsor.hr',
    name: 'Selin İnsan Kaynakları',
    role: 'Çalışan görünümü, tanı görmeden',
    app: 'backoffice',
  },
  {
    username: 'billing.a',
    name: 'Burak Faturalama',
    role: 'Hakediş, fatura, icmal, cari ekstre',
    app: 'provider',
  },
  {
    username: 'provider.a',
    name: 'Pelin Sağlayıcı',
    role: 'Uygunluk sorgusu, talep, vaka',
    app: 'provider',
  },
  {
    username: 'reservation.a',
    name: 'Rezan Rezervasyon',
    role: 'Otel kontenjanı, gelen ve giden misafir',
    app: 'provider',
  },
  {
    username: 'member.a',
    name: 'Hak sahibi',
    role: 'Kalan haklar, konaklama, geri ödeme',
    app: 'member',
  },
  {
    username: 'staff.member',
    name: 'Deniz Çalışan',
    role: 'Tıbbi değerlendirici ve aynı zamanda üye',
    app: 'both',
  },
];

/** The groups, in the order the chooser names the apps; the pair last. */
const GROUPS: readonly DemoAccountApp[] = ['backoffice', 'provider', 'member', 'both'];

/** The groups with this screen's own app first: it is the one a person is here to sign in to. */
function groupsFor(app: DemoAccountApp | undefined): readonly DemoAccountApp[] {
  if (!app) return GROUPS;
  return [app, ...GROUPS.filter((group) => group !== app)];
}

/**
 * Sample accounts beside the sign-in form. Development supports one-click login;
 * an explicitly enabled hosted demo selects the username and asks for its password.
 * Ordinary deployments hide this chooser through the server's runtime capability.
 */
export function DemoAccounts({
  accounts,
  app,
  busy = false,
  passwordRequired = false,
  selectedUsername,
  onPick,
}: {
  accounts: DemoAccount[];
  /** The app whose sign-in screen this is; its group is listed first. */
  app?: DemoAccountApp;
  busy?: boolean;
  passwordRequired?: boolean;
  selectedUsername?: string | undefined;
  onPick: (username: string) => void;
}) {
  const { t } = useTranslation();
  const groups = groupsFor(app).filter((group) =>
    accounts.some((account) => account.app === group),
  );
  return (
    <section
      aria-labelledby="demo-accounts-heading"
      className="border-line rounded-2xl border bg-surface-raised p-4 shadow-card sm:p-6"
      data-testid="demo-accounts"
    >
      <h2 id="demo-accounts-heading" className="text-xl font-semibold tracking-tight sm:text-2xl">
        {t('auth.demoTitle')}
      </h2>
      <p className="text-fg-muted mt-2 text-sm leading-5">
        {t(passwordRequired ? 'auth.demoPasswordIntro' : 'auth.demoIntro')}
      </p>
      <div className="mt-4 grid items-start gap-5">
        {groups.map((group) => {
          const rows = accounts.filter((account) => account.app === group);
          return (
            <div key={group} className="@container min-w-0">
              <div className="border-line flex flex-wrap items-baseline gap-x-3 gap-y-1 border-b pb-2">
                <h3 className="text-fg text-sm font-semibold">{t(`auth.apps.${group}`)}</h3>
                {group === app ? (
                  <span className="text-primary text-xs font-medium">{t('auth.youAreHere')}</span>
                ) : null}
              </div>
              <ul className="mt-2 grid gap-2 @lg:grid-cols-2">
                {rows.map((account) => (
                  <li key={account.username}>
                    <button
                      type="button"
                      disabled={busy}
                      aria-pressed={
                        passwordRequired ? account.username === selectedUsername : undefined
                      }
                      onClick={() => onPick(account.username)}
                      className={cn(
                        'hover:border-primary hover:bg-surface-sunken focus-visible:outline-focus grid h-full min-h-14 w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-lg border px-3 py-2.5 text-left text-sm transition-colors focus-visible:outline-2 disabled:cursor-not-allowed disabled:opacity-60',
                        account.username === selectedUsername
                          ? 'border-primary bg-surface-sunken'
                          : 'border-line',
                      )}
                    >
                      <span className="min-w-0">
                        <span className="font-semibold">{account.name}</span>
                        <span className="text-fg-muted mt-0.5 block text-xs leading-4">
                          {account.role}
                        </span>
                        <span className="text-fg-muted mt-1 block font-mono text-xs break-all">
                          {account.username}
                        </span>
                      </span>
                      <span aria-hidden="true" className="text-primary text-base">
                        {account.username === selectedUsername ? '✓' : '→'}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          );
        })}
      </div>
    </section>
  );
}
