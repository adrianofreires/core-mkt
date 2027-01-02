import type { ReactNode } from 'react';

const DOTS = {
  /** It works. */
  positive: 'bg-[var(--status-positive)]',
  /** It works, but something needs attention. */
  warning: 'bg-[var(--status-warning)]',
  /** It stopped, and somebody has to act. */
  danger: 'bg-[var(--status-danger)]',
  /** It is off, or nobody set it up. */
  neutral: 'bg-[var(--text-tertiary)]',
};

export type StatusTone = keyof typeof DOTS;

export interface StatusProps {
  tone: StatusTone;
  /** The state in words: the color is never the only sign of it. */
  children: ReactNode;
}

/** How a connection with something outside is, such as a payment service: a dot and its name (EM-156). */
export function Status({ tone, children }: StatusProps) {
  return (
    <span className="inline-flex items-center gap-2 text-sm font-medium text-[var(--text-primary)]">
      <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${DOTS[tone]}`} />
      {children}
    </span>
  );
}
