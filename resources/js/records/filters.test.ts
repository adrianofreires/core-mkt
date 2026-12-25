import { expect, test } from 'vite-plus/test';
import { plain, queryOf, rangeOf, sameChosen } from './filters';
import type { Filter } from './types';

const filters = [{ name: 'status', usual: ['open'] }, { name: 'tag' }] as Filter[];
const address = (chosen: Record<string, string[]>, search = '') => queryOf(filters, chosen, { search }).toString();

test('the address has only what differs from the usual', () => {
  expect(address({ status: ['open'], tag: [] })).toBe('');
  expect(address({ status: ['done', 'open'], tag: ['a', 'b'] })).toBe('status=done&status=open&tag=a&tag=b');
  expect(address({ status: ['open'], tag: ['a'] }, 'site')).toBe('search=site&tag=a');
});

test('a filter that was cleared is not the usual one', () => {
  expect(address({ status: [] })).toBe('status=');
});

test('the order of the choices does not matter', () => {
  expect(sameChosen(filters, { tag: ['a', 'b'] }, { tag: ['b', 'a'], status: [] })).toBe(true);
  expect(sameChosen(filters, { tag: ['a'] }, { tag: ['a', 'b'] })).toBe(false);
});

test('only a range has two ends', () => {
  expect(rangeOf('2026-03-01..')).toEqual(['2026-03-01', '']);
  expect(rangeOf('late')).toEqual(['', '']);
});

test('a search ignores accents', () => {
  expect(plain(' São João ')).toBe('sao joao');
});

test('the address keeps the view, and the days of the calendar', () => {
  const at = (view: 'board' | 'calendar', by: 'month' | 'week') =>
    queryOf(filters, { status: ['open'] }, { search: '', view, period: { by, at: '2026-12-25' } }).toString();
  expect(at('board', 'week')).toBe('view=board');
  expect(at('calendar', 'month')).toBe('view=calendar&at=2026-12-25');
  expect(at('calendar', 'week')).toBe('view=calendar&by=week&at=2026-12-25');
});
