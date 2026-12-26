import { expect, test } from 'vite-plus/test';
import { addDays, clock, halfHours, readMoney, readTime, shortDay, writeMoney } from './time';

test('time is read as people write it', () => {
  const cases: Record<string, number> = {
    '1h30': 90,
    '1h': 60,
    '1:30': 90,
    '1h05min': 65,
    '90 min': 90,
    '45m': 45,
    '1,5': 90,
    '1.5 h': 90,
    '0,25': 15,
    '2': 120,
    '12': 720,
    '13': 13,
    '90': 90,
    ' 2 H 15 ': 135,
  };
  for (const [text, minutes] of Object.entries(cases)) expect(readTime(text), text).toBe(minutes);
});

test('what is not a time is nothing', () => {
  for (const text of ['', 'abc', '1h75', '-2', '1h30h', '1,2,3']) expect(readTime(text), text).toBe(0);
});

test('minutes become a clock', () => {
  expect(clock(0)).toBe('0h00');
  expect(clock(65)).toBe('1h05');
  expect(clock(1440)).toBe('24h00');
});

test('an amount has a comma or a point before the cents', () => {
  const cases: Record<string, number | undefined> = {
    '': 0,
    '150': 15000,
    '150,00': 15000,
    '150.5': 15050,
    '1.234,50': 123450,
    '1,234.50': 123450,
    '1.234': 123400,
    '1.234.567': 123456700,
    '12,34,5': undefined,
    '1,2345': undefined,
    '150,': undefined,
    'R$ 10': undefined,
    '-5': undefined,
  };
  for (const [text, minor] of Object.entries(cases)) expect(readMoney(text, 'BRL'), text).toBe(minor);
  expect(readMoney('1.234', 'JPY')).toBe(1234);
  expect(readMoney('1.234', 'BHD')).toBe(1234);
});

test('a field shows an amount that it reads again', () => {
  expect(writeMoney(18050, 'BRL', 'pt-BR')).toBe('180,50');
  expect(writeMoney(123400, 'USD', 'en')).toBe('1234.00');
  expect(writeMoney(5000, 'JPY', 'en')).toBe('5000');
  expect(writeMoney(0, 'BRL', 'pt-BR')).toBe('');
  expect(readMoney(writeMoney(123456, 'BRL', 'pt-BR'), 'BRL')).toBe(123456);
});

test('days pass from a month to the next', () => {
  expect(addDays('2026-12-28', 6)).toBe('2027-01-03');
  expect(addDays('2026-03-01', -1)).toBe('2026-02-28');
  expect(shortDay('2026-12-26', 'pt-BR')).toBe('26 dez');
});

test('the load shows in half hours', () => {
  expect(halfHours(44)).toBe(0.5);
  expect(halfHours(45)).toBe(1);
  expect(halfHours(480)).toBe(8);
});
