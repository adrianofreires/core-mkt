import { usePage } from '@inertiajs/react';
import { currencyPlaces, currentLocale, formatMoney, type Money } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';

// Amounts in many currencies (EM-109). Nothing converts one to another, and nothing adds up two of them.

/** Those in which the agency charges, with the main one first. */
export const useCurrencies = () => usePage<SharedProps>().props.agency.currencies;

/** What somebody may choose: those of the agency that are free, and always the one that the amount already has. */
export const choicesOf = (currencies: string[], now: string, taken: string[] = []) =>
  [...new Set(currencies.includes(now) ? currencies : [...currencies, now])].filter(
    (one) => one && (one === now || !taken.includes(one)),
  );

/** A code with its symbol, such as "EUR (€)", for a narrow list. */
export function symbolled(currency: string, locale = currentLocale()): string {
  const symbol = new Intl.NumberFormat(locale, { style: 'currency', currency })
    .formatToParts(1)
    .find(({ type }) => type === 'currency')?.value;

  return !symbol || symbol === currency ? currency : `${currency} (${symbol})`;
}

/** What a list has in a currency, or 0: sdk.In. */
export const amountIn = (all: Money[] | null | undefined, currency: string) =>
  all?.find((one) => one.currency === currency)?.amount ?? 0;

/** Amounts of a list, such as "R$ 100,00 · € 20,00". */
export const formatAmounts = (all: Money[]) =>
  all.map(({ amount, currency }) => formatMoney(amount, currency)).join(' · ');

/** The same digits in a currency with more or less decimal places: what somebody typed as 5,000 stays 5,000. */
export const sameDigits = (amount: number, from: string, to: string) =>
  amount < 0 ? amount : Math.round(amount * 10 ** (currencyPlaces(to) - currencyPlaces(from)));

/** The same amount. Two without one are the same in any currency. */
export const sameMoney = (a: Money, b: Money) => a.amount === b.amount && (!a.amount || a.currency === b.currency);
