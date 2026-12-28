import { expect, test } from 'vite-plus/test';
import { refill } from '../fields';
import type { Field, Status } from '../types';
import { arrow, stateOf } from './flow';

const statuses = [{ value: 'todo' }, { value: 'done', final: true }] as Status[];

test('a step is done, waits, or is open', () => {
  expect(stateOf({ status: 'todo' }, statuses)).toBe('open');
  expect(stateOf({ status: 'todo', waits: { title: 'Text', people: [] } }, statuses)).toBe('wait');
  expect(stateOf({ status: 'done' }, statuses)).toBe('done');
});

test('an arrow goes from the end of a bar to the start of one below', () => {
  expect(arrow(100, 120, 1)).toBe('M95 -9V3H126V7m-3 -3l3 3l3 -3');
  expect(arrow(100, 120, 2)).toBe('M95 -50V3H126V7m-3 -3l3 3l3 -3');
});

test('the steps follow the workflow that someone chooses, also when they changed them', () => {
  const field = (name: string, value: string, follows?: string): Field =>
    ({ name, kind: 'text', label: name, value: [value], follows }) as Field;
  const before = [field('flow', ''), field('steps', 'a', 'flow'), field('title', '')];
  const after = [field('flow', 'x'), field('steps', 'b', 'flow'), field('title', 'New')];
  const values = { flow: ['x'], steps: ['changed'], title: ['Mine'] };

  expect(refill(before, after, values, ['flow'], 'flow')).toEqual({ flow: ['x'], steps: ['b'], title: ['Mine'] });
  expect(refill(before, after, values, ['flow', 'steps'], 'title').steps).toEqual(['changed']);
});
