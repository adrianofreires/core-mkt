import { expect, test } from 'vite-plus/test';
import { amountIn, choicesOf, sameDigits, sameMoney, symbolled } from './money';

test('an amount offers the currencies of the agency, and the one that it already has', () => {
  expect(choicesOf(['BRL', 'EUR'], 'BRL')).toEqual(['BRL', 'EUR']);
  expect(choicesOf(['BRL', 'EUR'], 'USD')).toEqual(['BRL', 'EUR', 'USD']); // It left the agency.
  expect(choicesOf(['BRL', 'EUR'], 'BRL', ['BRL', 'EUR'])).toEqual(['BRL']); // Another price has euros.
});

test('another currency keeps what somebody typed, and converts nothing', () => {
  expect(sameDigits(5000_00, 'BRL', 'EUR')).toBe(5000_00);
  expect(sameDigits(5000_00, 'BRL', 'JPY')).toBe(5000);
  expect(sameDigits(5000, 'JPY', 'BRL')).toBe(5000_00);
});

test('two currencies are never the same amount', () => {
  expect(sameMoney({ amount: 100, currency: 'BRL' }, { amount: 100, currency: 'EUR' })).toBe(false);
  expect(sameMoney({ amount: 0, currency: 'BRL' }, { amount: 0, currency: 'EUR' })).toBe(true);
  expect(amountIn([{ amount: 100, currency: 'BRL' }], 'EUR')).toBe(0);
});

test('a code has its symbol when the language knows it', () => {
  expect(symbolled('EUR', 'pt-BR')).toBe('EUR (€)');
  expect(symbolled('CHF', 'pt-BR')).toBe('CHF');
});
