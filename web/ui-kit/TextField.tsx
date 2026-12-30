import { useId, type InputHTMLAttributes } from 'react';

export interface TextFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string;
  hint?: string;
  /** Something above it already says the label, so only screen readers get it. */
  hideLabel?: boolean;
}

export function TextField({ label, error, hint, hideLabel, className = '', ...props }: TextFieldProps) {
  const id = useId();

  return (
    <div className="space-y-1.5 text-start">
      <label htmlFor={id} className={hideLabel ? 'sr-only' : 'block text-sm font-medium'}>
        {label}
      </label>
      <input
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error` : hint ? `${id}-hint` : undefined}
        className={`w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)] ${className}`}
        {...props}
      />
      {hint && !error && (
        <p id={`${id}-hint`} className="text-xs text-[var(--text-secondary)]">
          {hint}
        </p>
      )}
      {error && (
        <p id={`${id}-error`} className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </div>
  );
}
