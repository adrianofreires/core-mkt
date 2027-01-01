import { expect, test } from 'vite-plus/test';
import {
  formatDate,
  formatDateTime,
  formatMoney,
  formatMonth,
  formatAmount,
  formatNumber,
  formatPercent,
  formatTenths,
  formatSize,
} from './format';

const plain = (text: string) => text.replace(/\s/g, ' ');

test('money uses the decimal places of the currency', () => {
  expect(plain(formatMoney(123456, 'BRL', 'pt-BR'))).toBe('R$ 1.234,56');
  expect(plain(formatMoney(123456, 'USD', 'en'))).toBe('$1,234.56');
  expect(plain(formatMoney(5, 'USD', 'en'))).toBe('$0.05');
  expect(plain(formatMoney(-5, 'USD', 'en'))).toBe('-$0.05');
  expect(plain(formatMoney(1234, 'JPY', 'en'))).toBe('¥1,234');
  expect(plain(formatMoney(1234, 'BHD', 'en'))).toBe('BHD 1.234');
});

test('money keeps every digit of a large amount', () => {
  expect(plain(formatMoney(900719925474099301n, 'BRL', 'pt-BR'))).toBe('R$ 9.007.199.254.740.993,01');
});

test('an instant moves to the time zone, and a civil date stays', () => {
  expect(plain(formatDateTime('2026-03-01T01:30:00Z', 'America/Sao_Paulo', 'pt-BR'))).toContain('28 de fev');
  expect(plain(formatDate('2026-03-01', 'pt-BR'))).toContain('1 de mar');
  expect(plain(formatDate('2026-03-01', 'en'))).toBe('Mar 1, 2026');
});

test('numbers use the separators of the language', () => {
  expect(formatNumber(1234.5, 'pt-BR')).toBe('1.234,5');
});

test('a size has the unit that people read', () => {
  expect(
    [0, 1, 50 * 1024, 1024 ** 2 - 1, 2.44 * 1024 ** 2, 1024 ** 3].map((size) => plain(formatSize(size, 'en'))),
  ).toEqual(['0 kB', '1 kB', '50 kB', '1 MB', '2.4 MB', '1 GB']);
});

test('writes months and percentages', () => {
  expect(formatMonth('2026-12', 'pt-BR')).toBe('dezembro de 2026');
  expect(plain(formatPercent(365, 'pt-BR'))).toBe('3,65%');
  expect(formatPercent(-8, 'en')).toBe('-0.08%');
  expect(formatPercent(0, 'en')).toBe('0.00%');
});

test('an amount of a table has no currency, and may leave out the cents', () => {
  expect(formatAmount(-123456, 'BRL', false, 'pt-BR')).toBe('−1.234,56');
  expect(formatAmount(123456, 'BRL', true, 'pt-BR')).toBe('1.235');
  expect(formatAmount(-20, 'USD', true, 'en')).toBe('0');
  expect(formatAmount(1500, 'JPY', false, 'en')).toBe('1,500');
});

test('a percentage in tenths always has one place', () => {
  expect(formatTenths(-85, 'en')).toBe('−8.5%');
  expect(formatTenths(1000, 'en')).toBe('100.0%');
});
