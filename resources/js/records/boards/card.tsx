import { IconHome, formatNumber, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import type { Card, Cell, Status } from '../types';
import { daysBetween, shortDay } from './days';

/** What the person changes in a card, by the name of the field. */
export interface Change {
  status?: string;
  start?: string;
  due?: string;
}

export interface BoardProps {
  cards: Card[];
  statuses: Status[];
  /** The start of the keys of the module's texts. */
  texts: string;
  today: string;
  change: (card: Card, change: Change) => void;
  open: (card: Card) => void;
}

export const statusOf = (statuses: Status[], card: Card): Status =>
  statuses.find((one) => one.value === card.status) ?? statuses[0];

export const isLate = (card: Card, statuses: Status[], today: string): boolean =>
  !card.waits && !!card.due && card.due < today && !statusOf(statuses, card).final;

/** The client of a card, small, or a house for work of the agency itself. */
export function Client({ cell }: { cell?: Cell }) {
  if (cell?.kind !== 'client') return <IconHome className="size-3.5 shrink-0" />;
  if (cell.image)
    return <img src={cell.image} alt="" draggable={false} className="size-4 shrink-0 rounded object-contain" />;

  return (
    <span
      aria-hidden="true"
      className="inline-flex size-4 shrink-0 items-center justify-center rounded border border-[var(--border-subtle)] bg-[var(--surface-subtle)] text-[8px] font-medium"
    >
      {(cell.text ?? '')
        .split(/\s+/)
        .slice(0, 2)
        .map((word) => word.slice(0, 1).toLocaleUpperCase())
        .join('')}
    </span>
  );
}

export const clientName = (cell?: Cell): string => cell?.text ?? moduleText(cell?.label ?? '');

export function DueText({ card, statuses, today }: { card: Card; statuses: Status[]; today: string }) {
  if (!card.due) return <span>{t('core.board.no_due')}</span>;
  const left = daysBetween(today, card.due);
  const final = statusOf(statuses, card).final;
  const late = isLate(card, statuses, today);
  const day = shortDay(card.due);

  return (
    <span className={`tabular-nums ${late ? 'font-medium text-[var(--status-danger)]' : ''}`}>
      {late
        ? t('core.board.late', { date: day })
        : left === 0 && !final
          ? t('core.records.today')
          : left === 1 && !final
            ? t('core.records.tomorrow')
            : day}
    </span>
  );
}

/** A count that never grows wider than its place (EM-16). */
export const shortCount = (count: number): string => (count > 99 ? '99+' : formatNumber(count));

interface PairProps<T extends string> {
  label: string;
  value: T;
  options: { id: T; name: string }[];
  onChange: (value: T) => void;
}

/** Two choices side by side. */
export function Pair<T extends string>({ label, value, options, onChange }: PairProps<T>) {
  return (
    <span
      role="group"
      aria-label={label}
      className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
    >
      {options.map(({ id, name }) => (
        <button
          key={id}
          type="button"
          aria-pressed={value === id}
          onClick={() => onChange(id)}
          className={`min-h-8 rounded px-3 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${value === id ? 'bg-[var(--surface-subtle)] font-medium' : MUTED}`}
        >
          {name}
        </button>
      ))}
    </span>
  );
}
