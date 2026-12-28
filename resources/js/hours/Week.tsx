import { router } from '@inertiajs/react';
import { Button, IconButton, IconChevronLeft, IconChevronRight, t } from '../../../web/ui-kit';
import { CARD, H2, MUTED } from '../records/look';
import { useHours } from './Hours';
import { addDays, clock, dayPart, shortDay } from './time';
import type { SummaryOf, WeekOf } from './types';

const WEEK = 7;

/** The week of the person, above its entries. Each day opens the dialog with its date. */
export function Week({ week, path }: { week: WeekOf; path: string }) {
  const hours = useHours();
  const { from, today, days, goal, each, holidays } = week;
  const all = days.reduce((sum, minutes) => sum + minutes, 0);
  const top = Math.max(each, ...days, 1);
  const ahead = addDays(from, WEEK);
  const go = (day?: string) => router.get(path, day ? { tab: day } : {}, { preserveScroll: true });

  return (
    <section aria-label={t('core.hours.week')} className={`${CARD} space-y-4 p-5`}>
      <div className="flex flex-wrap items-center gap-2">
        <h2 className={`me-auto ${H2}`}>
          {t('core.hours.range', { from: shortDay(from), to: shortDay(addDays(from, WEEK - 1)) })}
          <span className={`ms-2 text-xs font-normal tabular-nums ${MUTED}`}>
            {goal ? t('core.hours.of_week', { time: clock(all), goal: clock(goal) }) : clock(all)}
          </span>
        </h2>
        <span className="flex items-center gap-1">
          <IconButton label={t('core.hours.week_before')} onClick={() => go(addDays(from, -WEEK))}>
            <IconChevronLeft className="size-4 rtl:-scale-x-100" />
          </IconButton>
          <Button disabled={ahead > today} onClick={() => go()}>
            {t('core.hours.week_now')}
          </Button>
          <IconButton label={t('core.hours.week_after')} disabled={ahead > today} onClick={() => go(ahead)}>
            <IconChevronRight className="size-4 rtl:-scale-x-100" />
          </IconButton>
        </span>
      </div>
      <ul className="grid grid-cols-7 gap-1.5 md:gap-3">
        {days.map((minutes, index) => {
          const day = addDays(from, index);

          return (
            <li key={day}>
              <button
                type="button"
                disabled={day > today}
                onClick={() => hours?.log(undefined, day)}
                title={holidays[day]}
                aria-label={t('core.hours.log_on', {
                  day: [dayPart(day, { weekday: 'long', day: 'numeric', month: 'short' }), holidays[day]]
                    .filter(Boolean)
                    .join(', '),
                  time: clock(minutes),
                })}
                className="flex w-full flex-col items-center gap-1 rounded-md py-1.5 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] enabled:hover:bg-[var(--surface-subtle)] disabled:opacity-50"
              >
                <span className="flex h-20 w-full items-end px-1 md:px-3">
                  <span
                    className={`block w-full rounded-sm ${minutes ? 'bg-[var(--text-tertiary)]' : 'bg-[var(--border-subtle)]'}`}
                    style={{ height: minutes ? `${Math.max(4, (minutes / top) * 100)}%` : '2px' }}
                  />
                </span>
                <span className="text-xs font-medium tabular-nums">{minutes ? clock(minutes) : 0}</span>
                <span className={`text-xs ${day === today ? 'font-semibold' : MUTED}`}>
                  <span className="max-md:hidden">{dayPart(day, { weekday: 'short' }).replace('.', '')} </span>
                  {Number(day.slice(8))}
                </span>
                {Object.keys(holidays).length > 0 && (
                  <span className={`h-4 text-[11px] leading-4 ${MUTED}`}>
                    {holidays[day] && t('core.hours.holiday')}
                  </span>
                )}
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** The title of a day in the list, with the time of the rows below it. */
export function dayTitle(day: string, summary: SummaryOf): string {
  const minutes = Object.values(summary.entries)
    .filter((entry) => entry.day === day)
    .reduce((sum, entry) => sum + entry.minutes, 0);
  const today = summary.week?.today ?? '';
  let name = dayPart(day, { weekday: 'long' });
  if (day === today) name = t('core.records.today');
  if (day === addDays(today, -1)) name = t('core.notices.yesterday');

  return t('core.hours.day_title', {
    name: name.charAt(0).toLocaleUpperCase() + name.slice(1),
    date: shortDay(day),
    time: clock(minutes),
  });
}
