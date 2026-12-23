import type { ReactNode } from 'react';

export interface NoticeProps {
  tone: 'positive' | 'warning' | 'danger';
  children: ReactNode;
}

const TONES = {
  positive: 'bg-[var(--status-positive-soft)] text-[var(--status-positive)]',
  warning: 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]',
  danger: 'bg-[var(--status-danger-soft)] text-[var(--status-danger)]',
};

/** A message about the whole form or page. Screen readers announce it. */
export function Notice({ tone, children }: NoticeProps) {
  return (
    <p
      role={tone === 'danger' ? 'alert' : 'status'}
      className={`rounded-md px-3 py-2 text-start text-sm ${TONES[tone]}`}
    >
      {children}
    </p>
  );
}
