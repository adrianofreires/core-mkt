import { useEffect, useRef } from 'react';
import { Link } from '@inertiajs/react';
import { formatNumber, moduleText, t } from '../../../web/ui-kit';
import { GROUP, MUTED } from '../records/look';
import type { ClientTab } from './types';

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]';

interface ClientTabsProps {
  tabs: ClientTab[];
  current: string;
  path: string;
  label?: string;
}

/** The parts of the page of a client or of a person: beside it on a computer, and a row that scrolls on a phone. */
export function ClientTabs({ tabs, current, path, label = t('core.client.parts') }: ClientTabsProps) {
  const row = useRef<HTMLElement>(null);
  useEffect(() => {
    const nav = row.current;
    const here = nav?.querySelector<HTMLElement>('[aria-current]');
    if (nav && here) nav.scrollLeft = here.offsetLeft - (nav.clientWidth - here.offsetWidth) / 2;
  }, [current]);

  const groups = [...new Set(tabs.map(({ group }) => group))];
  const link = ({ name, label: text, count }: ClientTab, look: string, on: string, off: string) => (
    <Link
      href={name ? `${path}/${name}` : path}
      aria-current={name === current ? 'page' : undefined}
      className={`${look} ${name === current ? on : `${off} ${MUTED}`}`}
    >
      {moduleText(text)}
      {!!count && <span className="text-xs tabular-nums">{formatNumber(count)}</span>}
    </Link>
  );

  return (
    <>
      <nav aria-label={label} className="space-y-4 text-start max-lg:hidden">
        {groups.map((group) => (
          <div key={group} className="border-t border-[var(--border-subtle)] pt-4 first:border-0 first:pt-0">
            <h2 className={`mb-1.5 px-3 ${GROUP}`}>{moduleText(group)}</h2>
            <ul className="space-y-0.5">
              {tabs
                .filter((tab) => tab.group === group)
                .map((tab) => (
                  <li key={tab.name}>
                    {link(
                      tab,
                      `flex min-h-9 items-center justify-between gap-2 rounded-md px-3 text-sm ${FOCUS}`,
                      'bg-[var(--accent-soft)] font-medium',
                      'hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]',
                    )}
                  </li>
                ))}
            </ul>
          </div>
        ))}
      </nav>
      <nav
        ref={row}
        aria-label={label}
        className="relative -mx-4 flex overflow-x-auto border-b border-[var(--border-subtle)] px-2 [scrollbar-width:none] md:-mx-6 md:px-4 lg:hidden"
      >
        {tabs.map((tab) => (
          <span key={tab.name} className="contents">
            {link(
              tab,
              `inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 px-3 text-sm -outline-offset-2 ${FOCUS}`,
              'border-[var(--accent-solid)] font-medium',
              'border-transparent',
            )}
          </span>
        ))}
      </nav>
    </>
  );
}
