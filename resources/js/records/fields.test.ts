import { expect, test } from 'vite-plus/test';
import { choicesOf, encodeRow, rowOf, settle, split, valuesOf } from './fields';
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
