import { currentLocale } from '../../../web/ui-kit';

/** Minutes as people write them, the same as sdk.Clock: 1h05. */
export const clock = (minutes: number) => `${Math.floor(minutes / 60)}h${String(minutes % 60).padStart(2, '0')}`;

/** After how many minutes a timer may have been forgotten: timesheet.Long. */
export const LONG = 8 * 60;
const DAY = 24 * 60;

/**
 * Reads the time that someone typed: 1h30, 1:30, 90 min, or 1,5 h. A number alone is hours up to 12, and
 * minutes from there on. What is not a time is 0.
 */
export function readTime(text: string): number {
  const clean = text.toLowerCase().replace(/\s+/g, '').replace(',', '.');
  let found = /^(\d{1,2})(?:h|:)(\d{1,2})?(?:m|min)?$/.exec(clean);
  if (found) {
    const minutes = Number(found[2] ?? 0);

    return minutes < 60 ? Number(found[1]) * 60 + minutes : 0;
  }
  found = /^(\d+)(?:m|min)$/.exec(clean);
  if (found) return Number(found[1]);
  found = /^(\d*\.\d+)h?$/.exec(clean);
  if (found) return Math.round(Number(found[1]) * 60);
  if (!/^\d+$/.test(clean)) return 0;

  return Number(clean) <= 12 ? Number(clean) * 60 : Number(clean);
}

/** The time is more than a day has. */
export const isTooLong = (minutes: number) => minutes > DAY;

const placesOf = (currency: string) =>
  new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2;

/**
 * Reads an amount in minor units, with a comma or a point before the cents: 1.234,50 or 1,234.50. Nothing
 * typed is 0, and what is not an amount is undefined.
 */
export function readMoney(text: string, currency: string): number | undefined {
  const clean = text.replace(/\s/g, '');
  if (!clean) return 0;
  if (!/^\d[\d.,]*$/.test(clean)) return undefined;
  const places = placesOf(currency);
  const at = Math.max(clean.lastIndexOf(','), clean.lastIndexOf('.'));
  const cents = at < 0 ? '' : clean.slice(at + 1);
  const mark = clean[at];
  const once = clean.indexOf(mark) === at;
  // Three digits after a single mark are thousands, unless the currency has that many places.
  const decimal = at >= 0 && once && cents.length <= places && cents.length > 0;
  const whole = (decimal ? clean.slice(0, at) : clean).replace(/[.,]/g, '');
  if (!decimal && at >= 0 && !/^\d{1,3}([.,]\d{3})+$/.test(clean)) return undefined;

  return Number(whole + (decimal ? cents : '').padEnd(places, '0'));
}

/** An amount as someone would type it in a field, without the symbol. */
export function writeMoney(minor: number, currency: string, locale = currentLocale()): string {
  if (!minor) return '';
  const places = placesOf(currency);

  return new Intl.NumberFormat(locale, { minimumFractionDigits: places, useGrouping: false }).format(
    minor / 10 ** places,
  );
}

const at = (day: string) => new Date(`${day}T00:00:00Z`);

export function addDays(day: string, count: number): string {
  const date = at(day);
  date.setUTCDate(date.getUTCDate() + count);

  return date.toISOString().slice(0, 10);
}

/** The civil date of now in a time zone. */
export const todayIn = (timeZone: string) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date());

/** A part of a civil date, such as its weekday. */
export const dayPart = (day: string, options: Intl.DateTimeFormatOptions, locale = currentLocale()) =>
  new Intl.DateTimeFormat(locale, { timeZone: 'UTC', ...options }).format(at(day));

/** A civil date without its year. */
export const shortDay = (day: string, locale?: string) =>
  dayPart(day, { day: 'numeric', month: 'short' }, locale).replace('.', '').replace(' de ', ' ');

/** Half hours: an estimate is never exact to the minute. */
export const halfHours = (minutes: number) => Math.round(minutes / 30) / 2;

/** The name of a currency after an amount, such as "reais". */
export function currencyWords(currency: string, locale = currentLocale()) {
  const words =
    new Intl.NumberFormat(locale, { style: 'currency', currency, currencyDisplay: 'name' })
      .formatToParts(2)
      .find(({ type }) => type === 'currency')?.value ?? currency;
  // Only Portuguese gets a capital that it would not have in the middle of a sentence.
  return locale.startsWith('pt') ? words.toLocaleLowerCase(locale) : words;
}
