import { readFileSync } from 'node:fs';
import { expect, test } from 'vite-plus/test';
import { charges, dealEnd, monthly, once, totalOf, type Deal, type DealLine } from './billing';

interface Case {
  why: string;
  start: string;
  end: string;
  until?: string;
  deal: Omit<Deal, 'lines' | 'first' | 'parts'> & { month: number; once: number };
  charges: number;
  partial: number;
  total: number | null;
  monthly: [string, number, string, string][];
  installments: [string, number][];
}

// Go reads them too.
const cases = JSON.parse(readFileSync(new URL('./testdata/billing.json', import.meta.url), 'utf8')) as Case[];

const line = (part: Partial<DealLine>): DealLine => ({
  service: '',
  name: 'A',
  includes: '',
  excludes: '',
  term: '',
  needs: '',
  money: 'agency',
  bill: 'month',
  quantity: 1,
  price: 0,
  percent: 0,
  base: '',
  least: 0,
  ...part,
});

test.each(cases)('$why', ({ start, end, until, deal: { month, once: sum, ...about }, ...want }) => {
  const deal: Deal = {
    ...about,
    first: '',
    parts: null,
    lines: [
      line({ price: month }),
      line({ bill: 'once', price: sum }),
      line({ money: 'others', price: 777 }),
      line({ bill: 'share', percent: 1500, least: 100 }),
    ],
  };
  const span = { start, end };
  const all = charges(deal, span, until);
  expect(all).toHaveLength(want.charges);
  expect(all.filter((one) => one.partial)).toHaveLength(want.partial);
  expect(totalOf(deal, span)).toBe(want.total);
  const some = monthly(deal, span, until).slice(0, want.monthly.length);
  expect(some.map((one) => [one.due, one.amount, one.from, one.to])).toEqual(want.monthly);
  expect(once(deal, span).map((one) => [one.due, one.amount])).toEqual(want.installments);
});

test('how long a deal lasts', () => {
  expect(dealEnd('2027-01-15', '12', '')).toBe('2028-01-14');
  expect(dealEnd('2027-08-31', '6', '')).toBe('2028-02-28');
  expect(dealEnd('2027-01-15', 'date', '2027-03-01')).toBe('2027-03-01');
  expect(dealEnd('2027-01-15', 'open', '2027-03-01')).toBe('');
});
