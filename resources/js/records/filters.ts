import { formatDate, moduleText, t } from '../../../web/ui-kit';
import { decimalText } from './numbers';
import { optionText, type Filter, type Period, type View } from './types';

/** The values of each filter, by its name. */
export type Chosen = Record<string, string[]>;

export const chosenOf = (filters: Filter[]): Chosen =>
  Object.fromEntries(filters.map((filter) => [filter.name, filter.value ?? []]));

export const usedOf = (filters: Filter[], chosen: Chosen): Filter[] =>
  filters.filter((filter) => chosen[filter.name]?.length);

const sameValues = (a: string[] = [], b: string[] = []) =>
  a.length === b.length && a.every((value) => b.includes(value));

export const sameChosen = (filters: Filter[], a: Chosen, b: Chosen): boolean =>
  filters.every(({ name }) => sameValues(a[name], b[name]));

interface Place {
  tab?: string;
  search: string;
  after?: string;
  view?: View;
  period?: Period;
}

/**
 * The address of a list. A filter with its usual value stays out of it, and one that has a usual value but
 * was cleared comes empty.
 */
export function queryOf(
  filters: Filter[],
  chosen: Chosen,
  { tab, search, after, view, period }: Place,
): URLSearchParams {
  const query = new URLSearchParams();
  if (tab) query.set('tab', tab);
  if (view) query.set('view', view);
  if (view === 'calendar' && period) {
    if (period.by !== 'month') query.set('by', period.by);
    if (period.at) query.set('at', period.at);
  }
  if (search) query.set('search', search);
  for (const { name, usual } of filters) {
    const values = chosen[name] ?? [];
    if (sameValues(values, usual)) continue;
    if (values.length === 0) query.set(name, '');
    for (const value of values) query.append(name, value);
  }
  if (after) query.set('after', after);

  return query;
}

/** The choices of a filter of dates: see sdk.DayChoice. */
export const DAYS = ['late', 'today', 'week', 'month', 'none'] as const;

export function dayText(filter: Filter, choice: string): string {
  switch (choice) {
    case 'late':
      return t('core.filters.late');
    case 'today':
      return t('core.records.today');
    case 'week':
      return t('core.filters.week');
    case 'month':
      return t('core.filters.month');
    case 'none':
      return filter.none ? moduleText(filter.none) : t('core.filters.no_date');
  }
  const [from, to] = rangeOf(choice);
  if (from && to) return t('core.filters.range', { from: formatDate(from), to: formatDate(to) });

  return from ? t('core.filters.since', { from: formatDate(from) }) : t('core.filters.until', { to: formatDate(to) });
}

/** The two ends of a range such as 2026-03-01..2026-03-31. Anything else has none. */
export function rangeOf(choice = ''): [string, string] {
  const [from, to] = choice.split('..');

  return to === undefined ? ['', ''] : [from, to];
}

/** For the records without a value in a custom field, and what comes before a text to look for: custom.None. */
export const NO_VALUE = 'none';
export const CONTAINS = '~';

/** What someone wrote in a filter without choices. */
function writtenText(filter: Filter, value: string): string {
  if (value === NO_VALUE) return moduleText(filter.none ?? '');
  if (filter.kind === 'text') return t('core.fields.contains_text', { text: value.replace(CONTAINS, '') });
  const [range, currency] = value.split(' ');
  const [from, to] = rangeOf(range).map((end) => {
    const text = filter.kind === 'number' ? decimalText(end) : end;

    return text && currency ? `${currency} ${text}` : text;
  });
  if (from && to) return t('core.filters.range', { from, to });

  return from ? t('core.filters.since', { from }) : t('core.filters.until', { to });
}

/** What a filter says in a few words. */
export function chosenText(filter: Filter, values: string[]): string {
  if (filter.dates) return dayText(filter, values[0]);
  const names = values.map((value) => {
    if (filter.kind) return writtenText(filter, value);
    const option = filter.options?.find((one) => one.value === value);

    // A saved filter may name a record that the list does not have any more.
    return option ? optionText(option) : t('core.filters.gone');
  });
  if (names.length === 2) return t('core.filters.either', { first: names[0], second: names[1] });

  return names.length > 2 ? t('core.filters.and_more', { name: names[0], count: names.length - 1 }) : (names[0] ?? '');
}

/** A text without accents and in lowercase, to search in it. */
export const plain = (text: string): string => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim();
