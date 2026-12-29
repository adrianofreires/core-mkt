import type { ReactNode } from 'react';
import { AgencyMark } from '../AgencyMark';
import { IconLock } from '../icons';
import { t } from '../i18n';

export interface GuestViewShellProps {
  agencyName: string;
  /** The address of its symbol, if it has one. */
  agencyLogo?: string;
  scopeLabel: string;
  expiresLabel: string;
  pageTitle: string;
  pageSubtitle?: string;
  /** For a page with more than a text, such as a piece and the comments about it. */
  wide?: boolean;
  /** Ends the visit, for a browser that others use. */
  onLeave?: () => void;
  children: ReactNode;
}

/**
 * Official Guest View Shell (ADR-01 / ADR-04 / docs/design-system.md).
 * - Minimal, zero-navigation chrome for external /g/* approvals and shared deliverables.
 * - Rendered only after human POST confirmation (+ optional OTP) past the anti-unfurling gate.
 */
export function GuestViewShell(props: GuestViewShellProps) {
  const { agencyName, agencyLogo, scopeLabel, expiresLabel, pageTitle, pageSubtitle, wide, onLeave, children } = props;
  const width = `mx-auto w-full ${wide ? 'max-w-6xl' : 'max-w-3xl'}`;

  return (
    <div className="flex min-h-screen flex-col bg-[var(--surface-canvas)] text-start text-[var(--text-primary)]">
      <header className="border-b border-[var(--border-subtle)] bg-[var(--surface-base)] px-4 py-3 sm:px-6">
        <div className={`flex flex-wrap items-center justify-between gap-x-6 gap-y-1 ${width}`}>
          <div className="flex min-w-0 items-center gap-2.5 text-sm font-semibold">
            <AgencyMark name={agencyName} image={agencyLogo} />
            <span className="truncate">{agencyName}</span>
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-xs text-[var(--text-secondary)]">
            <IconLock className="size-3.5 shrink-0" />
            <bdi className="truncate">{scopeLabel}</bdi>
            {expiresLabel && <span className="tabular-nums">· {expiresLabel}</span>}
            {onLeave && (
              <button
                type="button"
                onClick={onLeave}
                className="inline-flex min-h-8 items-center rounded px-1 underline underline-offset-4 hover:text-[var(--text-primary)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
              >
                {t('core.guest.leave')}
              </button>
            )}
          </div>
        </div>
      </header>
      <main className="flex-1 px-4 py-8 sm:px-6">
        <div className={`space-y-6 ${width}`}>
          <div>
            <h1 className="text-2xl font-semibold tracking-tight break-words">{pageTitle}</h1>
            {pageSubtitle && <p className="mt-1 text-sm text-[var(--text-secondary)]">{pageSubtitle}</p>}
          </div>
          {children}
        </div>
      </main>
      <footer className="border-t border-[var(--border-subtle)] px-6 py-4 text-center text-xs text-[var(--text-secondary)]">
        {t('core.shell.guest_footer')}
      </footer>
    </div>
  );
}
