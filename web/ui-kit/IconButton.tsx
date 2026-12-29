import type { ButtonHTMLAttributes, ReactNode } from 'react';

interface TooltipProps {
  side: 'start' | 'end';
  /** For an icon at the top of the screen or of a panel, which would cut a text above it. */
  below?: boolean;
  children: ReactNode;
}

/** The text of an icon, on hover and on focus. Phones have no hover, so there the text must show anyway. */
export function Tooltip({ side, below = false, children }: TooltipProps) {
  return (
    <span
      aria-hidden="true"
      className={`pointer-events-none absolute z-20 rounded-md bg-[var(--text-primary)] px-2 py-1 text-xs font-normal whitespace-nowrap text-[var(--surface-base)] opacity-0 transition-opacity group-hover/tip:opacity-100 group-has-[:focus-visible]/tip:opacity-100 max-lg:hidden ${below ? 'top-full mt-1' : 'bottom-full mb-1'} ${side === 'start' ? 'start-0' : 'end-0'}`}
    >
      {children}
    </span>
  );
}

export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  label: string;
  /** Shows the label under the button: see Tooltip. */
  below?: boolean;
  children: ReactNode;
}

/** A button that has only an icon. Its label shows on hover and on focus. */
export function IconButton({ label, below, children, className = '', ...props }: IconButtonProps) {
  return (
    <span className={`group/tip relative inline-flex ${className}`}>
      <button
        type="button"
        aria-label={label}
        className="inline-flex size-8 items-center justify-center rounded-md text-[var(--text-secondary)] hover:bg-[var(--surface-canvas)] hover:text-[var(--text-primary)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-lg:size-10"
        {...props}
      >
        {children}
      </button>
      {!props['aria-expanded'] && (
        <Tooltip side="end" below={below}>
          {label}
        </Tooltip>
      )}
    </span>
  );
}
