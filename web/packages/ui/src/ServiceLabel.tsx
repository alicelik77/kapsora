import type { ReactNode } from 'react';

import { cn } from './cn';

/**
 * A catalogue service as a person reads it: the name first, the code beside it in muted
 * monospace, so "Fizik tedavi seansı PHYSIO_SESSION" is both readable and traceable. The name
 * comes on the wire with the record where the server has it; `pending` is a name still being
 * looked up ("…"), and a service with neither name nor code reads as `fallback`, never as an id.
 */
export function ServiceLabel({
  name,
  code,
  pending = false,
  fallback = '—',
  className,
}: {
  name?: string | null | undefined;
  code?: string | null | undefined;
  pending?: boolean;
  fallback?: ReactNode;
  className?: string;
}) {
  if (name) {
    return (
      <span className={className}>
        <span>{name}</span>
        {code ? (
          <>
            {' '}
            <code className="text-fg-muted font-mono text-xs">{code}</code>
          </>
        ) : null}
      </span>
    );
  }
  if (pending) return <span className={className}>…</span>;
  if (code) return <code className={cn('font-mono text-xs', className)}>{code}</code>;
  return <span className={className}>{fallback}</span>;
}
