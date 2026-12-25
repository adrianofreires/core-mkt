import { expect, test } from 'vite-plus/test';
import { listedParts, nest, openParts, shareOf } from './parts';
import type { Card, Status } from './types';

const statuses = [{ value: 'todo' }, { value: 'done', final: true }] as Status[];
const card = (id: string, more: Partial<Card> = {}) => ({ id, title: id, status: 'todo', ...more }) as Card;
const part = (id: string, whole?: string) => card(id, { part_of: { id: whole, title: 'Whole' } });
const ids = (cards: Card[]) => cards.map(({ id }) => id).join('');

test('counts the parts that are done', () => {
  const whole = card('w', { parts: [card('a'), card('b', { status: 'done' }), card('c', { status: 'gone' })] });

  expect(shareOf(whole, statuses)).toEqual({ done: 1, total: 3 });
  expect(ids(openParts(whole, statuses))).toBe('ac');
  expect(shareOf(card('w'), statuses)).toBeUndefined();
});

test('puts parts below their whole, in the order of the whole', () => {
  const whole = card('w', { parts: [card('a'), card('b'), card('c')] });
  const cards = [part('b', 'w'), card('x'), whole, part('a', 'w'), part('d'), part('e', 'elsewhere')];

  // "c" is out of the view, and the wholes of "d" and "e" are not in it.
  expect(ids(nest(cards))).toBe('xwabde');
  expect(ids(nest(cards, ['w']))).toBe('xwde');
});

test('lists only the parts that pass the filters', () => {
  const cells = [{ kind: 'none' }] as Card['cells'];

  expect(ids(listedParts(card('w', { parts: [card('a', { cells }), card('b')] })))).toBe('a');
});
