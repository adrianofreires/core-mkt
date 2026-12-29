import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react';
import { SQUARE } from './AgencyShell';

interface BarButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  label: string;
  /** The key that does the same. */
  shortcut?: string;
  ref?: Ref<HTMLButtonElement>;
  children: ReactNode;
}

/** A button of the top bar that has only an icon. Its name shows below it, on hover and on focus. */
export function BarButton({ label, shortcut, children, ...props }: BarButtonProps) {
  return (
    <span className="group/tip relative inline-flex">
      <button
        type="button"
        aria-label={label}
        aria-keyshortcuts={shortcut?.toLowerCase()}
        className={SQUARE}
        {...props}
      >
        {children}
      </button>
      {!props['aria-expanded'] && (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute end-0 top-full z-30 mt-1 flex max-w-72 items-center gap-2 rounded-md bg-[var(--text-primary)] px-2 py-1 text-xs whitespace-nowrap text-[var(--surface-base)] opacity-0 group-hover/tip:opacity-100 group-has-[:focus-visible]/tip:opacity-100 max-md:hidden"
        >
          <span className="truncate">{label}</span>
          {shortcut && <span className="font-mono">{shortcut}</span>}
        </span>
      )}
    </span>
  );
}
