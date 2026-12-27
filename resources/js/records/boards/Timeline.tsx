import { useEffect, useRef, useState, type PointerEvent as Press } from 'react';
import { Button, IconChevronDown, IconChevronRight, formatDate, moduleText, t } from '../../../../web/ui-kit';
import { CARD, MUTED } from '../look';
import { arrow } from '../flow/flow';
import { nest, shareOf } from '../parts';
import { People, StatusIcon } from '../RecordCell';
import { optionText, type BoardGroup, type Card } from '../types';
import { follow, ignoreClick } from './carry';
import { Client, Pair, isLate, statusOf, type BoardProps, type Change } from './card';
import { addDays, dayAs, daysBetween, daysIntoWeek, shortDay } from './days';

interface TimelineProps extends BoardProps {
  groups: BoardGroup[];
  undated: number;
  more: number;
}

type Edge = 'both' | 'start' | 'due';
interface Pull {
  id: string;
  edge: Edge;
  by: number;
}

const HOLD = 280;
const SHAKE = 8;
// The first days that it shows, before today, and how many of them the server sends.
const BEFORE = 14;
const PAST = 120;
const AFTER = 45;
const WIDTHS = { week: 28, month: 9 };

const from = (card: Card) => card.start || card.due || '';
const to = (card: Card) => card.due || card.start || '';

/** The dates of a card after its bar, or one end of it, moved some days. An end never passes the other. */
export function pulled(card: Card, edge: Edge, by: number): Change {
  if (edge === 'both') {
    return {
      ...(card.start && { start: addDays(card.start, by) }),
      ...(card.due && { due: addDays(card.due, by) }),
    };
  }
  const next = addDays(edge === 'start' ? from(card) : to(card), by);
  if (edge === 'start') return { start: next > to(card) ? to(card) : next, ...(!card.due && { due: to(card) }) };

  return { due: next < from(card) ? from(card) : next };
}

// The colors of a chart (docs/design-system.md).
const LOOKS = {
  late: { background: 'var(--tag-rose-bg)', ink: 'var(--tag-rose-fg)' },
  open: { background: 'var(--tag-blue-bg)', ink: 'var(--tag-blue-fg)' },
  final: { background: 'var(--tag-neutral-bg)', ink: 'var(--tag-neutral-fg)' },
  // Nobody works on it yet.
  waiting: { background: 'var(--surface-base)', ink: 'var(--tag-blue-fg)', dashed: true },
};
interface Look {
  background: string;
  ink: string;
  dashed?: boolean;
}
const fill = ({ background, ink, dashed }: Look) => ({
  background,
  ...(dashed ? { outline: `1px dashed ${ink}`, outlineOffset: '-1px' } : { boxShadow: `inset 0 0 0 1px ${ink}` }),
});

const ASIDE =
  'sticky start-0 z-20 flex w-72 shrink-0 items-center gap-2 border-e border-[var(--border-subtle)] px-3 max-lg:w-52 max-md:w-32 max-md:px-2';
const FOCUS = 'focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]';

/** A bar from the start to the due date of each record, by what it belongs to. */
export function Timeline({ cards, statuses, texts, today, groups, undated, more, change, open }: TimelineProps) {
  const [scale, setScale] = useState<'week' | 'month'>('week');
  const [closed, setClosed] = useState<string[]>([]);
  const [folded, setFolded] = useState<string[]>([]);
  const [pull, setPull] = useState<Pull>();
  const box = useRef<HTMLDivElement>(null);
  const stop = useRef<() => void>(undefined);
  useEffect(() => () => stop.current?.(), []);

  const width = WIDTHS[scale];
  const floor = addDays(today, -PAST);
  const dated = cards.filter((card) => to(card) >= floor);
  const low = dated.reduce((date, card) => (from(card) < date ? from(card) : date), addDays(today, -BEFORE));
  const high = [...dated.map(to), ...groups.map(({ color, due }) => (color && due) || '')].reduce(
    (date, one) => (one > date ? one : date),
    addDays(today, AFTER),
  );
  const around = low < floor ? floor : addDays(low, -7);
  const begin = addDays(around, -daysIntoWeek(around));
  const total = Math.ceil((daysBetween(begin, high) + BEFORE) / 7) * 7;
  const at = (date: string) => daysBetween(begin, date);

  const center = () => {
    if (box.current) {
      const margin = window.matchMedia('(width < 48rem)').matches ? 2 : 8;
      box.current.scrollLeft = Math.max(0, (at(today) - margin) * width);
    }
  };
  useEffect(center, [scale]);

  const grab = (card: Card, edge: Edge) => (event: Press) => {
    if (event.button !== 0 || !box.current) return;
    event.stopPropagation();
    const scroller = box.current;
    const x = event.clientX;
    const scrolled = scroller.scrollLeft;
    const touch = event.pointerType === 'touch';
    let live = !touch;
    let by = 0;
    const press = touch
      ? setTimeout(() => {
          live = true;
          setPull({ id: card.id, edge, by });
        }, HOLD)
      : undefined;

    stop.current?.();
    const end = follow({
      carrying: () => live,
      move: (next) => {
        if (!live) {
          if (Math.abs(next.clientX - x) > SHAKE) end();
          return;
        }
        const now = Math.round((next.clientX - x + scroller.scrollLeft - scrolled) / width);
        if (now === by) return;
        by = now;
        setPull({ id: card.id, edge, by });
      },
      drop: () => {
        if (!by) return;
        ignoreClick();
        change(card, pulled(card, edge, by));
      },
      stop: () => {
        clearTimeout(press);
        setPull(undefined);
      },
    });
    stop.current = end;
  };

  const marks =
    scale === 'week'
      ? Array.from({ length: total / 7 }, (_, week) => addDays(begin, week * 7))
      : Array.from({ length: total }, (_, day) => addDays(begin, day)).filter((date) => date.endsWith('-01'));
  const now = (at(today) + 0.5) * width;
  const grid = (
    <>
      {marks.map((date) => (
        <span
          key={date}
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 w-px bg-[var(--border-subtle)]"
          style={{ left: at(date) * width }}
        />
      ))}
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-y-0 w-px bg-[var(--text-primary)]"
        style={{ left: now }}
      />
    </>
  );

  const row = (real: Card, folds: boolean, inside: boolean, before?: { card: Card; lines: number }) => {
    const pulling = pull?.id === real.id ? pull : undefined;
    const card = pulling ? { ...real, ...pulled(real, pulling.edge, pulling.by) } : real;
    const status = statusOf(statuses, card);
    const look: Look = status.final
      ? LOOKS.final
      : card.waits
        ? LOOKS.waiting
        : isLate(card, statuses, today)
          ? LOOKS.late
          : LOOKS.open;
    const share = shareOf(card, statuses);
    const ready = status.final ? 1 : share ? share.done / share.total : card.items ? (card.done ?? 0) / card.items : 0;
    const x = Math.max(0, at(from(card)));
    const size = Math.max(1, at(to(card)) + 1 - x);
    const days = t('core.filters.range', { from: shortDay(from(card)), to: shortDay(to(card)) });

    return (
      <div key={card.id} className="flex border-b border-[var(--border-subtle)] last:border-0">
        <span className={`${ASIDE} bg-[var(--surface-base)] ${inside ? 'ps-14 max-md:ps-5' : ''}`}>
          {folds && (
            <button
              type="button"
              aria-expanded={!folded.includes(card.id)}
              aria-label={moduleText(`${texts}parts_of`, { name: card.title })}
              onClick={() =>
                setFolded(folded.includes(card.id) ? folded.filter((id) => id !== card.id) : [...folded, card.id])
              }
              className={`-ms-1.5 inline-flex h-10 w-6 shrink-0 items-center justify-center rounded ${FOCUS} ${MUTED}`}
            >
              {folded.includes(card.id) ? (
                <IconChevronRight className="size-3.5" />
              ) : (
                <IconChevronDown className="size-3.5" />
              )}
            </button>
          )}
          <button
            type="button"
            title={card.title}
            onClick={() => open(real)}
            className={`${FOCUS} flex min-h-10 min-w-0 flex-1 items-center gap-2 text-start hover:underline`}
          >
            <span className="inline-flex max-md:hidden">
              <StatusIcon status={status} />
            </span>
            <bdi className={`min-w-0 flex-1 truncate ${status.final ? MUTED : ''}`}>{card.title}</bdi>
          </button>
        </span>
        <div className="relative" style={{ width: total * width }}>
          {grid}
          {before && (
            <svg
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-[5] size-full overflow-visible"
              fill="none"
              stroke="var(--text-secondary)"
              strokeWidth={1}
            >
              <path d={arrow((at(to(before.card)) + 1) * width - 1, x * width + 1, before.lines)} />
            </svg>
          )}
          <span
            className={`group/bar absolute top-2 h-6 rounded ${pulling ? 'z-10' : ''}`}
            style={{ left: x * width + 1, width: size * width - 2, ...fill(look) }}
          >
            <span
              aria-hidden="true"
              className="absolute inset-y-0 start-0 rounded opacity-25"
              style={{ width: `${ready * 100}%`, background: look.ink }}
            />
            {/* The name beside it already opens the record from the keyboard. */}
            <button
              type="button"
              tabIndex={-1}
              aria-label={t('core.board.bar', {
                name: card.title,
                from: formatDate(from(card)),
                to: formatDate(to(card)),
                status: optionText(status),
              })}
              title={`${days} · ${optionText(status)}`}
              onPointerDown={card.own ? grab(real, 'both') : undefined}
              onClick={() => open(real)}
              className={`absolute inset-0 rounded ${card.own ? 'cursor-grab' : ''}`}
            />
            {card.own &&
              scale === 'week' &&
              (['start', 'due'] as const).map((edge) => (
                <span
                  key={edge}
                  aria-hidden="true"
                  onPointerDown={grab(real, edge)}
                  className={`absolute inset-y-0 flex w-2.5 cursor-ew-resize items-center justify-center opacity-0 group-hover/bar:opacity-100 max-md:hidden ${edge === 'start' ? '-start-1' : '-end-1'}`}
                >
                  <span className="h-3.5 w-[3px] rounded-full" style={{ background: look.ink }} />
                </span>
              ))}
          </span>
          <span
            className="pointer-events-none absolute top-1.5 flex items-center gap-1.5 text-xs whitespace-nowrap tabular-nums"
            style={{ left: (x + size) * width + 6 }}
          >
            {pulling ? (
              <span className="rounded bg-[var(--text-primary)] px-1.5 leading-6 text-[var(--surface-base)]">
                {days}
              </span>
            ) : (
              scale === 'week' && !!card.people?.length && <People names={card.people} compact />
            )}
          </span>
        </div>
      </div>
    );
  };

  const parts = groups
    .map((group) => ({
      group,
      list: dated
        .filter((card) => (card.group ?? '') === group.name)
        .sort((a, b) => from(a).localeCompare(from(b)) || to(a).localeCompare(to(b))),
    }))
    // A stage with dates is on the timeline before it has anything inside.
    .filter(({ group, list }) => list.length > 0 || (group.color && group.start && group.due));

  return (
    <div className="space-y-3 text-start">
      <div className="flex flex-wrap items-center gap-2">
        <p className={`me-auto text-xs ${MUTED}`}>
          <span className="max-md:hidden">{t('core.board.timeline_help')}</span>
          <span className="md:hidden">{t('core.board.timeline_touch')}</span>
        </p>
        <Pair
          label={t('core.board.scale')}
          value={scale}
          onChange={setScale}
          options={[
            { id: 'week', name: t('core.board.weeks') },
            { id: 'month', name: t('core.board.months') },
          ]}
        />
        <Button onClick={center}>{t('core.records.today')}</Button>
      </div>

      {/* Time runs from left to right in every language (EM-08). */}
      <div
        ref={box}
        dir="ltr"
        role="group"
        tabIndex={0}
        aria-label={t('core.board.timeline')}
        className={`${CARD} rtl-physical-surface overflow-x-auto text-[13px] ${FOCUS}`}
      >
        <div className="w-max">
          <div className={`flex border-b border-[var(--border-subtle)] text-xs ${MUTED}`}>
            <span className={`${ASIDE} bg-[var(--surface-base)] font-medium`}>{moduleText(`${texts}one`)}</span>
            <div className="relative h-9" style={{ width: total * width }}>
              {marks.map((date) => (
                <span
                  key={date}
                  className="absolute inset-y-0 flex items-center border-s border-[var(--border-subtle)] ps-1.5 whitespace-nowrap tabular-nums"
                  style={{ left: at(date) * width }}
                >
                  {scale === 'week' ? shortDay(date) : dayAs(date, { month: 'long' })}
                </span>
              ))}
              <span
                className="absolute top-2 -translate-x-1/2 rounded bg-[var(--text-primary)] px-1.5 text-[11px] leading-5 text-[var(--surface-base)]"
                style={{ left: now }}
              >
                {t('core.records.today')}
              </span>
            </div>
          </div>
          {parts.map(({ group, list }) => {
            const name = group.title ?? moduleText(group.label ?? '');
            const shut = closed.includes(group.name);
            const start = Math.max(0, group.start ? at(group.start) : 0);
            const end = Math.min(total, group.due ? at(group.due) + 1 : total);

            return (
              <div key={group.name} className="border-b border-[var(--border-subtle)] last:border-0">
                <div className="flex border-b border-[var(--border-subtle)] bg-[var(--surface-canvas)]">
                  <button
                    type="button"
                    aria-expanded={!shut}
                    title={name}
                    onClick={() =>
                      setClosed(shut ? closed.filter((one) => one !== group.name) : [...closed, group.name])
                    }
                    className={`${ASIDE} ${FOCUS} min-h-10 bg-[var(--surface-canvas)] text-start text-xs font-semibold hover:bg-[var(--surface-subtle)]`}
                  >
                    {shut ? (
                      <IconChevronRight className={`size-3.5 shrink-0 ${MUTED}`} />
                    ) : (
                      <IconChevronDown className={`size-3.5 shrink-0 ${MUTED}`} />
                    )}
                    {group.for && <Client cell={group.for} />}
                    {group.color && (
                      <span
                        aria-hidden="true"
                        className="size-2.5 shrink-0 rounded-full"
                        style={{ background: group.color }}
                      />
                    )}
                    <bdi className="min-w-0 flex-1 truncate">{name}</bdi>
                    <span className={`font-normal tabular-nums max-md:hidden ${MUTED}`}>{list.length}</span>
                  </button>
                  <div className="relative" style={{ width: total * width }}>
                    {grid}
                    {group.title && end > start && (
                      <span
                        aria-hidden="true"
                        className="absolute top-[17px] h-1.5 rounded-full bg-[var(--border-strong)]"
                        style={{ left: start * width + 2, width: (end - start) * width - 4, background: group.color }}
                      />
                    )}
                  </div>
                </div>
                {!shut &&
                  nest(list, folded).map((card, line, lines) => {
                    const above = card.after ? lines.findIndex((one) => one.id === card.after) : -1;

                    return row(
                      card,
                      !!card.parts?.some((part) => list.some((one) => one.id === part.id)),
                      !!card.part_of?.id && list.some((one) => one.id === card.part_of?.id),
                      above >= 0 && above < line ? { card: lines[above], lines: line - above } : undefined,
                    );
                  })}
              </div>
            );
          })}
          {parts.length === 0 && (
            <p className={`sticky start-0 w-fit px-4 py-8 text-sm ${MUTED}`}>{t('core.board.timeline_empty')}</p>
          )}
        </div>
      </div>

      <p className={`flex flex-wrap gap-x-4 gap-y-1 text-xs ${MUTED}`}>
        {[
          { look: LOOKS.open, name: t('core.board.on_time') },
          { look: LOOKS.late, name: t('core.board.overdue') },
          { look: LOOKS.final, name: t('core.board.finished') },
          ...(dated.some((card) => card.waits) ? [{ look: LOOKS.waiting, name: t('core.flow.waiting') }] : []),
        ].map(({ look, name }) => (
          <span key={name} className="inline-flex items-center gap-1.5">
            <span className="h-3 w-5 rounded-sm" style={fill(look)} />
            {name}
          </span>
        ))}
        <span>{t('core.board.shade')}</span>
        {dated.some((card) => card.after) && <span>{t('core.flow.arrows')}</span>}
        {undated > 0 && <span>{moduleText(`${texts}undated`, { count: undated })}</span>}
        {more > 0 && <span>{t('core.board.too_many', { count: more })}</span>}
      </p>
    </div>
  );
}
