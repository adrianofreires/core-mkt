import type { ElementType } from 'react';

export interface TabLink {
  id: string;
  label: string;
  href: string;
  count?: number;
}

export interface TabLinksProps {
  label: string;
  tabs: TabLink[];
  current: string;
  /** Renders each tab, such as the router's link. */
  linkComponent: ElementType;
}

/** The parts of a record. Each one has an address of its own, so these are links. */
export function TabLinks({ label, tabs, current, linkComponent: Link }: TabLinksProps) {
  return (
    <nav aria-label={label} className="flex gap-1 overflow-x-auto border-b border-[var(--border-subtle)]">
      {tabs.map((tab) => (
        <Link
          key={tab.id}
          href={tab.href}
          aria-current={tab.id === current ? 'page' : undefined}
          className={`inline-flex min-h-11 shrink-0 items-center gap-2 border-b-2 px-3 text-sm -outline-offset-2 ${
            tab.id === current
              ? 'border-[var(--accent-solid)] font-medium'
              : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
          }`}
        >
          {tab.label}
          {tab.count !== undefined && (
            <span className="text-xs tabular-nums text-[var(--text-secondary)]">{tab.count}</span>
          )}
        </Link>
      ))}
    </nav>
  );
}
