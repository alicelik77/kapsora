import type { HTMLAttributes, ReactNode } from 'react';
import { cn } from './cn';

export type BadgeTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger';

const tones: Record<BadgeTone, string> = {
  neutral: 'bg-surface-sunken/75 text-fg-muted border-line',
  info: 'bg-info-soft text-info border-info/25',
  success: 'bg-success-soft text-success border-success/25',
  warning: 'bg-warning-soft text-warning border-warning/25',
  danger: 'bg-danger-soft text-danger border-danger/25',
};

/**
 * A status word. Everything a span accepts passes through — a `data-testid`, a `title` —
 * so a screen can name the badge it asserts on without wrapping it.
 */
export function Badge({
  tone = 'neutral',
  children,
  className,
  ...rest
}: HTMLAttributes<HTMLSpanElement> & {
  tone?: BadgeTone;
  children: ReactNode;
}) {
  return (
    <span
      {...rest}
      className={cn(
        'inline-flex items-center rounded-full border px-2.5 py-1 text-xs leading-4 font-semibold whitespace-nowrap',
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}

/** Maps relationship/organization statuses to a tone. */
export function statusTone(status: string): BadgeTone {
  switch (status) {
    case 'ACTIVE':
      return 'success';
    case 'PENDING':
    case 'PROVISIONING':
      return 'info';
    case 'SUSPENDED':
      return 'warning';
    case 'TERMINATED':
    case 'CLOSED':
    case 'INACTIVE':
      return 'danger';
    default:
      return 'neutral';
  }
}
