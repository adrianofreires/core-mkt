import type { ReactNode } from 'react';
import { IconLock } from '../icons';

export interface GuestViewShellProps {
  agencyName: string;
  scopeLabel: string;
  expiresLabel: string;
  pageTitle: string;
  pageSubtitle?: string;
  children: ReactNode;
}

/**
 * Official Guest View Shell (ADR-01 / ADR-04 / docs/design-system.md).
 * - Minimal, zero-navigation chrome for external /g/* approvals and shared deliverables.
 * - Rendered only after human POST confirmation (+ optional OTP) past the anti-unfurling gate.
 */
export function GuestViewShell({
  agencyName,
  scopeLabel,
  expiresLabel,
  pageTitle,
  pageSubtitle,
  children,
}: GuestViewShellProps) {
  return (
    <div className="min-h-screen bg-[var(--surface-canvas)] text-[var(--text-primary)] flex flex-col">
      <header className="px-6 py-4 border-b border-[var(--border-subtle)] bg-[var(--surface-base)]">
        <div className="max-w-3xl mx-auto flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <span
              className="h-7 w-7 rounded-md bg-[var(--accent-solid)] text-[var(--accent-on-solid)] inline-flex items-center justify-center text-xs font-semibold"
              aria-hidden="true"
            >
              {agencyName.slice(0, 2).toUpperCase()}
            </span>
            <span className="text-sm font-semibold">{agencyName}</span>
          </div>

          <div className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)]">
            <IconLock className="h-3.5 w-3.5 text-[var(--text-tertiary)]" />
            <span>{scopeLabel}</span>
            <span aria-hidden="true">·</span>
            <span className="font-mono tabular-nums text-[var(--text-tertiary)]">{expiresLabel}</span>
          </div>
        </div>
      </header>

      <main className="flex-1 px-6 py-8">
        <div className="max-w-3xl mx-auto space-y-6">
          <div className="text-start">
            <h1 className="text-xl font-semibold tracking-tight">{pageTitle}</h1>
            {pageSubtitle && (
              <p className="mt-1 text-sm text-[var(--text-secondary)]">{pageSubtitle}</p>
            )}
          </div>
          {children}
        </div>
      </main>

      <footer className="px-6 py-4 border-t border-[var(--border-subtle)] text-center text-xs text-[var(--text-tertiary)]">
        Scoped external link · No account required · Protected by Core MKT
      </footer>
    </div>
  );
}
