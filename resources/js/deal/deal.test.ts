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
  rescale,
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
  price: 320000,
  currency: 'BRL',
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
    expect(lineFrom(service, 'USD').price).toBe(0);
    expect(lineFrom(service, 'BRL')).not.toHaveProperty('currency');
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

  it('keeps what the person sees when the currency has other decimal places', () => {
    const before = deal([{ ...newLine(), price: 500000 }]);
    expect(rescale(before, 'BRL', 'USD')).toBe(before);
    expect(rescale(before, 'BRL', 'JPY').lines[0].price).toBe(5000);
    expect(rescale(rescale(before, 'BRL', 'JPY'), 'JPY', 'BRL').lines[0].price).toBe(500000);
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
