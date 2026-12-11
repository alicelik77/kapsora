import type {
  HTMLAttributes,
  TableHTMLAttributes,
  TdHTMLAttributes,
  ThHTMLAttributes,
} from 'react';
import { cn } from './cn';

/**
 * Table primitives; data wiring (TanStack Table) stays in the app.
 *
 * `compact` narrows the cells' side padding from 16px to 12px. It is for a money-dense table —
 * five or more amount columns, or a row action at the end — that would otherwise need its own
 * horizontal scroll on a 1366px laptop (DESIGN.md, Layout).
 */
export function Table({
  className,
  compact,
  ...rest
}: TableHTMLAttributes<HTMLTableElement> & { compact?: boolean }) {
  return (
    <div className="border-line bg-surface-raised relative max-w-full overflow-x-auto rounded-xl border">
      {/* The descendant selectors outrank the cells' own px-4 inside the utilities layer. */}
      <table className={cn('k-table', compact && '[&_td]:px-3 [&_th]:px-3', className)} {...rest} />
    </div>
  );
}

export function THead(props: HTMLAttributes<HTMLTableSectionElement>) {
  return <thead {...props} />;
}

export function TBody(props: HTMLAttributes<HTMLTableSectionElement>) {
  return <tbody {...props} />;
}

export function TR({
  clickable,
  className,
  ...rest
}: HTMLAttributes<HTMLTableRowElement> & { clickable?: boolean }) {
  return (
    <tr
      data-clickable={clickable ? 'true' : undefined}
      tabIndex={clickable ? 0 : undefined}
      className={cn(
        'transition-colors hover:bg-primary-soft/45 aria-selected:bg-primary-soft/65 data-[clickable=true]:cursor-pointer [&:last-child>td]:border-b-0',
        className,
      )}
      {...rest}
    />
  );
}

export function TH({ className, ...rest }: ThHTMLAttributes<HTMLTableCellElement>) {
  return (
    <th
      scope="col"
      className={cn(
        'bg-surface-sunken/65 text-fg-muted border-line border-b px-4 py-3 text-left text-xs leading-4 font-semibold tracking-[0.08em] whitespace-nowrap uppercase',
        className,
      )}
      {...rest}
    />
  );
}

export function TD({ className, ...rest }: TdHTMLAttributes<HTMLTableCellElement>) {
  return (
    <td
      className={cn('border-line border-b px-4 py-3 align-middle leading-5', className)}
      {...rest}
    />
  );
}
