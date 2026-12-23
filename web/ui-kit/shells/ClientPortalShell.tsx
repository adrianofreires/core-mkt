import type { ReactNode } from 'react';
import { IconBuilding, IconEye, IconLogOut } from '../icons';
import { t } from '../i18n';

export interface PortalBrandOption {
  partyId: string;
  displayName: string;
}

export interface ClientPortalShellProps {
  agencyName: string;
  portalDomain: string;
  activeBrand: PortalBrandOption;
  availableBrands?: PortalBrandOption[];
  onSwitchBrand?: (partyId: string) => void;
  isPreview?: boolean;
  previewActorLabel?: string;
  onExitPreview?: () => void;
  pageTitle: string;
  pageSubtitle?: string;
  children: ReactNode;
}

/**
 * Official Client Portal Shell (ADR-01 / ADR-04 / docs/design-system.md).
 * - White-label header with multi-brand confirmation switcher.
 * - --status-portal (indigo/violet) is reserved exclusively for the Portal Preview boundary bar.
 * - Read-only banner clearly communicates zero side-effects when isPreview === true.
 */
export function ClientPortalShell({
  agencyName,
  portalDomain,
  activeBrand,
  availableBrands = [],
  onSwitchBrand,
  isPreview = false,
  previewActorLabel,
  onExitPreview,
  pageTitle,
  pageSubtitle,
  children,
}: ClientPortalShellProps) {
  return (
    <div className="min-h-screen bg-[var(--surface-canvas)] text-[var(--text-primary)] flex flex-col">
      {/* Portal Preview Bar — exclusively uses --status-portal */}
      {isPreview && (
        <div
          role="status"
          aria-live="polite"
          className="px-6 py-2.5 bg-[var(--status-portal)] text-[var(--status-portal-on-solid)] flex flex-wrap items-center justify-between gap-3 text-sm"
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <IconEye className="h-4 w-4 shrink-0" />
            <span className="font-medium">{t('core.shell.preview_title')}</span>
            <span className="opacity-90 truncate">
              {t('core.shell.preview_as', { client: activeBrand.displayName })}
              {previewActorLabel ? ` · ${previewActorLabel}` : ''}
            </span>
          </div>
          {onExitPreview && (
            <button
              type="button"
              onClick={onExitPreview}
              className="inline-flex items-center gap-1.5 px-3 py-1 rounded-md border border-current/30 text-xs font-medium hover:opacity-90 transition-opacity"
            >
              <IconLogOut className="h-3.5 w-3.5" />
              <span>{t('core.shell.exit_preview')}</span>
            </button>
          )}
        </div>
      )}

      {/* White-Label Client Header */}
      <header className="px-6 py-4 border-b border-[var(--border-subtle)] bg-[var(--surface-base)]">
        <div className="max-w-5xl mx-auto flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <span
              className="h-8 w-8 rounded-md bg-[var(--accent-solid)] text-[var(--accent-on-solid)] inline-flex items-center justify-center text-xs font-semibold"
              aria-hidden="true"
            >
              {agencyName.slice(0, 2).toUpperCase()}
            </span>
            <div className="min-w-0">
              <p className="text-sm font-semibold truncate">{t('core.shell.client_portal', { agency: agencyName })}</p>
              <p className="text-xs text-[var(--text-tertiary)] font-mono truncate">{portalDomain}</p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <IconBuilding className="h-4 w-4 text-[var(--text-tertiary)]" />
            {availableBrands.length > 1 && onSwitchBrand ? (
              <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)]">
                <span className="sr-only">{t('core.shell.active_brand')}</span>
                <select
                  value={activeBrand.partyId}
                  onChange={(e) => onSwitchBrand(e.target.value)}
                  className="rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] px-2.5 py-1.5 text-sm text-[var(--text-primary)]"
                >
                  {availableBrands.map((b) => (
                    <option key={b.partyId} value={b.partyId}>
                      {b.displayName}
                    </option>
                  ))}
                </select>
              </label>
            ) : (
              <span className="text-sm font-medium">{activeBrand.displayName}</span>
            )}
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="flex-1 px-6 py-6">
        <div className="max-w-5xl mx-auto space-y-6">
          <div className="text-start">
            <h1 className="text-xl font-semibold tracking-tight">{pageTitle}</h1>
            {pageSubtitle && (
              <p className="mt-1 text-sm text-[var(--text-secondary)]">{pageSubtitle}</p>
            )}
          </div>
          {children}
        </div>
      </main>
    </div>
  );
}
