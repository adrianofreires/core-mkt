// What someone pays, and when: the same as sdk/billing.go. Both follow the cases of testdata/billing.json.

export type Bill = 'month' | 'once' | 'share';
export type MoneyOf = 'agency' | 'others';

/** An amount in minor units: sdk.Money. */
export interface Money {
  amount: number;
  currency: string;
}

/** What somebody gets for the price: sdk.Scope. */
export interface Scope {
  includes: string;
  excludes: string;
  term: string;
  needs: string;
}

/** Amounts are in minor units, and percent in hundredths, so 1500 is 15%. */
export interface DealLine extends Scope {
  /** The same from one version of the deal to the next. The server gives one to a new line. */
  id?: string;
  /** The ID of the one of the catalog that it came from, or empty. */
  service: string;
  name: string;
  money: MoneyOf;
  bill: Bill;
  quantity: number;
  price: number;
  percent: number;
  base: string;
  /** The smallest commission per month. */
  least: number;
  /** How many pieces go to each channel: per month, or in all when it is charged once. */
  pieces?: DealPieces[];
  /** Also saves a new line in the catalog. */
  keep?: boolean;
}

/** sdk.DealPieces. The server writes the name. */
export interface DealPieces {
  channel: string;
  name: string;
  count: number;
}

export interface Installment {
  due: string;
  amount: number;
}

export interface Deal {
  lines: DealLine[];
  every: number;
  day: number;
  when: 'before' | 'after';
  part: 'start' | 'days' | 'skip';
  split: number;
  first: string;
  parts: Installment[] | null;
}

/** The first and the last day. Without a last one, it goes on. */
export interface Span {
  start: string;
  end: string;
}

export interface Charge {
  due: string;
  amount: number;
  from?: string;
  to?: string;
  partial?: boolean;
  number?: number;
  of?: number;
}

/** A service of the catalog: sdk.Service. */
export interface Service extends Scope {
  id: string;
  name: string;
  money: MoneyOf;
  bill: Bill;
  /** One in each currency, or none: nothing converts one to another. */
  prices: Money[];
  percent: number;
  base: string;
  /** The template with the tasks that it brings to a project, or empty. */
  template: string;
}

export const EVERY = [1, 3, 6, 12];
export const MAX_LINES = 50;
export const MAX_INSTALLMENTS = 60;
export const MAX_QUANTITY = 9999;
export const MAX_PIECES = 999;
export const MAX_AMOUNT = 1_000_000_000_000;

export const lineAmount = (line: DealLine) => line.quantity * line.price;

/** What the lines of a kind cost each time. A commission has no amount. */
export const sumOf = (deal: Deal, bill: Bill, money: MoneyOf = 'agency') =>
  bill === 'share'
    ? 0
    : deal.lines
        .filter((line) => line.bill === bill && line.money === money)
        .reduce((sum, line) => sum + lineAmount(line), 0);

const at = (day: string) => new Date(`${day}T00:00:00Z`);
const iso = (date: Date) => date.toISOString().slice(0, 10);

/** A month without the day uses its last one. With to it goes to that day, whatever that of the date is. */
export function addMonths(day: string, months: number, to = 0): string {
  const from = at(day);
  const last = new Date(Date.UTC(from.getUTCFullYear(), from.getUTCMonth() + months + 1, 0));
  last.setUTCDate(Math.min(to || from.getUTCDate(), last.getUTCDate()));

  return iso(last);
}

function plusDays(day: string, count: number): string {
  const date = at(day);
  date.setUTCDate(date.getUTCDate() + count);

  return iso(date);
}

const daysOf = (from: string, to: string) => Math.round((at(to).getTime() - at(from).getTime()) / 864e5) + 1;

/** Half up, with whole numbers, as sdk.Prorate. */
const prorate = (amount: number, days: number, whole: number) =>
  Number((2n * BigInt(amount) * BigInt(days) + BigInt(whole)) / (2n * BigInt(whole)));

function dueFrom(date: string, day: number): string {
  const month = `${date.slice(0, 8)}01`;
  const due = addMonths(month, 0, day);

  return due >= date ? due : addMonths(month, 1, day);
}

/** The charges of what repeats. A deal without an end has those that start until a date. */
export function monthly(deal: Deal, { start, end }: Span, until = ''): Charge[] {
  const sum = sumOf(deal, 'month');
  const limit = end || until;
  const all: Charge[] = [];
  if (!sum || !start || limit < start) return all;
  const add = (from: string, to: string, amount: number, days: number, whole: number) =>
    all.push({
      from,
      to,
      amount: days < whole ? prorate(amount, days, whole) : amount,
      partial: days < whole,
      due: deal.when === 'after' ? dueFrom(plusDays(to, 1), deal.day) : dueFrom(from, deal.day),
    });
  // Without an end the last period is whole, because nothing cuts it.
  const lastOf = (to: string) => (end && end < to ? end : to);

  if (deal.every > 1 || deal.part === 'start' || start.endsWith('-01')) {
    for (let i = 0, from = start; from <= limit; from = addMonths(start, ++i * deal.every)) {
      const to = plusDays(addMonths(start, (i + 1) * deal.every), -1);
      add(from, lastOf(to), sum * deal.every, daysOf(from, lastOf(to)), daysOf(from, to));
    }

    return all;
  }
  for (let from = start; from <= limit;) {
    const month = `${from.slice(0, 8)}01`;
    const to = plusDays(addMonths(month, 1), -1);
    const whole = daysOf(month, to);
    const days = daysOf(from, lastOf(to));
    if (from !== start || days === whole || deal.part !== 'skip') add(from, lastOf(to), sum, days, whole);
    from = plusDays(to, 1);
  }

  return all;
}

/** Equal parts, a month from each other, which add up to the cent. */
export function divide(sum: number, split: number, first: string): Installment[] {
  const count = Math.max(1, Math.min(split, MAX_INSTALLMENTS));

  return Array.from({ length: count }, (_, i) => ({
    due: first && addMonths(first, i),
    amount: Math.floor(sum / count) + (i < sum % count ? 1 : 0),
  }));
}

/** The parts of what is charged only one time. */
export function once(deal: Deal, { start }: Span): Charge[] {
  const sum = sumOf(deal, 'once');
  if (!sum) return [];
  const parts = deal.parts?.length ? deal.parts : divide(sum, deal.split, deal.first || start);

  return parts.map((part, i) => ({ ...part, number: i + 1, of: parts.length }));
}

/** All of them, in the order in which they are due. */
export const charges = (deal: Deal, span: Span, until = ''): Charge[] =>
  [...once(deal, span), ...monthly(deal, span, until)].toSorted((a, b) => (a.due < b.due ? -1 : a.due > b.due ? 1 : 0));

/** What the agency receives from the first day to the last one, without commissions. Null without an end. */
export const totalOf = (deal: Deal, span: Span): number | null =>
  span.end ? monthly(deal, span).reduce((sum, charge) => sum + charge.amount, 0) + sumOf(deal, 'once') : null;

/** The last day of a deal that lasts a number of months, until a date, or without an end: sdk.DealEnd. */
export function dealEnd(start: string, lasts: string, end: string): string {
  if (lasts === 'open') return '';
  if (lasts === 'date') return end;

  return start && Number(lasts) ? plusDays(addMonths(start, Number(lasts)), -1) : '';
}
