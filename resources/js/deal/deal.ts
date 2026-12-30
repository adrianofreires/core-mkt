import {
  dealEnd,
  type Bill,
  type Deal,
  type DealLine,
  type Service,
  type Span,
} from '../../../web/ui-kit';
import { readMoney, writeMoney } from '../hours/time';
import { amountIn } from '../money/money';
import type { Values } from '../records/fields';
import type { Option } from '../records/types';
import { decimalOf, decimalText } from '../records/numbers';

/** What the server says about the field: sdk.DealForm. The first four name other fields of the form. */
export interface DealForm {
  start: string;
  lasts: string;
  end: string;
  currency: string;
  services: Service[] | null;
  /** Where the pieces of a service may go. */
  channels?: Option[];
  /** The person may add a line to the catalog. */
  keeps?: boolean;
  /** The currency of the country, and what to know about any other one. */
  home?: string;
  /** It changes a deal in force, so only the day of the charges is there: sdk.DealForm. */
  changes?: boolean;
  foreign?: string;
}

/** What nobody can read as a number. The server refuses it, so a mistake never becomes another amount. */
export const WRONG = -1;

export const BILLS: Bill[] = ['month', 'once', 'share'];

export const readDeal = (value: string | undefined): Deal => JSON.parse(value || '{"lines":[]}') as Deal;

export const spanOf = (form: DealForm, values: Values): Span => {
  const start = values[form.start]?.[0] ?? '';

  return { start, end: dealEnd(start, values[form.lasts]?.[0] ?? '', values[form.end]?.[0] ?? '') };
};

/** How many pieces per month the services have in all. */
export const piecesOf = (deal: Deal) =>
  deal.lines
    .filter((line) => line.bill !== 'once')
    .reduce((sum, line) => sum + (line.pieces ?? []).reduce((all, { count }) => all + count, 0), 0);

const EMPTY = { includes: '', excludes: '', term: '', needs: '' };

export const newLine = (): DealLine => ({
  ...EMPTY,
  service: '',
  name: '',
  money: 'agency',
  bill: 'month',
  quantity: 1,
  price: 0,
  percent: 0,
  base: '',
  least: 0,
});

/** A copy of a service, with its price in the currency of the deal, or without one. */
export function lineFrom({ id, prices, template: _, ...service }: Service, currency: string): DealLine {
  return { ...newLine(), ...service, service: id, price: amountIn(prices, currency) };
}

/** The service of the catalog that a line came from, while both are charged the same way. */
const sourceOf = (line: DealLine, services: Service[]) =>
  services.find(({ id, bill }) => id && id === line.service && bill === line.bill);

/** The usual price, when the line has another one. */
export function usualPrice(line: DealLine, services: Service[], currency: string): number | null {
  const usual = amountIn(sourceOf(line, services)?.prices, currency);

  return usual && usual !== line.price ? usual : null;
}

/** The currencies of the usual prices, when none is in that of the deal. */
export function onlyIn(line: DealLine, services: Service[], currency: string): string[] {
  const prices = sourceOf(line, services)?.prices ?? [];

  return amountIn(prices, currency) ? [] : prices.map((price) => price.currency);
}

/** What each line had in each currency that somebody chose, by the key of the line. */
export type Kept = Record<number, Record<string, Pick<DealLine, 'service' | 'price' | 'least'>>>;

/**
 * The deal in another currency (EM-107). A number never goes from one to another: a line gets what it had when the deal
 * was in this one, or its price in the catalog, or none.
 */
export function reprice(deal: Deal, keys: number[], kept: Kept, from: string, to: string, services: Service[]) {
  const now: Kept = { ...kept };
  const lines = deal.lines.map((line, at) => {
    const { service, price, least } = line;
    now[keys[at]] = { ...kept[keys[at]], [from]: { service, price, least } };
    const before = now[keys[at]][to];
    if (before?.service === service) return { ...line, price: before.price, least: before.least };

    return { ...line, price: amountIn(sourceOf(line, services)?.prices, to), least: 0 };
  });

  // What is charged once is divided again.
  return { deal: { ...deal, lines, ...(deal.parts && { parts: null }) }, kept: now };
}

/** Changes a deal keeping its rules: other amounts need other parts, and what is wrong counts as nothing. */
export const counted = (deal: Deal): Deal => ({
  ...deal,
  lines: deal.lines.map((line) => ({
    ...line,
    price: Math.max(line.price, 0),
    quantity: Math.max(line.quantity, 0),
    least: Math.max(line.least, 0),
  })),
  parts: deal.parts?.map((part) => ({ ...part, amount: Math.max(part.amount, 0) })) ?? null,
});

export const readAmount = (text: string, currency: string) => readMoney(text, currency) ?? WRONG;
export const writeAmount = writeMoney;

/** Reads a percentage in hundredths, with up to two decimal places. */
export function readPercent(text: string, locale?: string): number {
  if (!text.trim()) return 0;
  const number = decimalOf(text, locale ? { locale } : {});
  const [whole, part = ''] = (number ?? '').split('.');

  return number === null || number.startsWith('-') || part.length > 2 ? WRONG : Number(whole + part.padEnd(2, '0'));
}

export const writePercent = (hundredths: number, locale?: string) =>
  hundredths ? decimalText(String(hundredths / 100), false, locale) : '';
