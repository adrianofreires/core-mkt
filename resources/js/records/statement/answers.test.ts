import { expect, test } from 'vite-plus/test';
import { answer, balanceAfter, suggested } from './answers';
import type { Reading, Sent } from './server';

const category = { value: 'category:1', text: 'Fees' };
const entry = { value: 'paid:9', text: 'Rent' };
const file: Sent = {
  account: 'a',
  name: 'x.ofx',
  currency: 'BRL',
  source: '',
  balance: 0,
  balance_on: '',
  lines: [-100, -200, -300, 500, -400].map((amount, at) => ({
    day: `2026-01-0${at + 1}`,
    amount,
    text: '',
    id: '',
  })),
};
const reading: Reading = {
  lines: [
    { state: 'new', alike: '-fee' },
    { state: 'new', alike: '-fee' },
    {
      state: 'there',
      answer: 'paid:9',
      options: [entry],
      counted: ['paid:9'],
      alike: '-rent',
    },
    { state: 'new', alike: '+client' },
    { state: 'known' },
  ],
  in: [],
  out: [category],
  notes: [],
  until: '2026-01-31',
  balance: 1000,
  currency: 'BRL',
};

test('an answer goes to the lines like it that have none', () => {
  const first = answer(reading, suggested(reading, file), 0, 'category:1');
  expect(first).toEqual({
    answers: { 0: 'category:1', 1: 'category:1', 2: 'paid:9' },
    also: 1,
  });
  expect(answer(reading, first.answers, 1, 'skip').answers[0]).toBe('category:1');
});

test('a line that asks something waits for its own answer', () => {
  const asks = {
    ...reading,
    lines: reading.lines.map((line, at) => (at === 1 ? { ...line, why: { key: 'It may be an invoice.' } } : line)),
  };
  expect(answer(asks, {}, 0, 'category:1')).toEqual({ answers: { 0: 'category:1' }, also: 0 });
});

test('an entry is the answer of its line only', () => {
  const twins = {
    ...reading,
    lines: reading.lines.map((line) => ({
      ...line,
      state: 'new' as const,
      alike: '-x',
    })),
  };
  expect(answer(twins, {}, 2, 'paid:9')).toEqual({
    answers: { 2: 'paid:9' },
    also: 0,
  });
});

test('the balance counts what is new, once, until its last day', () => {
  const answers = { 0: 'category:1', 1: 'skip', 2: 'paid:9' };
  expect(balanceAfter(reading, file, answers)).toBe(900);
  expect(balanceAfter({ ...reading, until: '2025-12-31' }, file, answers)).toBe(1000);
  // The entry stays, and the line becomes another one.
  expect(balanceAfter(reading, file, { 2: 'category:1' })).toBe(700);
});

test('a choice survives another reading only while it is possible', () => {
  expect(
    suggested(reading, file, {
      0: 'category:1',
      1: 'category:gone',
      4: 'skip',
    }),
  ).toEqual({
    0: 'category:1',
    2: 'paid:9',
  });
});
