import { describe, expect, it } from 'vite-plus/test';
import type { Deal, Service } from '../../../web/ui-kit';
import {
  WRONG,
  counted,
  lineFrom,
  newLine,
  piecesOf,
  readAmount,
  readPercent,
  onlyIn,
  reprice,
  usualPrice,
  writePercent,
} from './deal';

const service: Service = {
  template: '',
  id: 's1',
  name: 'Social media',
  includes: '12 posts',
  excludes: 'Ads',
  term: '5 days',
  needs: 'Photos',
  money: 'agency',
  bill: 'month',
  prices: [
    { amount: 320000, currency: 'BRL' },
    { amount: 60000, currency: 'EUR' },
  ],
  percent: 0,
  base: '',
};

const deal = (lines: Deal['lines']): Deal => ({
  lines,
  every: 1,
  day: 10,
  when: 'before',
  part: 'start',
  split: 1,
  first: '',
  parts: null,
});

describe('a line from the catalog', () => {
  it('copies the scope, and the price only in the same currency', () => {
    expect(lineFrom(service, 'BRL')).toMatchObject({
      service: 's1',
      price: 320000,
      quantity: 1,
      includes: '12 posts',
      excludes: 'Ads',
      term: '5 days',
      needs: 'Photos',
    });
    expect(lineFrom(service, 'EUR').price).toBe(60000);
    expect(lineFrom(service, 'USD').price).toBe(0);
    expect(lineFrom(service, 'BRL')).not.toHaveProperty('prices');
  });

  it('says the usual price only when another one is there', () => {
    const line = lineFrom(service, 'BRL');
    expect(usualPrice(line, [service], 'BRL')).toBeNull();
    expect(usualPrice({ ...line, price: 300000 }, [service], 'BRL')).toBe(320000);
    expect(usualPrice({ ...line, price: 300000 }, [service], 'USD')).toBeNull();
    expect(usualPrice({ ...line, service: '', price: 1 }, [service], 'BRL')).toBeNull();
  });
});

describe('numbers', () => {
  it('never turns a mistake into another amount', () => {
    expect(readAmount('abc', 'BRL')).toBe(WRONG);
    expect(readAmount('', 'BRL')).toBe(0);
    expect(readAmount('1.234,50', 'BRL')).toBe(123450);
    expect(counted(deal([{ ...newLine(), price: WRONG }])).lines[0].price).toBe(0);
  });

  it('reads and writes percentages', () => {
    expect(readPercent('12,5', 'pt-BR')).toBe(1250);
    expect(readPercent('0,05', 'pt-BR')).toBe(5);
    expect(readPercent('1,234', 'pt-BR')).toBe(WRONG);
    expect(readPercent('-1', 'pt-BR')).toBe(WRONG);
    expect(writePercent(1250, 'pt-BR')).toBe('12,5');
    expect(writePercent(0)).toBe('');
  });
});

describe('another currency', () => {
  const line = lineFrom(service, 'BRL');
  const written = { ...newLine(), price: 500000, least: 1000 };
  const start = { ...deal([line, written]), parts: [{ due: '2026-01-01', amount: 1 }] };

  it('never carries a number from one currency to another', () => {
    const { deal: euro } = reprice(start, [0, 1], {}, 'BRL', 'EUR', [service]);
    expect(euro.lines.map(({ price, least }) => [price, least])).toEqual([
      [60000, 0],
      [0, 0],
    ]);
    expect(euro.parts).toBeNull();
    expect(reprice(start, [0, 1], {}, 'BRL', 'USD', [service]).deal.lines[0].price).toBe(0);
  });

  it('brings back what each line had, also after another one leaves', () => {
    const typed = { ...start, lines: [{ ...line, price: 300000 }, written] };
    const there = reprice(typed, [0, 1], {}, 'BRL', 'EUR', [service]);
    const less = { ...there.deal, lines: [there.deal.lines[1]] };
    const back = reprice(there.deal, [0, 1], there.kept, 'EUR', 'BRL', [service]).deal;
    expect(back.lines.map(({ price }) => price)).toEqual([300000, 500000]);
    expect(reprice(less, [1], there.kept, 'EUR', 'BRL', [service]).deal.lines[0]).toMatchObject({
      price: 500000,
      least: 1000,
    });
  });

  it('says in which ones the catalog has a price, only when it lacks this one', () => {
    expect(onlyIn(line, [service], 'EUR')).toEqual([]);
    expect(onlyIn(line, [service], 'USD')).toEqual(['BRL', 'EUR']);
    expect(onlyIn(written, [service], 'USD')).toEqual([]);
  });
});

describe('the pieces of a deal', () => {
  it('adds up what the services deliver each month', () => {
    const monthly = { ...newLine(), bill: 'month' as const, pieces: [{ channel: 'a', count: 8, name: '' }] };
    const once = { ...monthly, bill: 'once' as const };
    expect(piecesOf(deal([monthly, monthly, once]))).toBe(16);
    expect(piecesOf(deal([]))).toBe(0);
  });
});
