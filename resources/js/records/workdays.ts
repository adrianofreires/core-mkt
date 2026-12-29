import { usePage } from '@inertiajs/react';
import { addDays, dayAs, shortDay } from './boards/days';

// The days of sdk/workdays.go, for what the screens show before the server answers. Both follow
// web/ui-kit/testdata/workdays.json.

/** One day or more in a row when the agency does not work: sdk.Holiday. */
export interface Holiday {
  name: string;
  from: string;
  to: string;
  yearly: boolean;
}

export interface WorkCalendar {
  /** From 0 on Monday to 6 on Sunday. */
  week: number[];
  holidays: Holiday[];
}

const USUAL: WorkCalendar = { week: [0, 1, 2, 3, 4], holidays: [] };
const FARTHEST = 366;

/** On which days the agency works, on the pages of records. */
export const useWorkdays = () => usePage<{ workdays?: WorkCalendar }>().props.workdays ?? USUAL;

/** 0 on Monday. */
export const weekdayOf = (date: string) => (new Date(`${date}T00:00:00Z`).getUTCDay() + 6) % 7;

function has({ from, to, yearly }: Holiday, date: string): boolean {
  if (!yearly) return from <= date && date <= to;
  const [first, last, day] = [from.slice(5), to.slice(5), date.slice(5)];
  // It goes into the next year.
  if (from.slice(0, 4) < to.slice(0, 4)) return day >= first || day <= last;

  return first <= day && day <= last;
}

export const holidayOn = <T extends Holiday>(holidays: T[], date: string): T | undefined =>
  holidays.find((one) => has(one, date));

export const works = ({ week, holidays }: WorkCalendar, date: string) =>
  week.includes(weekdayOf(date)) && !holidayOn(holidays, date);

/** The date itself, or the first one after it with work. */
export function workday(calendar: WorkCalendar, date: string): string {
  let day = date;
  for (let tries = 0; tries < FARTHEST; tries++) {
    if (works(calendar, day)) return day;
    day = addDays(day, 1);
  }

  return date;
}

/** The holidays that take days with work from a stretch of time, with the days that each one takes. */
export function skipped({ week, holidays }: WorkCalendar, from: string, to: string): Holiday[] {
  const found = new Map<Holiday, Holiday>();
  for (let day = from, count = 0; day <= to && count < FARTHEST; day = addDays(day, 1), count++) {
    const one = week.includes(weekdayOf(day)) && holidayOn(holidays, day);
    if (one) found.set(one, { ...one, from: found.get(one)?.from ?? day, to: day });
  }

  return [...found.values()];
}

const real = (date: string) => {
  const day = new Date(`${date}T00:00:00Z`);

  return !Number.isNaN(day.getTime()) && day.toISOString().slice(0, 10) === date;
};

/** A holiday of every year on the dates that start in one of them, or nothing in a year without it. */
export function inYear<T extends Holiday>(holiday: T, year: number): T | undefined {
  const span = Number(holiday.to.slice(0, 4)) - Number(holiday.from.slice(0, 4));
  let from = `${year}${holiday.from.slice(4)}`;
  let to = `${year + span}${holiday.to.slice(4)}`;
  // Only 29 February does not exist every year.
  if (!real(from) && !real(to)) return undefined;
  if (!real(from)) from = `${year}-03-01`;
  if (!real(to)) to = `${year + span}-02-28`;

  return { ...holiday, from, to };
}

/** A holiday of every year on its next dates, and any other one as it is. */
export function nextOf<T extends Holiday>(holiday: T, today: string): T {
  if (!holiday.yearly) return holiday;
  const now = Number(today.slice(0, 4));
  for (let year = now - 1; year < now + 9; year++) {
    const one = inYear(holiday, year);
    if (one && one.to >= today) return one;
  }

  return holiday;
}

/** The days of a holiday in a few letters: 25 Dec, or 24 to 31 Dec. */
export const spanOf = ({ from, to }: Holiday): string => {
  if (from === to) return shortDay(from);

  return from.slice(0, 7) === to.slice(0, 7)
    ? `${dayAs(from, { day: 'numeric' })}–${shortDay(to)}`
    : `${shortDay(from)} – ${shortDay(to)}`;
};
