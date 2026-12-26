import { useState, useSyncExternalStore, type ElementType, type ReactNode } from 'react';
import {
  IconBuilding,
  IconDashboard,
  IconSearch,
  IconSettings,
  MODULE_ICONS,
  ModuleIcon,
  type ModuleIconName,
} from '../icons';
import { AgencyMark } from '../AgencyMark';
import { t } from '../i18n';

export interface AgencyNavItem {
  id: string;
  label: string;
  href?: string;
  active?: boolean;
  count?: number;
  icon?: 'dashboard' | 'clients' | 'settings' | ModuleIconName;
  onClick?: () => void;
}

export interface AgencyShellProps {
  agencyName: string;
  /** The address of its symbol, if it has one. */
  agencyLogo?: string;
  workspaceDomain: string;
  pageTitle: string;
  pageSubtitle?: string;
  navItems: AgencyNavItem[];
  primaryAction?: ReactNode;
  secondaryActions?: ReactNode;
  /** Renders the items that have an href, such as the router's link. A plain link by default. */
  linkComponent?: ElementType;
  /** The signed-in person, at the end of the sidebar. */
  account?: ReactNode;
  /** The version and its source code. */
  footer?: ReactNode;
  onOpenCommandPalette?: () => void;
  /** What waits for the person: at the end of the page's header, and beside the menu on phones. */
  bell?: ReactNode;
  /** The timer of the person while it runs: before the bell, and in a line of its own on phones. */
  timer?: ReactNode;
  children: ReactNode;
}

function renderNavIcon(icon?: AgencyNavItem['icon']) {
  if (icon && icon in MODULE_ICONS) return <ModuleIcon name={icon as ModuleIconName} />;
  switch (icon) {
    case 'clients':
      return <IconBuilding />;
    case 'settings':
      return <IconSettings />;
    default:
      return <IconDashboard />;
  }
}

const DESKTOP = '(min-width: 48rem)';
const onResize = (tell: () => void) => {
  const query = matchMedia(DESKTOP);
  query.addEventListener('change', tell);

  return () => query.removeEventListener('change', tell);
};

/**
 * Official Agency Shell (ADR-04 / docs/design-system.md — "Calma Operacional").
 * - Pure neutral achromatic base surfaces (--surface-canvas, --surface-base, --surface-subtle).
 * - Structural RTL via logical Tailwind properties (ms/me/ps/pe/border-e/text-start).
 * - Attention budget: zero red dots on routine sidebar counters; max 1 primary action slot.
 */
export function AgencyShell({
  agencyName,
  agencyLogo,
  workspaceDomain,
  pageTitle,
  pageSubtitle,
  navItems,
  primaryAction,
  secondaryActions,
  linkComponent = 'a',
  account,
  footer,
  onOpenCommandPalette,
  bell,
  timer,
  children,
}: AgencyShellProps) {
  // On phones the navigation stays closed, so that each page starts with its own content.
  const [open, setOpen] = useState(false);
  const onPhone = open ? '' : 'max-md:hidden';
  // One bell in one place: it asks the server for what it shows.
  const wide = useSyncExternalStore(onResize, () => matchMedia(DESKTOP).matches);

  return (
    <div className="min-h-screen bg-[var(--surface-canvas)] text-[var(--text-primary)] flex flex-col md:flex-row">
      {/* Sidebar */}
      <aside className="w-full md:w-64 shrink-0 border-b md:border-b-0 md:border-e border-[var(--border-subtle)] bg-[var(--surface-base)] flex flex-col">
        <div className="px-4 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2.5">
            <AgencyMark name={agencyName} image={agencyLogo} />
            <div className="min-w-0">
              <p className="text-sm font-semibold truncate">{agencyName}</p>
              <p className="text-xs text-[var(--text-tertiary)] font-mono truncate">{workspaceDomain}</p>
            </div>
            {!wide && bell && <span className="ms-auto inline-flex">{bell}</span>}
            <button
              type="button"
              aria-expanded={open}
              onClick={() => setOpen(!open)}
              className={`${bell ? '' : 'ms-auto '}min-h-10 rounded-md border border-[var(--border-strong)] px-3 text-sm font-medium md:hidden`}
            >
              {open ? t('core.shell.close_menu') : t('core.shell.open_menu')}
            </button>
          </div>
          {!wide && timer && <div className="mt-3">{timer}</div>}
        </div>

        {onOpenCommandPalette && (
          <div className="p-3">
            <button
              type="button"
              onClick={onOpenCommandPalette}
              className="w-full flex items-center justify-between gap-2 px-3 py-2 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] text-xs text-[var(--text-secondary)] hover:border-[var(--border-strong)] transition-colors"
            >
              <span className="inline-flex items-center gap-2">
                <IconSearch className="h-3.5 w-3.5" />
                <span>{t('core.shell.quick_jump')}</span>
              </span>
              <kbd className="font-mono text-[11px] text-[var(--text-tertiary)]">⌘K</kbd>
            </button>
          </div>
        )}

        <nav
          onClick={() => setOpen(false)}
          className={`flex-1 px-2 py-1 space-y-0.5 ${onPhone}`}
          aria-label={t('core.shell.agency_navigation')}
        >
          {navItems.map((item) => {
            const baseClass =
              'w-full flex items-center justify-between gap-2 px-3 py-2 rounded-md text-sm text-start transition-colors';
            const stateClass = item.active
              ? 'bg-[var(--surface-subtle)] text-[var(--text-primary)] font-medium'
              : 'text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]';

            const Item = item.href ? linkComponent : 'button';

            return (
              <Item
                key={item.id}
                {...(item.href ? { href: item.href } : { type: 'button' })}
                onClick={item.onClick}
                className={`${baseClass} ${stateClass}`}
                aria-current={item.active ? 'page' : undefined}
              >
                <span className="inline-flex items-center gap-2.5 min-w-0">
                  {renderNavIcon(item.icon)}
                  <span className="truncate">{item.label}</span>
                </span>
                {typeof item.count === 'number' && (
                  <span className="text-xs font-mono tabular-nums text-[var(--text-tertiary)]">{item.count}</span>
                )}
              </Item>
            );
          })}
        </nav>

        {account && <div className={`${onPhone} px-4 py-3 border-t border-[var(--border-subtle)]`}>{account}</div>}

        {footer && <div className={`${onPhone} px-4 py-3 border-t border-[var(--border-subtle)]`}>{footer}</div>}
      </aside>

      {/* Main Content */}
      <div className="flex-1 min-w-0 flex flex-col">
        <header className="px-4 md:px-6 py-4 border-b border-[var(--border-subtle)] bg-[var(--surface-base)] flex flex-wrap items-center justify-between gap-4">
          <div className="min-w-0">
            <h1 className="text-lg font-semibold tracking-tight truncate">{pageTitle}</h1>
            {pageSubtitle && <p className="text-sm text-[var(--text-secondary)] truncate">{pageSubtitle}</p>}
          </div>

          <div className="flex items-center gap-2.5">
            {wide && timer}
            {secondaryActions}
            {primaryAction}
            {wide && bell}
          </div>
        </header>

        <main className="flex-1 p-4 md:p-6">{children}</main>
      </div>
    </div>
  );
}
