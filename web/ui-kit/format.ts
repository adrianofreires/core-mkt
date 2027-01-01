import { currentLocale } from './i18n';

// Regional formats of the page's language (ADR-04), with the browser's own Intl.

/**
 * Money arrives in minor units (ADR-02). The decimal places come from the currency, and the
 * digits never pass through a floating point number.
 */
export function formatMoney(minorUnits: bigint | number, currency: string, locale = currentLocale()): string {
  const format = new Intl.NumberFormat(locale, { style: 'currency', currency });
  const places = format.resolvedOptions().maximumFractionDigits ?? 0;
  const units = BigInt(minorUnits);
  const digits = (units < 0n ? -units : units).toString().padStart(places + 1, '0');
  const whole = digits.slice(0, digits.length - places);
  const decimal = places > 0 ? `${whole}.${digits.slice(-places)}` : whole;

  return format.format(`${units < 0n ? '-' : ''}${decimal}` as Intl.StringNumericLiteral);
}

/** An amount without its currency, for a table that says it once. With whole, also without the cents. */
export function formatAmount(minorUnits: number, currency: string, whole = false, locale = currentLocale()): string {
  const digits =
    new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2;
  const shown = whole ? 0 : digits;
  const amount = Number((minorUnits / 10 ** digits).toFixed(shown));

  return new Intl.NumberFormat(locale, { minimumFractionDigits: shown, maximumFractionDigits: shown })
    .format(amount === 0 ? 0 : amount)
    .replace('-', '−');
}

/** A number, with the same decimal places every time when a column needs it. */
export function formatNumber(value: number | bigint, locale = currentLocale(), places?: number): string {
  return new Intl.NumberFormat(locale, { minimumFractionDigits: places, maximumFractionDigits: places }).format(value);
}

/** An instant in UTC, shown in a time zone. */
export function formatDateTime(instant: string | Date, timeZone: string, locale = currentLocale()): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone }).format(
    new Date(instant),
  );
}

/**
 * A civil date with its time, such as 2026-03-01T09:00. It is the same in every time zone. The short one, for a
 * line with little room, has no year.
 */
export function formatMoment(at: string, short = false, locale = currentLocale()): string {
  const look: Intl.DateTimeFormatOptions = short
    ? { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }
    : { dateStyle: 'medium', timeStyle: 'short' };

  return new Intl.DateTimeFormat(locale, { ...look, timeZone: 'UTC' }).format(new Date(`${at}:00Z`));
}

/** A civil date, such as 2026-03-01. It has no time zone, so it is the same day everywhere. */
export function formatDate(date: string, locale = currentLocale()): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' }).format(
    new Date(`${date}T00:00:00Z`),
  );
}

/** A month such as 2026-03, with its name and its year. */
export function formatMonth(month: string, locale = currentLocale()): string {
  return new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(`${month}-01T00:00:00Z`),
  );
}

/** Hundredths of a percent, always with two places, such as 3.65% for 365. */
export function formatPercent(hundredths: number, locale = currentLocale()): string {
  return new Intl.NumberFormat(locale, { style: 'percent', minimumFractionDigits: 2 }).format(hundredths / 10000);
}

/** Tenths of a percent, always with one place, such as 12.5% for 125. */
export function formatTenths(tenths: number, locale = currentLocale()): string {
  return new Intl.NumberFormat(locale, { style: 'percent', minimumFractionDigits: 1 })
    .format(tenths / 1000)
    .replace('-', '−');
}

/** The size of a file, such as 2.4 MB. */
export function formatSize(bytes: number, locale = currentLocale()): string {
  const units = ['kilobyte', 'megabyte', 'gigabyte'];
  let size = Math.max(bytes, bytes > 0 ? 1024 : 0) / 1024;
  let at = 0;
  for (; at < units.length - 1 && Math.round(size) >= 1024; at++) size /= 1024;

  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: units[at],
    unitDisplay: 'short',
    maximumFractionDigits: at === 0 ? 0 : 1,
  }).format(size);
}

/** Names in a sentence, such as "Ana, Bia, and Caio". */
export function formatList(names: string[], locale = currentLocale()): string {
  return new Intl.ListFormat(locale).format(names);
}

/** Names of whom one is enough, such as "Ana or Bia". */
export function formatChoice(names: string[], locale = currentLocale()): string {
  return new Intl.ListFormat(locale, { type: 'disjunction' }).format(names);
}

/** How many decimal places a currency has. */
export function currencyPlaces(currency: string): number {
  if (!/^[A-Z]{3}$/.test(currency)) return 2;

  return new Intl.NumberFormat('en', { style: 'currency', currency }).resolvedOptions().maximumFractionDigits ?? 2;
}

/** A currency in a list of choices, such as "Euro (EUR)". */
export function currencyText(currency: string, locale = currentLocale()): string {
  return `${currencyName(currency, locale)} (${currency})`;
}

export function currencyName(currency: string, locale = currentLocale()): string {
  return new Intl.DisplayNames(locale, { type: 'currency' }).of(currency) ?? currency;
}

/** The name of an ISO 3166-1 country, such as BR. */
export function countryName(country: string, locale = currentLocale()): string {
  return new Intl.DisplayNames(locale, { type: 'region' }).of(country) ?? country;
}

export function languageName(locale: string): string {
  return new Intl.DisplayNames(locale, { type: 'language' }).of(locale) ?? locale;
}
