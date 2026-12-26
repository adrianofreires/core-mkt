import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Avatar,
  Button,
  Dialog,
  IconButton,
  IconChevronLeft,
  IconChevronRight,
  IconUser,
  formatNumber,
  t,
} from '../../../web/ui-kit';
import { CARD, H2, MUTED } from '../records/look';
import { Segments } from './Segments';
import { addDays, clock, dayPart, halfHours, shortDay } from './time';
import type { LoadCell, LoadOf } from './types';

const PATH = '/app/hours';
const GRID = 'grid grid-cols-5 gap-1 md:grid-cols-[13rem_repeat(5,minmax(0,1fr))] md:gap-2';

/** An estimate has no minutes: the load shows in half hours. */
const half = (minutes: number) =>
  minutes > 0 && halfHours(minutes) === 0
    ? t('core.hours.load_little')
    : t('core.records.hours', { hours: formatNumber(halfHours(minutes)) });

/** How much work waits for each person, in days or in weeks. */
export function Load({ load }: { load: LoadOf }) {
  const { today, first, at, weeks, columns, rows, out, team } = load;
  const [cell, setCell] = useState<{ row: string; column: number }>();
  const [tray, setTray] = useState(false);
  const step = weeks ? 35 : 7;
  const go = (day: string, by = weeks) =>
    router.get(
      PATH,
      { ...(day > first && { at: day }), ...(by && { by: 'week' }) },
      { preserveState: true, preserveScroll: true, replace: true },
    );
  const back = addDays(at, -step);
  const last = (days: string[]) => days[days.length - 1];
  const open = cell && rows.find(({ id }) => id === cell.row);

  return (
    <div className="space-y-3 text-start">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className={`me-auto max-md:basis-full ${H2}`}>
          {t('core.hours.range', { from: shortDay(columns[0][0]), to: shortDay(last(columns[columns.length - 1])) })}
        </h2>
        {out.length > 0 && (
          <Button aria-expanded={tray} onClick={() => setTray(!tray)}>
            {t('core.hours.out', { count: out.length })}
          </Button>
        )}
        <Segments
          name={t('core.hours.columns')}
          options={[
            { id: 'day', name: t('core.hours.by_day') },
            { id: 'week', name: t('core.hours.by_week') },
          ]}
          value={weeks ? 'week' : 'day'}
          onChange={(by) => go(at, by === 'week')}
        />
        <span className="flex items-center gap-1 max-md:ms-auto">
          <IconButton
            label={t('core.hours.earlier')}
            disabled={at <= first}
            onClick={() => go(back < first ? first : back)}
          >
            <IconChevronLeft className="size-4 rtl:-scale-x-100" />
          </IconButton>
          <Button disabled={at <= first} onClick={() => go(first)}>
            {t('core.hours.first')}
          </Button>
          <IconButton label={t('core.hours.later')} onClick={() => go(addDays(at, step))}>
            <IconChevronRight className="size-4 rtl:-scale-x-100" />
          </IconButton>
        </span>
      </div>
      {tray && out.length > 0 && <Out out={out} />}
      <div className={CARD}>
        <div
          aria-hidden="true"
          className={`border-b border-[var(--border-subtle)] px-3 py-2.5 text-center text-xs font-medium ${GRID} ${MUTED}`}
        >
          <span className="text-start max-md:hidden">{t('core.hours.person')}</span>
          {columns.map((days) => (
            <span key={days[0]} className={days.includes(today) ? 'text-[var(--text-primary)]' : ''}>
              {weeks ? (
                <>
                  <span className="max-md:hidden">
                    {days[0] === first
                      ? t('core.hours.week_now')
                      : t('core.hours.range', { from: shortDay(days[0]), to: shortDay(last(days)) })}
                  </span>
                  <span className="md:hidden">{shortDay(days[0])}</span>
                </>
              ) : (
                <>
                  <span className="max-md:hidden">{`${dayPart(days[0], { weekday: 'short' }).replace('.', '')}, `}</span>
                  {shortDay(days[0])}
                </>
              )}
            </span>
          ))}
        </div>
        <ul className="divide-y divide-[var(--border-subtle)]">
          {rows.map((row) => (
            <li key={row.id} className={`items-stretch px-3 py-2.5 text-sm ${GRID}`}>
              <span className="flex min-w-0 items-center gap-2.5 max-md:col-span-5 max-md:pb-1">
                {row.id ? (
                  <Avatar name={row.name} />
                ) : (
                  <span className={`inline-flex size-6 shrink-0 items-center justify-center ${MUTED}`}>
                    <IconUser />
                  </span>
                )}
                <span className="min-w-0">
                  <bdi className="block truncate font-medium">{row.id ? row.name : t('core.hours.nobody')}</bdi>
                  <span className={`block text-xs ${MUTED}`}>
                    {row.id
                      ? t('core.hours.per_week', { hours: formatNumber(row.week / 60) })
                      : t('core.hours.nobody_help')}
                  </span>
                </span>
              </span>
              {columns.map((days, column) => (
                <Cell
                  key={days[0]}
                  cell={row.cells[column]}
                  room={row.id ? (row.week / 5) * days.length : undefined}
                  gone={last(days) < today}
                  name={t('core.hours.load_of', {
                    person: row.id ? row.name : t('core.hours.nobody'),
                    day: shortDay(days[0]),
                  })}
                  onOpen={() => setCell({ row: row.id, column })}
                />
              ))}
            </li>
          ))}
        </ul>
      </div>
      <p className={`max-w-[75ch] px-1 text-xs ${MUTED}`}>{t('core.hours.load_help')}</p>
      {open && cell && (
        <Dialog title={open.id ? open.name : t('core.hours.nobody')} onClose={() => setCell(undefined)}>
          <Inside
            cell={open.cells[cell.column]}
            days={columns[cell.column]}
            room={open.id ? (open.week / 5) * columns[cell.column].length : undefined}
          />
          <p className={`text-xs ${MUTED}`}>{t(team ? 'core.hours.load_change' : 'core.hours.load_change_own')}</p>
          <Button variant="ghost" onClick={() => setCell(undefined)}>
            {t('core.records.close')}
          </Button>
        </Dialog>
      )}
    </div>
  );
}

interface CellProps {
  cell: LoadCell;
  /** What fits, in minutes, or none for the work of nobody. */
  room?: number;
  gone: boolean;
  name: string;
  onOpen: () => void;
}

function Cell({ cell: { minutes }, room, gone, name, onOpen }: CellProps) {
  const over = room !== undefined && minutes > room;
  let says = half(minutes);
  if (gone) says = t('core.hours.gone');
  else if (over)
    says = t('core.hours.load_over', { load: half(minutes), room: half(room), over: half(minutes - room) });
  else if (room !== undefined) says = t('core.hours.load_room', { load: half(minutes), room: half(room) });
  let look = MUTED;
  if (minutes) look = over ? 'font-semibold text-[var(--status-danger)]' : 'font-medium';

  return (
    <button
      type="button"
      disabled={!minutes}
      onClick={onOpen}
      aria-label={`${name}: ${says}`}
      title={says}
      className={`flex min-h-14 flex-col justify-between gap-1.5 rounded-md px-1.5 py-1.5 text-start focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] enabled:hover:outline enabled:hover:outline-[var(--border-strong)] md:px-2.5 ${
        over ? 'bg-[var(--status-danger-soft)]' : 'bg-[var(--surface-subtle)]'
      } ${gone ? 'opacity-40' : ''}`}
    >
      <span className={`tabular-nums ${look}`}>{!gone && (minutes ? half(minutes) : t('core.hours.free'))}</span>
      {room !== undefined && !gone && (
        <span aria-hidden="true" className="h-1 w-full overflow-hidden rounded-full bg-[var(--border-subtle)]">
          <span
            className={`block h-full rounded-full ${over ? 'bg-[var(--status-danger)]' : 'bg-[var(--text-tertiary)]'}`}
            style={{ width: `${Math.min(100, (minutes / (room || 1)) * 100)}%` }}
          />
        </span>
      )}
    </button>
  );
}

const ITEM =
  'flex min-h-11 items-center gap-3 py-1.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

/** The work of a person in a column. */
function Inside({ cell, days, room }: { cell: LoadCell; days: string[]; room?: number }) {
  const when =
    days.length > 1
      ? t('core.hours.range', { from: shortDay(days[0]), to: shortDay(days[days.length - 1]) })
      : dayPart(days[0], { weekday: 'long', day: 'numeric', month: 'long' });

  return (
    <>
      <p className={`-mt-2 text-sm tabular-nums ${MUTED}`}>
        {`${when}: `}
        {room === undefined
          ? half(cell.minutes)
          : t('core.hours.load_room', { load: half(cell.minutes), room: half(room) })}
      </p>
      <ul className="-mx-2 max-h-80 overflow-y-auto">
        {cell.items.map((item) => (
          <li key={item.path}>
            <Link href={item.path} className={`rounded-md px-2 ${ITEM}`}>
              <span className="min-w-0 flex-1 break-words">
                <bdi>{item.title}</bdi>
                <span className={`block text-xs ${MUTED}`}>
                  <bdi>{item.place}</bdi>
                  {item.due && ` · ${t('core.hours.until', { day: shortDay(item.due) })}`}
                </span>
              </span>
              <span className="tabular-nums">{half(item.minutes)}</span>
            </Link>
          </li>
        ))}
        {cell.hidden > 0 && (
          <li className={`flex min-h-11 items-center gap-3 px-2 py-1.5 text-sm ${MUTED}`}>
            <span className="flex-1">{t('core.hours.load_hidden')}</span>
            <span className="tabular-nums">{half(cell.hidden)}</span>
          </li>
        )}
      </ul>
    </>
  );
}

/** What is open and that nobody can put in the days. */
function Out({ out }: { out: LoadOf['out'] }) {
  return (
    <section aria-label={t('core.hours.out', { count: out.length })} className={CARD}>
      <p className={`px-5 pt-4 pb-2 text-sm ${MUTED}`}>{t('core.hours.out_help')}</p>
      <ul className="max-h-72 overflow-y-auto pb-3">
        {out.map((one) => (
          <li key={one.path}>
            <Link href={one.path} className={`px-5 ${ITEM}`}>
              <span className="min-w-0 flex-1 break-words">
                <bdi>{one.title}</bdi>
                <bdi className={`block text-xs ${MUTED}`}>{one.place}</bdi>
              </span>
              <span className={`shrink-0 text-xs max-md:max-w-28 ${MUTED}`}>
                {t(`core.hours.out_${one.why}`, { time: clock(one.over) })}
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
