import { forwardRef, type InputHTMLAttributes, type TextareaHTMLAttributes } from 'react';
import { cn } from './cn';

const base =
  'w-full rounded-lg border bg-surface-raised px-3.5 text-sm text-fg shadow-[0_1px_1px_rgb(16_36_62_/_0.025)] placeholder:text-fg-subtle ' +
  'transition-[border-color,box-shadow] duration-150 focus-visible:border-primary ' +
  'disabled:cursor-not-allowed disabled:opacity-60 aria-invalid:border-danger';

export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  invalid?: boolean;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input(
  { className, invalid, ...rest },
  ref,
) {
  return (
    <input
      ref={ref}
      aria-invalid={invalid || rest['aria-invalid'] || undefined}
      className={cn(base, 'h-10 border-line-strong', className)}
      {...rest}
    />
  );
});

export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  invalid?: boolean;
}

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea(
  { className, invalid, ...rest },
  ref,
) {
  return (
    <textarea
      ref={ref}
      aria-invalid={invalid || rest['aria-invalid'] || undefined}
      className={cn(base, 'min-h-28 border-line-strong py-2.5', className)}
      {...rest}
    />
  );
});
