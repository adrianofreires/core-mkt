import { expect, test } from 'vite-plus/test';
import { answer, balanceAfter, suggested } from './answers';
import type { Part, Pool, Reading, Sent } from './server';
import { free, readSeveral, reasons, severalAnswer, uses } from './several';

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

const part = (value: string, amount: number, more: Partial<Part> = {}): Part => ({
  value,
  text: value,
  amount,
  ...more,
});

test('an answer with many records is written and read', () => {
  for (const [several, text] of [
    [{ parts: ['invoice:1@5', 'open:2@6'] }, 'many:invoice:1@5,open:2@6'],
    [{ parts: ['open:2@6'], less: 'open', which: 'open:2@6' }, 'many:open:2@6|less=open=open:2@6'],
    [{ parts: ['open:2@6'], less: 'fee' }, 'many:open:2@6|less=fee'],
    [{ parts: ['open:2@6'], more: 'category:x' }, 'many:open:2@6|more=category:x'],
  ] as const) {
    expect(severalAnswer({ ...several, parts: [...several.parts] })).toBe(text);
    expect(readSeveral(text)).toEqual(several);
  }
});

test('a record is the answer of one line, unless an invoice is paid in two times', () => {
  const again = { ...reading, lines: reading.lines.map((line) => ({ ...line, again: ['owing:7@5'] })) };
  const isFree = (answers: Record<number, string>, value: string) => free(again, answers, uses(answers), 1, value);
  expect(isFree({ 0: 'many:open:3@1,paid:9@2' }, 'paid:9')).toBe(false);
  expect(isFree({ 1: 'paid:9' }, 'paid:9')).toBe(true);
  expect(isFree({ 0: 'owing:7@5' }, 'owing:7@5')).toBe(true);
  expect(isFree({ 0: 'owing:7@5' }, 'invoice:7@0')).toBe(false);
  expect(isFree({ 0: 'category:x' }, 'owing:7@5')).toBe(true);
});

test('the balance leaves out the parts that it already has', () => {
  const picked = { 'many:a': { parts: [part('paid:1', 60, { counted: true }), part('open:2', 40)] } };
  expect(balanceAfter(reading, file, { 0: 'many:a' }, picked)).toBe(960);
});

test('a reason has to explain all of what is missing', () => {
  const pool: Pool = {
    parts: [],
    more: [],
    gaps: [
      { value: 'late', label: '', hint: '' },
      { value: 'fee', label: '', hint: '' },
      { value: 'open', label: '', hint: '', which: true },
    ],
  };
  const parts = [part('1', 100, { gaps: { late: 5, fee: 0, open: 0 } }), part('2', 50, { gaps: { fee: 0, open: 0 } })];
  const says = (less: number) => reasons(pool, parts, less).map((gap) => gap.value);
  expect(says(5)).toEqual(['late', 'fee', 'open']);
  expect(says(6)).toEqual(['fee', 'open']);
  expect(says(120)).toEqual(['fee']);
  expect(reasons(pool, [part('3', 50, { counted: true })], 5)).toEqual([]);
});
