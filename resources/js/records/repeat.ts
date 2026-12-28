import { currentLocale, formatDate, formatList, t } from '../../../web/ui-kit';
import { workday, type WorkCalendar } from './workdays';

// The rules of sdk/repeat.go, to show the next dates while the person chooses. Both follow
// web/ui-kit/testdata/repeat.json.

export type Unit = 'day' | 'week' | 'month' | 'year';

export interface RepeatRule {
  every: number;
  unit: Unit;
  /** From 0 on Monday to 6 on Sunday. */
  weekdays: number[] | null;
  by: 'date' | 'weekday';
  day: number;
  /** The fifth is the last one. */
  nth: number;
  weekday: number;
  end: 'never' | 'date' | 'count';
  until: string;
  count: number;
  when: 'calendar' | 'done';
  /** What it does on a day without work. "monday" is the next one with it, by the name that it had. */
  weekend: 'keep' | 'monday';
  name: string;
  ahead: number;
}

/** The repetition of a record, on its page: sdk.Repeating. */
export interface Repeating {
  rule: RepeatRule | null;
  start: boolean;
  base: string;
  date: string;
  span: number;
  turn: number;
  last: boolean;
  born?: string;
  next_start?: string;
  next_due?: string;
  can: boolean;
}

const read = (date: string) => new Date(`${date}T00:00:00Z`);
const write = (date: Date) => date.toISOString().slice(0, 10);

export function addDays(date: string, amount: number): string {
  const day = read(date);
  day.setUTCDate(day.getUTCDate() + amount);

  return write(day);
}

/** 0 on Monday. */
export const weekdayOf = (date: string) => (read(date).getUTCDay() + 6) % 7;

/** The civil date of now somewhere. */
export const todayIn = (timeZone: string) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date());

/** What the drawer starts with, for a record of this date. */
export const newRule = (date: string, start: boolean): RepeatRule => ({
  every: 1,
  unit: start ? 'month' : 'week',
  weekdays: [weekdayOf(date)],
  by: 'date',
  day: read(date).getUTCDate(),
  nth: Math.min(5, Math.ceil(read(date).getUTCDate() / 7)),
  weekday: weekdayOf(date),
  end: 'never',
  until: '',
  count: 0,
  when: 'calendar',
  weekend: 'keep',
  name: '',
  ahead: start ? 7 : 0,
});

/** The day of the rule in the month that is so many months after a date. */
function inMonth(rule: RepeatRule, from: Date, months: number): string {
  const at = (day: number) => new Date(Date.UTC(from.getUTCFullYear(), from.getUTCMonth() + months, day));
  const last = new Date(Date.UTC(from.getUTCFullYear(), from.getUTCMonth() + months + 1, 0)).getUTCDate();
  if (rule.by === 'date') return write(at(Math.min(rule.day, last)));
  if (rule.nth === 5) return write(at(last - ((weekdayOf(write(at(last))) - rule.weekday + 7) % 7)));

  return write(at(1 + ((rule.weekday - weekdayOf(write(at(1))) + 7) % 7) + (rule.nth - 1) * 7));
}

/** Up to amount dates after base, before what settle does to them. */
export function nextDates(rule: RepeatRule, base: string, amount: number): string[] {
  const dates: string[] = [];
  const wanted = rule.end === 'count' ? Math.min(amount, rule.count) : amount;
  if (wanted < 1 || rule.every < 1) return dates;

  for (let step = 0; ; step += rule.every) {
    let some: string[];
    if (rule.unit === 'day') some = [addDays(base, step)];
    else if (rule.unit === 'week') {
      some = (rule.weekdays ?? []).map((day) => addDays(base, step * 7 - weekdayOf(base) + day));
      if (some.length === 0) return dates;
    } else some = [inMonth(rule, read(base), rule.unit === 'year' ? step * 12 : step)];

    for (const date of some) {
      if (date <= base) continue;
      if (rule.end === 'date' && (!rule.until || date > rule.until)) return dates;
      dates.push(date);
      if (dates.length === wanted) return dates;
    }
  }
}

/** The date of a turn after the rule for days without work. */
export const settle = (rule: RepeatRule, date: string, calendar: WorkCalendar) =>
  rule.weekend === 'monday' ? workday(calendar, date) : date;

/** The next turns as they come. Those that move to the same day are only one. */
export function nextTurns(rule: RepeatRule, base: string, amount: number, calendar: WorkCalendar): string[] {
  // Enough for a long holiday in the middle of a rule of every day.
  const dates = nextDates(rule, base, amount + 70).map((date) => settle(rule, date, calendar));

  return [...new Set(dates)].slice(0, amount);
}

/** The names of the months as the server writes them in the name of the next record. */
const months = () => t('core.format.months').split(',');

const MARKS = { '{month}': 'core.repeat.token_month', '{year}': 'core.repeat.token_year' } as const;

/** The name of a rule with its gaps in the language of the person, such as {mês}. */
export const localName = (name: string) =>
  Object.entries(MARKS).reduce((text, [mark, key]) => text.replaceAll(mark, `{${t(key)}}`), name);

export const storedName = (name: string) =>
  Object.entries(MARKS).reduce((text, [mark, key]) => text.replaceAll(`{${t(key)}}`, mark), name);

export const fillName = (name: string, date: string) =>
  name.replaceAll('{month}', months()[read(date).getUTCMonth()]).replaceAll('{year}', date.slice(0, 4));

/** The name of a record with the month and the year of its date as gaps, so that the next one is right. */
export const withGaps = (name: string, date: string) =>
  name
    .replace(new RegExp(`(^|[^\\p{L}])${months()[read(date).getUTCMonth()]}(?=$|[^\\p{L}])`, 'iu'), '$1{month}')
    .replace(new RegExp(`\\b${date.slice(0, 4)}\\b`), '{year}');

export function weekdayName(day: number, width: 'long' | 'short' = 'long'): string {
  // 5 January 1970 was a Monday.
  return new Intl.DateTimeFormat(currentLocale(), { weekday: width, timeZone: 'UTC' }).format(
    new Date(Date.UTC(1970, 0, 5 + day)),
  );
}

/** The rule in a sentence, without its period. */
export function describe(rule: RepeatRule, base: string): string {
  const parts = [t(`core.repeat.says_${rule.unit}`, { count: rule.every })];
  if (rule.unit === 'week') {
    const days = rule.weekdays ?? [];
    parts.push(
      t('core.repeat.on_days', {
        weekday: String(days[0]),
        days: formatList(days.map((day) => weekdayName(day))),
      }),
    );
  } else if (rule.unit !== 'day' && rule.by === 'weekday') {
    parts.push(
      t('core.repeat.on_nth', {
        weekday: String(rule.weekday),
        nth: String(rule.nth),
        name: weekdayName(rule.weekday),
      }),
    );
  } else if (rule.unit === 'month') parts.push(t('core.repeat.on_date', { day: rule.day }));
  else if (rule.unit === 'year') {
    const date = new Intl.DateTimeFormat(currentLocale(), { day: 'numeric', month: 'long', timeZone: 'UTC' });
    parts.push(t('core.repeat.on_day_month', { date: date.format(read(base)) }));
  }
  if (rule.end === 'date' && rule.until) parts.push(t('core.repeat.until_date', { date: formatDate(rule.until) }));
  if (rule.end === 'count') parts.push(t('core.repeat.times', { count: rule.count }));

  return parts.join(', ');
}
