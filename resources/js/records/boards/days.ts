import { currentLocale } from '../../../../web/ui-kit';

// Civil dates such as 2026-03-01, which have no time zone: the same day everywhere.

const at = (date: string) => Date.parse(`${date}T00:00:00Z`);
const DAY = 86_400_000;

export const addDays = (date: string, days: number): string =>
  new Date(at(date) + days * DAY).toISOString().slice(0, 10);

export const daysBetween = (from: string, to: string): number => Math.round((at(to) - at(from)) / DAY);

export const firstOfMonth = (date: string): string => `${date.slice(0, 7)}-01`;

/** The first day of another month. */
export function addMonths(date: string, months: number): string {
  const first = new Date(at(firstOfMonth(date)));
  first.setUTCMonth(first.getUTCMonth() + months);

  return first.toISOString().slice(0, 10);
}

interface WeekInfo {
  firstDay: number;
}

// Regions where the week starts on Sunday, for browsers without the week of Intl.Locale.
const SUNDAY =
  'AG AS BD BR BS BT BW BZ CA CO DM DO ET GT GU HK HN ID IL IN JM JP KE KH KR LA MH MM MO MT MX MZ NI NP PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW'.split(
    ' ',
  );

/** How many days before a date its week starts, in the language of the page. */
export function daysIntoWeek(date: string, locale = currentLocale()): number {
  const known = new Intl.Locale(locale).maximize() as Intl.Locale & {
    getWeekInfo?: () => WeekInfo;
    weekInfo?: WeekInfo;
  };
  const first = (known.getWeekInfo?.() ?? known.weekInfo)?.firstDay ?? (SUNDAY.includes(known.region ?? '') ? 7 : 1);

  return (new Date(at(date)).getUTCDay() - (first % 7) + 7) % 7;
}

/** The days of the grid of a month: whole weeks, five or six of them. */
export function monthGrid(date: string, locale = currentLocale()): string[] {
  const first = firstOfMonth(date);
  const start = addDays(first, -daysIntoWeek(first, locale));
  const weeks = addDays(start, 35).slice(0, 7) === first.slice(0, 7) ? 6 : 5;

  return Array.from({ length: weeks * 7 }, (_, index) => addDays(start, index));
}

export function weekGrid(date: string, locale = currentLocale()): string[] {
  const start = addDays(date, -daysIntoWeek(date, locale));

  return Array.from({ length: 7 }, (_, index) => addDays(start, index));
}

export const dayAs = (date: string, options: Intl.DateTimeFormatOptions, locale = currentLocale()): string =>
  new Intl.DateTimeFormat(locale, { timeZone: 'UTC', ...options }).format(new Date(at(date)));

/** A day in a few letters, such as 5 Mar. */
export const shortDay = (date: string): string => dayAs(date, { day: 'numeric', month: 'short' });
