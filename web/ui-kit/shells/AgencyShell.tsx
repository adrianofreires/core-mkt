import { Fragment, useEffect, useRef, useState, type ElementType, type ReactNode } from 'react';
import {
  IconBuilding,
  IconDashboard,
  IconMenu,
  IconPanel,
  IconSearch,
  IconSettings,
  IconX,
  MODULE_ICONS,
  ModuleIcon,
  type ModuleIconName,
} from '../icons';
import { AgencyMark } from '../AgencyMark';
import { t } from '../i18n';
import { PersonMenu, SideTip, type AgencyPerson } from './PersonMenu';
import { useShortcuts } from './useShortcuts';
import { useDesktop, useSidebar } from './useSidebar';

export interface AgencyNavItem {
  id: string;
  label: string;
  href: string;
  active?: boolean;
  icon?: 'dashboard' | 'clients' | 'settings' | ModuleIconName;
}

export interface AgencyShellProps {
  agencyName: string;
  /** The address of its symbol, if it has one. */
  agencyLogo?: string;
  workspaceDomain: string;
  pageTitle: string;
  pageSubtitle?: string;
  navItems: AgencyNavItem[];
  /** The buttons of the page, beside its title. */
  actions?: ReactNode;
  /** Renders the links, such as the router's. A plain link by default. */
  linkComponent?: ElementType;
  person: AgencyPerson;
  /** The version. */
  footer?: ReactNode;
  /** The search of the whole system: what it finds, in words, and how to open it. */
  search: { hint: string; open: () => void };
  /** What waits for the person, at the end of the bar. */
  bell?: ReactNode;
  /** The button that creates something. */
  create?: ReactNode;
  /** The timer of the person, or the button that starts it. */
  timer?: ReactNode;
  /** While the timer runs it is wide: it comes before the button that creates, and in a line of its own on phones. */
  running?: boolean;
  children: ReactNode;
}

/** The icon of a page of the menu. */
export function NavIcon({ name, className }: { name?: AgencyNavItem['icon']; className?: string }) {
  if (name && name in MODULE_ICONS) return <ModuleIcon name={name as ModuleIconName} className={className} />;
  switch (name) {
    case 'clients':
      return <IconBuilding className={className} />;
    case 'settings':
      return <IconSettings className={className} />;
    default:
      return <IconDashboard className={className} />;
  }
}

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';
export const SQUARE = `inline-flex size-9 shrink-0 items-center justify-center rounded-md text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)] max-md:size-11 ${FOCUS}`;
/** A key of the keyboard. */
export const KEY =
  'rounded border border-[var(--border-strong)] px-1.5 py-0.5 font-mono text-[11px] leading-none text-[var(--text-secondary)]';
const MAC = /Mac|iPhone|iPad/.test(globalThis.navigator?.platform ?? '');

/**
 * Official Agency Shell (ADR-04 / EM-75 / docs/design-system.md): a sidebar that collapses to its icons, and a
 * bar with the search, the timer, and the bell. On phones the menu is a drawer, so that each page starts with its
 * own content.
 */
export function AgencyShell({
  agencyName,
  agencyLogo,
  workspaceDomain,
  pageTitle,
  pageSubtitle,
  navItems,
  actions,
  linkComponent: Item = 'a',
  person,
  footer,
  search,
  bell,
  create,
  timer,
  running = false,
  children,
}: AgencyShellProps) {
  const [small, setSmall] = useSidebar();
  const [open, setOpen] = useState(false);
  // One bell in one place: it asks the server for what it shows.
  const wide = useDesktop();
  useShortcuts({ search: search.open, sidebar: () => setSmall(!small) });

  const mark = <AgencyMark name={agencyName} image={agencyLogo} />;
  const agency = (
    <>
      {mark}
      <span className="min-w-0 text-start">
        <span className="block truncate text-sm leading-4 font-semibold">{agencyName}</span>
        <span className="block truncate font-mono text-[11px] leading-4 text-[var(--text-tertiary)]">
          {workspaceDomain}
        </span>
      </span>
    </>
  );
  // The name of an icon shows beside the menu, which a box that scrolls would cut.
  const menu = (tight: boolean) => (
    <>
      <nav
        aria-label={t('core.shell.agency_navigation')}
        className={`min-h-0 flex-1 space-y-0.5 px-2 py-2 ${tight ? '[@media(max-height:32rem)]:overflow-y-auto' : 'overflow-y-auto'}`}
      >
        {navItems.map((item) => (
          <span key={item.id} className="group/tip relative block">
            <Item
              href={item.href}
              onClick={() => setOpen(false)}
              aria-label={tight ? item.label : undefined}
              aria-current={item.active ? 'page' : undefined}
              className={`flex min-h-9 items-center gap-2.5 rounded-md text-start text-sm focus-visible:outline-offset-0 max-md:min-h-11 ${FOCUS} ${tight ? 'justify-center' : 'px-3'} ${
                item.active
                  ? 'bg-[var(--accent-soft)] font-medium text-[var(--text-primary)]'
                  : 'text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]'
              }`}
            >
              <NavIcon name={item.icon} className={tight ? 'size-[18px] shrink-0' : 'size-4 shrink-0'} />
              {!tight && <span className="truncate">{item.label}</span>}
            </Item>
            {tight && <SideTip>{item.label}</SideTip>}
          </span>
        ))}
      </nav>
      <div className="border-t border-[var(--border-subtle)] p-2">
        <PersonMenu {...person} linkComponent={Item} small={tight} footer={footer} />
        {!tight && footer && <div className="px-2 pt-2 pb-1">{footer}</div>}
      </div>
    </>
  );

  return (
    <div className="flex min-h-dvh bg-[var(--surface-canvas)] text-[var(--text-primary)]">
      <aside
        className={`sticky top-0 z-20 flex h-dvh shrink-0 flex-col border-e border-[var(--border-subtle)] bg-[var(--surface-canvas)] transition-[width] duration-[180ms] max-md:hidden ${small ? 'w-[60px]' : 'w-60'}`}
      >
        <div
          className={`flex h-[52px] shrink-0 items-center gap-2.5 border-b border-[var(--border-subtle)] ${small ? 'justify-center' : 'px-4'}`}
        >
          {small ? mark : agency}
        </div>
        {menu(small)}
      </aside>
      {open && !wide && (
        <MenuDrawer onClose={() => setOpen(false)} agency={agency}>
          {menu(false)}
        </MenuDrawer>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-10 flex h-[52px] shrink-0 items-center gap-2 border-b border-[var(--border-subtle)] bg-[var(--surface-base)] px-3 max-md:h-14 max-md:gap-0 max-md:px-1.5">
          <button
            type="button"
            aria-label={t('core.shell.open_menu')}
            aria-expanded={open}
            onClick={() => setOpen(true)}
            className={`${SQUARE} md:hidden`}
          >
            <IconMenu className="size-5" />
          </button>
          <span className="group/tip relative inline-flex max-md:hidden">
            <button
              type="button"
              aria-label={small ? t('core.shell.open_menu') : t('core.shell.collapse_menu')}
              aria-expanded={!small}
              aria-keyshortcuts="["
              onClick={() => setSmall(!small)}
              className={SQUARE}
            >
              <IconPanel className="size-[18px] rtl:-scale-x-100" />
            </button>
            <span
              aria-hidden="true"
              className="pointer-events-none absolute start-0 top-full z-30 mt-1 flex items-center gap-2 rounded-md bg-[var(--text-primary)] px-2 py-1 text-xs whitespace-nowrap text-[var(--surface-base)] opacity-0 group-hover/tip:opacity-100 group-has-[:focus-visible]/tip:opacity-100"
            >
              {small ? t('core.shell.open_menu') : t('core.shell.collapse_menu')}
              <span className="font-mono">[</span>
            </span>
          </span>
          <button
            type="button"
            aria-keyshortcuts="Control+K Meta+K /"
            onClick={search.open}
            className={`flex h-9 w-full max-w-md items-center gap-2 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] ps-3 pe-2 text-start text-sm text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] max-md:hidden ${FOCUS}`}
          >
            <IconSearch className="size-4 shrink-0" />
            <span className="min-w-0 flex-1 truncate">{search.hint}</span>
            <kbd aria-hidden="true" className={KEY}>
              {MAC ? '⌘K' : 'Ctrl K'}
            </kbd>
          </button>
          <span className="min-w-0 flex-1 truncate ps-1 text-start text-sm font-semibold md:hidden">{agencyName}</span>
          <button type="button" aria-label={search.hint} onClick={search.open} className={`${SQUARE} md:hidden`}>
            <IconSearch className="size-[18px]" />
          </button>
          <span className="ms-auto flex min-w-0 items-center gap-1 max-md:gap-0">
            {/* The keys keep the menu of the first one as it is when the two change places. */}
            {(running ? ['timer', 'create'] : ['create', 'timer']).map((name) =>
              name === 'create' ? (
                <Fragment key="create">{create}</Fragment>
              ) : (
                (wide || !running) && <Fragment key="timer">{timer}</Fragment>
              ),
            )}
            {bell}
          </span>
        </header>
        {!wide && running && timer && (
          <div className="border-b border-[var(--border-subtle)] bg-[var(--surface-base)] px-4 py-2">{timer}</div>
        )}

        {/* What floats over a page stays below the bar and the menu. */}
        <main className="isolate flex-1 px-4 pt-5 pb-10 md:px-6">
          <div className="mb-4 flex min-h-9 flex-wrap items-center justify-between gap-x-4 gap-y-3">
            <div className="min-w-0 text-start">
              <h1 className="text-lg font-semibold tracking-tight break-words">{pageTitle}</h1>
              {pageSubtitle && <p className="text-sm break-words text-[var(--text-secondary)]">{pageSubtitle}</p>}
            </div>
            {actions && <div className="flex flex-wrap items-center gap-2.5">{actions}</div>}
          </div>
          {children}
        </main>
      </div>
    </div>
  );
}

/** The menu of phones, from the start of the screen. */
function MenuDrawer({ agency, onClose, children }: { agency: ReactNode; onClose: () => void; children: ReactNode }) {
  const element = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = element.current;
    dialog?.showModal();

    return () => dialog?.close();
  }, []);

  return (
    <dialog
      ref={element}
      aria-label={t('core.shell.menu')}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => event.target === event.currentTarget && onClose()}
      className="m-0 me-auto h-dvh max-h-none w-72 max-w-[85vw] bg-[var(--surface-canvas)] text-[var(--text-primary)]"
    >
      <div className="flex h-full flex-col">
        <div className="flex h-14 shrink-0 items-center gap-2.5 border-b border-[var(--border-subtle)] ps-4 pe-1">
          {agency}
          <button
            type="button"
            aria-label={t('core.shell.close_menu')}
            onClick={onClose}
            className={`${SQUARE} ms-auto`}
          >
            <IconX />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
