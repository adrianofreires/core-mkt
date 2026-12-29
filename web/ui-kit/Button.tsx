import type { ButtonHTMLAttributes } from 'react';

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** A screen has at most one primary button, and danger is only for the final dialog (docs/design-system.md). */
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger';
}

const VARIANTS = {
  primary: '[background:var(--accent-fill)] text-[var(--accent-on-fill)] hover:opacity-90',
  secondary: 'border border-[var(--border-strong)] bg-[var(--surface-base)] hover:bg-[var(--surface-subtle)]',
  ghost: 'text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]',
  danger: 'bg-[var(--status-danger)] text-[var(--surface-base)] hover:opacity-90',
};

export function Button({ variant = 'secondary', type = 'button', className = '', ...props }: ButtonProps) {
  return (
    <button
      type={type}
      className={`inline-flex items-center justify-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)] disabled:opacity-50 ${VARIANTS[variant]} ${className}`}
      {...props}
    />
  );
}
