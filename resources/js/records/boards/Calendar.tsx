import { useState } from 'react';
import {
  Button,
  Dialog,
  IconButton,
  IconCheck,
  IconChevronLeft,
  IconChevronRight,
  ModuleIcon,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { CARD, MUTED } from '../look';
import { TONES } from '../RecordCell';
import { optionText, type Card, type Period } from '../types';
import { holidayOn, useWorkdays } from '../workdays';
import { useCarry } from './carry';
import { Client, Pair, clientName, isLate, statusOf, type BoardProps } from './card';
import { addDays, addMonths, dayAs, firstOfMonth, monthGrid, shortDay, weekGrid } from './days';

interface CalendarProps extends BoardProps {
  period: Period;
  /** How many records have no due date, on the screen or not. */
  undated: number;
  more: number;
  onPeriod: (period: Period) => void;
}

// A day of the month shows this many, or one less and how many are missing.
const FIT = 4;

const weekday = (date: string) => dayAs(date, { weekday: 'short' });
const dayOf = (date: string) => Number(date.slice(8));

/** Each record on the day that it is due. On a phone it is a list of the days that have something. */
export function Calendar({
  cards,
  statuses,
  texts,
  today,
  period,
  undated,
  more,
  onPeriod,
  change,
  open,
}: CalendarProps) {
  const [day, setDay] = useState<string>();
  const [tray, setTray] = useState(false);
  const { carried, grab } = useCarry((id, due) => {
    const card = cards.find((one) => one.id === id);
    if (!card || card.due === due) return;
    // The start never comes after the due date.
    change(card, card.start && card.start > due ? { due, start: due } : { due });
  });

  const { holidays } = useWorkdays();
  const { at, by } = period;
  const month = firstOfMonth(at).slice(0, 7);
  const days = by === 'month' ? monthGrid(at) : weekGrid(at);
  const inside = (date: string) => by === 'week' || date.startsWith(month);
  const final = (card: Card) => !!statusOf(statuses, card).final;
  const on = (date: string) =>
    cards.filter((card) => card.due === date).sort((a, b) => Number(final(a)) - Number(final(b)));
  const loose = cards.filter((card) => !card.due && !final(card));
  const step = (way: number) => onPeriod({ by, at: by === 'week' ? addDays(at, way * 7) : addMonths(at, way) });

  const partOf = (card: Card) => card.part_of && moduleText(`${texts}part_of`, { name: card.part_of.title });

  const chip = (card: Card, wide = false) => {
    const status = statusOf(statuses, card);

    return (
      <button
        key={card.id}
        type="button"
        onPointerDown={card.own ? grab(card.id) : undefined}
        onClick={() => open(card)}
        title={[card.title, partOf(card), clientName(card.for), optionText(status)].filter(Boolean).join(' · ')}
        className={`flex w-full min-w-0 items-start gap-1.5 rounded border-s-[3px] bg-[var(--surface-subtle)] px-1.5 py-1 text-start text-xs select-none hover:bg-[var(--surface-canvas)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${
          isLate(card, statuses, today) ? 'border-[var(--status-danger)]' : 'border-[var(--border-strong)]'
        } ${card.own ? 'cursor-grab' : ''} ${status.final ? MUTED : ''} ${carried?.id === card.id ? 'opacity-50' : ''} ${
          wide ? 'max-md:min-h-11 max-md:items-center' : ''
        }`}
      >
        <span className="mt-px inline-flex shrink-0">
          {status.final ? (
            <IconCheck className={`size-3.5 ${TONES.positive}`} />
          ) : card.part_of ? (
            <ModuleIcon name="list-tree" className={`size-3.5 ${MUTED}`} />
          ) : (
            card.for && <Client cell={card.for} />
          )}
        </span>
        <span className="min-w-0 flex-1">
          <bdi className={`block ${wide ? 'break-words' : 'truncate'}`}>{card.title}</bdi>
          {wide && (
            <span className={`block truncate text-[11px] ${MUTED}`}>
              {[partOf(card) ?? clientName(card.for), optionText(status)].filter(Boolean).join(' · ')}
            </span>
          )}
        </span>
        {!wide && card.mark?.icon && !status.final && (
          <ModuleIcon
            name={card.mark.icon}
            className={`mt-px size-3.5 shrink-0 ${card.mark.tone ? TONES[card.mark.tone] : ''}`}
          />
        )}
      </button>
    );
  };

  const busy = days.filter(
    (date) => inside(date) && (date === today || on(date).length > 0 || holidayOn(holidays, date)),
  );

  return (
    <div className="space-y-3 text-start">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="me-auto text-[15px] font-semibold first-letter:uppercase max-md:basis-full">
          {by === 'month'
            ? dayAs(at, { month: 'long', year: 'numeric' })
            : t('core.filters.range', { from: shortDay(days[0]), to: shortDay(days[6]) })}
        </h2>
        {undated > 0 && (
          <Button aria-expanded={tray} onClick={() => setTray(!tray)}>
            {t('core.board.undated', { count: undated })}
          </Button>
        )}
        <Pair
          label={t('core.board.period')}
          value={by}
          onChange={(next) => onPeriod({ at, by: next })}
          options={[
            { id: 'month', name: t('core.board.month') },
            { id: 'week', name: t('core.board.week') },
          ]}
        />
        <span className="flex items-center gap-1 max-md:ms-auto">
          <IconButton
            label={by === 'month' ? t('core.board.previous_month') : t('core.board.previous_week')}
            onClick={() => step(-1)}
          >
            <IconChevronLeft className="size-4 rtl:rotate-180" />
          </IconButton>
          <Button onClick={() => onPeriod({ by, at: today })}>{t('core.records.today')}</Button>
          <IconButton
            label={by === 'month' ? t('core.board.next_month') : t('core.board.next_week')}
            onClick={() => step(1)}
          >
            <IconChevronRight className="size-4 rtl:rotate-180" />
          </IconButton>
        </span>
      </div>

      {tray && undated > 0 && (
        <section aria-label={t('core.board.undated', { count: undated })} className={`${CARD} space-y-2 p-3`}>
          <p className={`text-xs ${MUTED}`}>
            <span className="max-md:hidden">{t('core.board.undated_help')}</span>
            <span className="md:hidden">{t('core.board.undated_help_touch')}</span>
          </p>
          <div className="grid grid-cols-4 gap-2 max-lg:grid-cols-2 max-md:grid-cols-1">
            {loose.map((card) => chip(card, true))}
          </div>
          {undated > loose.length && (
            <p className={`text-xs ${MUTED}`}>{t('core.board.not_here', { count: undated - loose.length })}</p>
          )}
        </section>
      )}

      <div className={`${CARD} overflow-hidden max-md:hidden`}>
        <div className={`grid grid-cols-7 border-b border-[var(--border-subtle)] text-xs font-medium ${MUTED}`}>
          {days.slice(0, 7).map((date) => (
            <span key={date} className="px-2 py-2 first-letter:uppercase">
              {weekday(date)}
            </span>
          ))}
        </div>
        <div className="grid grid-cols-7 gap-px bg-[var(--border-subtle)]">
          {days.map((date) => {
            const all = on(date);
            const holiday = holidayOn(holidays, date);
            const list = by === 'week' || all.length <= FIT ? all : all.slice(0, FIT - 1);

            return (
              <div
                key={date}
                data-drop={date}
                className={`min-w-0 space-y-1 p-1.5 ${by === 'week' ? 'min-h-96' : 'min-h-32'} ${
                  carried?.over === date
                    ? 'bg-[var(--surface-subtle)] outline-2 -outline-offset-2 outline-[var(--accent-solid)]'
                    : inside(date) && !holiday
                      ? 'bg-[var(--surface-base)]'
                      : 'bg-[var(--surface-canvas)]'
                }`}
              >
                <span
                  className={`flex h-6 items-center gap-1.5 text-xs tabular-nums ${date === today ? 'font-semibold' : MUTED}`}
                >
                  {date === today ? (
                    <span className="inline-flex h-5 items-center gap-1 rounded-full bg-[var(--accent-solid)] px-2 text-[var(--accent-on-solid)]">
                      {dayOf(date)} <span>{t('core.records.today')}</span>
                    </span>
                  ) : (
                    dayOf(date)
                  )}
                  {holiday && (
                    <bdi title={holiday.name} className={`min-w-0 truncate font-normal ${MUTED}`}>
                      {holiday.name}
                    </bdi>
                  )}
                </span>
                {list.map((card) => chip(card, by === 'week'))}
                {all.length > list.length && (
                  <button
                    type="button"
                    onClick={() => setDay(date)}
                    className={`min-h-6 rounded px-1.5 text-xs underline underline-offset-2 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${MUTED}`}
                  >
                    {t('core.board.more_on_day', { count: all.length - list.length })}
                  </button>
                )}
              </div>
            );
          })}
        </div>
      </div>

      <ol className={`${CARD} divide-y divide-[var(--border-subtle)] md:hidden`}>
        {busy.map((date) => (
          <li key={date} className="grid grid-cols-[3.25rem_minmax(0,1fr)] gap-2 p-3">
            <span className={`pt-1 text-xs tabular-nums ${date === today ? 'font-semibold' : MUTED}`}>
              <span className="block first-letter:uppercase">
                {date === today ? t('core.records.today') : weekday(date)}
              </span>
              <span className="block text-base">{dayOf(date)}</span>
            </span>
            <div className="space-y-1.5">
              {holidayOn(holidays, date) && (
                <bdi className={`block pt-1 text-xs break-words ${MUTED}`}>{holidayOn(holidays, date)?.name}</bdi>
              )}
              {on(date).map((card) => chip(card, true))}
              {on(date).length === 0 && !holidayOn(holidays, date) && (
                <p className={`py-2 text-sm ${MUTED}`}>{t('core.board.nothing_today')}</p>
              )}
            </div>
          </li>
        ))}
        {busy.length === 0 && (
          <li className={`px-4 py-8 text-center text-sm ${MUTED}`}>{t('core.board.nothing_here')}</li>
        )}
      </ol>

      <p className={`text-xs ${MUTED}`}>
        {t('core.board.calendar_help')} <span className="max-md:hidden">{t('core.board.calendar_drag')}</span>{' '}
        {more > 0 && t('core.board.too_many', { count: more })}
      </p>
      {day && (
        <Dialog
          title={dayAs(day, { weekday: 'long', day: 'numeric', month: 'long' })}
          onClose={() => setDay(undefined)}
        >
          <div className="max-h-[60vh] space-y-1.5 overflow-y-auto">{on(day).map((card) => chip(card, true))}</div>
          <Button variant="ghost" onClick={() => setDay(undefined)}>
            {t('core.records.close')}
          </Button>
        </Dialog>
      )}
    </div>
  );
}
