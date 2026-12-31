import { Link } from '@inertiajs/react';
import {
  IconArrow,
  IconCheck,
  IconCircle,
  IconCircleX,
  IconClock,
  ProgressBar,
  formatDate,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { CARD, H2, MUTED } from '../records/look';
import type { PortalState } from '../records/showing/types';

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
export const BACK = `mb-3 inline-block text-sm underline underline-offset-4 ${MUTED} ${FOCUS}`;

/** A kind of record in the portal: works of handlers/portal. */
export interface Works {
  path: string;
  texts: string;
  /** It has others inside, and shows how many of those ended. */
  holds: boolean;
  /** They are documents, with a page of their own. */
  papers?: boolean;
  /** Where the menu has them. */
  group: 'answers' | 'work' | 'money';
  /** How many wait for the person. */
  waiting?: number;
}

/** A record as the client sees it: sdk.PortalItem. */
export interface Work {
  id: string;
  title: string;
  state: PortalState;
  due?: string;
  text?: string;
  within?: { id: string; title: string };
  done: number;
  total: number;
}

export interface WorkList {
  items: Work[];
  more?: boolean;
  open: number;
  ended: number;
}

const ICONS = { waiting: IconCircle, running: IconClock, done: IconCheck, ended: IconCircleX };

export function State({ state, texts }: { state: PortalState; texts: string }) {
  const Icon = ICONS[state];

  return (
    <span className="flex items-center gap-2 text-sm whitespace-nowrap">
      <Icon className="size-4 shrink-0" />
      {moduleText(`${texts}portal_state_${state}`)}
    </span>
  );
}

export function Progress({ item, texts }: { item: Work; texts: string }) {
  if (item.total === 0) return <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}portal_empty`)}</p>;
  const said = moduleText(`${texts}portal_progress`, { done: item.done, total: item.total });

  return (
    <div className="space-y-2">
      <ProgressBar value={(item.done / item.total) * 100} label={said} />
      <p className={`text-xs tabular-nums ${MUTED}`}>{said}</p>
    </div>
  );
}

const hasEnded = (state: PortalState) => state === 'done' || state === 'ended';

/** Records with others inside, as cards. */
export function Cards({ kind, items }: { kind: Works; items: Work[] }) {
  return (
    <ul className="grid gap-4 md:grid-cols-2">
      {items.map((item) => (
        <li key={item.id}>
          <Link
            href={`${kind.path}/${item.id}`}
            className={`${CARD} block h-full space-y-4 p-5 hover:border-[var(--border-strong)] ${FOCUS}`}
          >
            <span className="flex items-start gap-4">
              <span className="min-w-0 flex-1">
                <span className={`block break-words ${H2}`}>
                  <bdi>{item.title}</bdi>
                </span>
                <span className={`mt-1 flex flex-wrap gap-x-4 gap-y-1 text-sm ${MUTED}`}>
                  {item.due && <span>{t('core.portal.due_on', { date: formatDate(item.due) })}</span>}
                  {hasEnded(item.state) && <State state={item.state} texts={kind.texts} />}
                </span>
              </span>
              <IconArrow className="mt-1 size-4 shrink-0 rtl:rotate-180" />
            </span>
            <Progress item={item} texts={kind.texts} />
          </Link>
        </li>
      ))}
    </ul>
  );
}

/** Records in lines. */
export function Lines({ kind, items, within }: { kind: Works; items: Work[]; within?: boolean }) {
  return (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)] overflow-hidden`}>
      {items.map((item) => (
        <li key={item.id}>
          <Link
            href={`${kind.path}/${item.id}`}
            className="flex flex-wrap items-center gap-x-6 gap-y-1.5 px-5 py-4 hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
          >
            <span className="min-w-0 flex-1 basis-56">
              <span className="block text-sm font-medium break-words">
                <bdi>{item.title}</bdi>
              </span>
              {within && item.within && (
                <span className={`block text-xs break-words ${MUTED}`}>
                  <bdi>{item.within.title}</bdi>
                </span>
              )}
            </span>
            <span className="sm:w-36">
              <State state={item.state} texts={kind.texts} />
            </span>
            <span className={`text-sm sm:w-36 ${MUTED}`}>{item.due && formatDate(item.due)}</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

export const None = ({ text }: { text: string }) => (
  <p className={`${CARD} p-6 text-sm break-words ${MUTED}`}>{text}</p>
);
