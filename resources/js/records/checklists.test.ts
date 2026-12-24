import { expect, test } from 'vite-plus/test';
import { apply, linesOf, newId, type Change, type Checklist } from './checklists';

const lists: Checklist[] = [
  {
    id: 'l1',
    name: 'Launch',
    items: [
      { id: 'a', text: 'A' },
      { id: 'b', text: 'B', by: 'Bia' },
      { id: 'c', text: 'C' },
    ],
  },
  { id: 'l2', name: 'Empty', items: null },
];
const order = (all: Checklist[]) => all.map(({ items }) => (items ?? []).map(({ id }) => id).join(''));
const item = (id: string) => ({ id, text: id });

test.each<[string, Change, string[]]>([
  ['adds items', { op: 'item_add', list: 'l2', items: [item('d'), item('e')] }, ['abc', 'de']],
  ['moves an item before another', { op: 'item_move', item: 'c', before: 'a' }, ['cab', '']],
  ['moves an item to the end', { op: 'item_move', item: 'a', before: '' }, ['bca', '']],
  ['leaves an item before itself', { op: 'item_move', item: 'b', before: 'b' }, ['abc', '']],
  ['removes an item', { op: 'item_remove', item: 'b' }, ['ac', '']],
  ['removes a list', { op: 'list_remove', list: 'l1' }, ['']],
  ['adds a list', { op: 'list_add', list: 'l3', name: 'New' }, ['abc', '', '']],
])('%s, once', (_, change, want) => {
  const once = apply(lists, change, 'Ana');
  expect(order(once)).toEqual(want);
  // The answer of the server may already have the change.
  expect(order(apply(once, change, 'Ana'))).toEqual(want);
});

test('puts back what someone removed, where it was', () => {
  const without = apply(lists, { op: 'item_remove', item: 'b' }, 'Ana');
  const back: Change = { op: 'item_restore', item: 'b', list: 'l1', was: lists[0].items![1], at: 1 };

  expect(apply(without, back, 'Ana')[0]).toEqual(lists[0]);
  expect(order(apply(lists, back, 'Ana'))).toEqual(['abc', '']);
});

test('keeps the name of who did an item first', () => {
  const by = (change: Change) => apply(lists, change, 'Ana')[0].items!.map((one) => one.by);

  expect(by({ op: 'item_check', item: 'a', on: true })).toEqual(['Ana', 'Bia', undefined]);
  expect(by({ op: 'item_check', item: 'b', on: true })).toEqual([undefined, 'Bia', undefined]);
  expect(by({ op: 'item_check', item: 'b', on: false })).toEqual([undefined, undefined, undefined]);
});

test('a pasted list loses its marks', () => {
  expect(linesOf('- One\n* [x] Two\n\n 3. Three\n☐ Four\n10 posts')).toEqual([
    'One',
    'Two',
    'Three',
    'Four',
    '10 posts',
  ]);
});

test('an ID is a UUIDv7 that sorts by time', () => {
  expect(newId()).toMatch(/^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/);
  expect(newId(1_000) < newId(2_000)).toBe(true);
});
