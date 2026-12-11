import type { ReactNode } from 'react';
import { cn } from './cn';

/** A small, consistent icon set for application navigation and common actions. */
const glyphs: Record<string, ReactNode> = {
  home: (
    <>
      <path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V10Z" />
      <path d="M9 21v-7h6v7" />
    </>
  ),
  people: (
    <>
      <circle cx="9" cy="8" r="3" />
      <path d="M3.5 20v-2a5.5 5.5 0 0 1 11 0v2H3.5ZM17 5a3 3 0 0 1 0 6M17 14a4 4 0 0 1 3.5 4v2" />
    </>
  ),
  wallet: (
    <>
      <path d="M20 8V6a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-2" />
      <path d="M20 8h-5a4 4 0 0 0 0 8h5a1 1 0 0 0 1-1V9a1 1 0 0 0-1-1ZM16 12h.01" />
    </>
  ),
  programs: (
    <>
      <rect x="4" y="4" width="16" height="16" rx="2" />
      <path d="M8 9h8M8 13h8M8 17h5" />
    </>
  ),
  billing: (
    <>
      <path d="M5 3h14v18l-3-2-4 2-4-2-3 2V3Z" />
      <path d="M9 8h6M9 12h6M9 16h3" />
    </>
  ),
  worklist: (
    <>
      <rect x="4" y="4" width="16" height="17" rx="2" />
      <path d="M8 3v3M16 3v3M4 9h16M8 14h3M8 17h6" />
    </>
  ),
  requests: (
    <>
      <path d="M5 4h11l3 3v13H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Z" />
      <path d="M16 4v4h3M8 13h8M8 17h5" />
    </>
  ),
  health: (
    <>
      <path d="M12 21s-8-4.7-8-11a4.5 4.5 0 0 1 8-2.8A4.5 4.5 0 0 1 20 10c0 6.3-8 11-8 11Z" />
      <path d="M8 12h2l1.2-2.5L13 15l1.3-3H16" />
    </>
  ),
  'medical-reports': (
    <>
      <path d="M7 3h8l4 4v13a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V5a2 2 0 0 1 2-2Z" />
      <path d="M15 3v5h4M9 14h6M12 11v6" />
    </>
  ),
  lodging: (
    <>
      <path d="M3 20V5h18v15M3 11h18M7 20v-5h4v5M15 15h2M7 8h2M15 8h2M2 20h20" />
    </>
  ),
  claims: (
    <>
      <path d="M6 3h12v18H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z" />
      <path d="M8 8h8M8 12h8M8 16h5" />
    </>
  ),
  reports: (
    <>
      <path d="M4 20V4M4 20h17M8 16v-5M13 16V7M18 16v-8" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="m10 3-.4 2-1.7.8-1.7-1.1-2.1 2.1 1.1 1.7L4.4 10 2.5 10v4l1.9.4.8 1.7-1.1 1.7 2.1 2.1 1.7-1.1 1.7.8.4 1.9h4l.4-1.9 1.7-.8 1.7 1.1 2.1-2.1-1.1-1.7.8-1.7 1.9-.4v-4l-1.9-.4-.8-1.7 1.1-1.7-2.1-2.1-1.7 1.1-1.7-.8L14 3h-4Z" />
    </>
  ),
  catalog: (
    <>
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v17H6.5A2.5 2.5 0 0 1 4 17.5v-12ZM4 17.5A2.5 2.5 0 0 1 6.5 15H20M9 7h7M9 10h5" />
    </>
  ),
  providers: (
    <>
      <path d="M3 20V8l9-5 9 5v12H3ZM9 20v-6h6v6M7 10h1M16 10h1" />
    </>
  ),
  organizations: (
    <>
      <path d="M4 21V7l8-4 8 4v14H4ZM9 21v-6h6v6M8 9h1M15 9h1M8 12h1M15 12h1" />
    </>
  ),
  search: (
    <>
      <circle cx="10.5" cy="10.5" r="6.5" />
      <path d="m16 16 5 5" />
    </>
  ),
  'arrow-right': <path d="M4 12h16m-7-7 7 7-7 7" />,
  profile: (
    <>
      <circle cx="12" cy="8" r="4" />
      <path d="M4 21a8 8 0 0 1 16 0" />
    </>
  ),
  shield: (
    <>
      <path d="m12 2 8 3v6c0 5-3.5 8.5-8 11-4.5-2.5-8-6-8-11V5l8-3Z" />
      <path d="m9 12 2 2 4-4" />
    </>
  ),
  bell: (
    <>
      <path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9ZM10 21h4" />
    </>
  ),
  menu: <path d="M4 6h16M4 12h16M4 18h16" />,
  close: <path d="M5 5l14 14M19 5 5 19" />,
  grid: (
    <>
      <rect x="4" y="4" width="7" height="7" rx="1" />
      <rect x="13" y="4" width="7" height="7" rx="1" />
      <rect x="4" y="13" width="7" height="7" rx="1" />
      <rect x="13" y="13" width="7" height="7" rx="1" />
    </>
  ),
};

const aliases: Record<string, string> = {
  admin: 'settings',
  wallet: 'wallet',
  wallets: 'wallet',
  members: 'people',
  users: 'people',
  plans: 'programs',
  program: 'programs',
  invoices: 'billing',
  finance: 'billing',
  queue: 'worklist',
  tasks: 'worklist',
  request: 'requests',
  'new-request': 'requests',
  'my-requests': 'worklist',
  eligibility: 'shield',
  cases: 'health',
  inventory: 'catalog',
  desk: 'worklist',
  bookings: 'lodging',
  reimbursements: 'wallet',
  adjustments: 'wallet',
  imports: 'requests',
  'code-systems': 'catalog',
  contracts: 'programs',
  rules: 'shield',
  pricing: 'billing',
  notifications: 'bell',
  'tenant-settings': 'settings',
  'health-finance-policy': 'shield',
  'role-changes': 'people',
  medicalreports: 'medical-reports',
  accommodation: 'lodging',
  claim: 'claims',
  report: 'reports',
  provider: 'providers',
  organization: 'organizations',
  arrowright: 'arrow-right',
  account: 'profile',
  security: 'shield',
};

export interface AppIconProps {
  name: string;
  className?: string;
}

export function AppIcon({ name, className }: AppIconProps) {
  const key = name.replace(/([a-z])([A-Z])/g, '$1-$2').toLowerCase();
  const glyph = glyphs[key] ?? glyphs[aliases[key] ?? 'grid'];

  return (
    <svg
      aria-hidden="true"
      focusable="false"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={cn('size-5 shrink-0', className)}
    >
      {glyph}
    </svg>
  );
}
