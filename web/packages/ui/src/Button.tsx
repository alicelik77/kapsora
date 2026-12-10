import { forwardRef, type ButtonHTMLAttributes } from 'react';
import { cn } from './cn';
import { Spinner } from './Spinner';

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
export type ButtonSize = 'sm' | 'md';

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  /** Shows a spinner and disables the button; the label stays for screen readers. */
  loading?: boolean;
}

const variants: Record<ButtonVariant, string> = {
  primary:
    'border-primary bg-primary text-primary-fg shadow-sm hover:bg-primary-strong hover:border-primary-strong',
  secondary:
    'border-line-strong bg-surface-raised text-fg shadow-sm hover:border-primary/50 hover:bg-surface-sunken',
  ghost: 'border-transparent bg-transparent text-fg hover:bg-surface-sunken',
  danger: 'border-danger bg-danger text-primary-fg shadow-sm hover:brightness-90',
};

const sizes: Record<ButtonSize, string> = {
  sm: 'min-h-9 px-3 text-sm',
  md: 'min-h-10 px-4 text-sm',
};

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  {
    variant = 'primary',
    size = 'md',
    loading = false,
    className,
    children,
    disabled,
    type = 'button',
    ...rest
  },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={cn(
        'inline-flex items-center justify-center gap-2 rounded-lg border font-semibold whitespace-nowrap transition-[background-color,border-color,box-shadow,filter] duration-150',
        'disabled:cursor-not-allowed disabled:opacity-60',
        variants[variant],
        sizes[size],
        className,
      )}
      {...rest}
    >
      {loading ? <Spinner className="size-4" /> : null}
      {children}
    </button>
  );
});
