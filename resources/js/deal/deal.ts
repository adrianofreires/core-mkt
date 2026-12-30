import {
  currencyPlaces,
  dealEnd,
  type Bill,
  type Deal,
  type DealLine,
  type Service,
  type Span,
} from '../../../web/ui-kit';
import { readMoney, writeMoney } from '../hours/time';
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

/** A copy of a service. Its price comes along only in the currency of the deal. */
export function lineFrom({ id, currency, template: _, ...service }: Service, now: string): DealLine {
  return { ...newLine(), ...service, service: id, price: currency === now ? service.price : 0 };
}

/** The usual price, when the line has another one in the same currency. */
export function usualPrice(line: DealLine, services: Service[], currency: string): number | null {
  const service = services.find(({ id }) => id && id === line.service);
  if (!service || service.bill !== line.bill || service.currency !== currency || !service.price) return null;

  return service.price === line.price ? null : service.price;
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

/** The same amounts in a currency with more or less decimal places: 5,000.00 in dollars is 5,000 in yen. */
export function rescale(deal: Deal, from: string, to: string): Deal {
  const by = 10 ** (currencyPlaces(to) - currencyPlaces(from));
  if (by === 1) return deal;
  const move = (amount: number) => (amount < 0 ? amount : Math.round(amount * by));

  return {
    ...deal,
    lines: deal.lines.map((line) => ({ ...line, price: move(line.price), least: move(line.least) })),
    parts: null, // Rounded, they may no longer add up.
  };
}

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
