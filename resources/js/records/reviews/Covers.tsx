import { Link } from '@inertiajs/react';
import { IconGrid, IconList, t } from '../../../../web/ui-kit';
import { CARD, MUTED } from '../look';
import { RecordCell } from '../RecordCell';
import type { Kind, Row } from '../types';
import { FOCUS, Small } from './Picture';

/** The records of a list as images, for those that people know by how they look. */
export function Covers({ kind, rows }: { kind: Kind; rows: Row[] }) {
  return (
    <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">
      {rows.map((row) => (
        <li key={row.id} className={`${CARD} relative min-w-0 overflow-hidden hover:border-[var(--border-strong)]`}>
          <Small src={row.cover} className="aspect-[4/5] w-full rounded-none border-0 border-b" />
          <div className="space-y-1 p-3">
            <Link
              href={row.href ?? `${kind.path}/${row.id}`}
              className={`block text-sm font-medium break-words after:absolute after:inset-0 after:rounded-lg focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-[var(--accent-solid)] ${row.muted ? MUTED : ''}`}
            >
              <bdi>{row.title}</bdi>
            </Link>
            {row.for?.text && <p className={`truncate text-xs ${MUTED}`}>{row.for.text}</p>}
            {row.cells
              .filter((cell) => cell.kind === 'status')
              .map((cell, at) => (
                <RecordCell key={at} cell={cell} statuses={kind.statuses ?? []} compact />
              ))}
          </div>
        </li>
      ))}
    </ul>
  );
}

export type Look = 'list' | 'covers';

export function LookSwitch({ value, onChange }: { value: Look; onChange: (look: Look) => void }) {
  return (
    <span
      role="group"
      aria-label={t('core.reviews.look')}
      className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
    >
      {(
        [
          ['list', 'core.reviews.as_list', IconList],
          ['covers', 'core.reviews.as_covers', IconGrid],
        ] as const
      ).map(([look, name, Icon]) => (
        <button
          key={look}
          type="button"
          aria-pressed={value === look}
          onClick={() => onChange(look)}
          className={`inline-flex min-h-8.5 items-center gap-1.5 rounded px-3 text-sm max-md:min-h-10 ${FOCUS} ${value === look ? 'bg-[var(--accent-soft)] font-medium' : MUTED}`}
        >
          <Icon className="size-4" />
          {t(name)}
        </button>
      ))}
    </span>
  );
}
