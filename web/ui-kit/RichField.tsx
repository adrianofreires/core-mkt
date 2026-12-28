import { Suspense, lazy } from 'react';

const RichEditor = lazy(() => import('./RichEditor'));

export interface RichFieldProps {
  label: string;
  /** Leaves the label only for screen readers, when a title above says the same. */
  labelHidden?: boolean;
  /** Where the editor starts. It keeps its own text after that. */
  value: string;
  hint?: string;
  error?: string;
  autoFocus?: boolean;
  onChange: (html: string) => void;
}

/**
 * A field for a rich text. Its value is the HTML that sdk.Rich describes, which belongs to no editor:
 * RichEditor is the only file that knows which one this is.
 */
export function RichField({ label, labelHidden = false, hint, error, ...editor }: RichFieldProps) {
  return (
    <div className="space-y-1.5 text-start">
      {!labelHidden && <span className="block text-sm font-medium">{label}</span>}
      <Suspense
        fallback={<div className="h-44 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)]" />}
      >
        <RichEditor label={label} {...editor} />
      </Suspense>
      {hint && !error && <p className="text-xs text-[var(--text-secondary)]">{hint}</p>}
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </div>
  );
}
