import { describe, expect, test } from 'vite-plus/test';
import { choicesOf, encodeRow, refill, rowOf, settle, shown, split, valuesOf } from './fields';
import type { Field } from './types';

const people = [
  { value: '', text: 'Nobody' },
  { value: 'ana', text: 'Ana' },
  { value: 'bia', text: 'Bia' },
];
const field = (part: Partial<Field>) => part as Field;
const project = field({
  name: 'project',
  kind: 'select',
  options: [
    { value: '', text: 'None' },
    { value: 'p1', text: 'Site', members: ['ana'] },
  ],
});
const assignees = field({ name: 'assignees', kind: 'people', options: people, within: 'project' });
const followers = field({ name: 'followers', kind: 'people', options: people, except: 'assignees' });
const fields = [project, assignees, followers];
const offered = (one: Field, values: Record<string, string[]>) => choicesOf(fields, values, one).map((o) => o.value);

test('people come from the project, when there is one', () => {
  expect(offered(assignees, { project: ['p1'] })).toEqual(['', 'ana']);
  expect(offered(assignees, { project: [''] })).toEqual(['', 'ana', 'bia']);
  expect(offered(followers, { assignees: ['ana'] })).toEqual(['', 'bia']);
});

test('a choice that is no longer offered goes away', () => {
  const values = { project: ['p1'], assignees: ['ana', 'bia'], followers: ['ana', 'bia'] };

  expect(settle(fields, values)).toEqual({ project: ['p1'], assignees: ['ana'], followers: ['bia'] });
});

test('a row loses only the person who left the team', () => {
  const team = field({ name: 'team', kind: 'people', options: people, leader: 'lead' });
  const tasks = field({
    name: 'tasks',
    kind: 'rows',
    columns: [
      field({ name: 'name', kind: 'text' }),
      field({ name: 'who', kind: 'select', options: people, within: 'team' }),
    ],
  });
  const rows = [encodeRow(['One', 'ana']), encodeRow(['Two', 'bia'])];
  const settled = settle([team, tasks], { team: [], lead: ['ana'], tasks: rows });

  expect(settled.tasks.map(rowOf)).toEqual([
    ['One', 'ana'],
    ['Two', ''],
  ]);
});

test('fields split where the section changes', () => {
  const parts = split(
    [field({ name: 'a', section: 'x' }), field({ name: 'b', section: 'x' }), field({ name: 'c' })],
    'section',
  );

  expect(parts.map(({ name, fields: all }) => [name, all.length])).toEqual([
    ['x', 2],
    ['', 1],
  ]);
  expect(valuesOf([field({ name: 'a' }), field({ name: 'b', value: ['1'] })])).toEqual({ a: [], b: ['1'] });
});

describe('a field that changes the others', () => {
  const field = (name: string, kind: Field['kind'], value: string[]): Field => ({ name, kind, label: '', value });
  const row = (title: string, due: string, id: string) => encodeRow([title, due, id]);

  test('keeps what the person wrote', () => {
    const before = [field('template', 'select', ['']), field('title', 'text', ['']), field('hours', 'hours', [''])];
    const after = [
      field('template', 'select', ['a']),
      field('title', 'text', ['Post']),
      field('hours', 'hours', ['4']),
    ];
    expect(refill(before, after, { template: ['a'], title: ['Mine'], hours: [] }, ['template'])).toEqual({
      template: ['a'],
      title: ['Mine'],
      hours: ['4'],
    });
  });

  test('moves the rows, but not the cells that changed', () => {
    const before = [field('tasks', 'rows', [row('One', '01', 'a'), row('Two', '02', 'b'), row('Three', '03', 'c')])];
    const after = [field('tasks', 'rows', [row('One', '11', 'a'), row('Two', '12', 'b'), row('Three', '13', 'c')])];
    const now = { tasks: [row('Uno', '01', 'a'), row('Two', '09', 'b'), row('Own', '', '')] };
    expect(refill(before, after, now, []).tasks).toEqual([
      row('Uno', '11', 'a'),
      row('Two', '09', 'b'),
      row('Own', '', ''),
    ]);
  });

  test('changes the rows with another template', () => {
    const before = [field('tasks', 'rows', [row('One', '01', 'a')])];
    const after = [field('tasks', 'rows', [row('Four', '04', 'd')])];
    const now = { tasks: [row('Uno', '01', 'a'), row('Own', '', '')] };
    expect(refill(before, after, now, []).tasks).toEqual([row('Own', '', ''), row('Four', '04', 'd')]);
  });
});

test('a field about a difference exists only on its side', () => {
  const amount = field({ name: 'amount', kind: 'decimal' });
  const more = field({ name: 'more', kind: 'select', when: 'amount', over: '100' });
  const less = field({ name: 'less', kind: 'select', when: 'amount', under: '100' });
  const due = field({ name: 'due', kind: 'date', when: 'less', is: ['part'] });
  const names = (value: string, answer = 'part') =>
    shown([amount, more, less, due], { amount: [value], less: [answer] }).map(({ name }) => name);

  expect(names('100.00')).toEqual(['amount']);
  expect(names('100.5')).toEqual(['amount', 'more']);
  expect(names('9')).toEqual(['amount', 'less', 'due']);
  expect(names('9', 'off')).toEqual(['amount', 'less']);
  expect(names('')).toEqual(['amount']);
});
