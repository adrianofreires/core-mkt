import { expect, test } from 'vite-plus/test';
import { isDue } from './due';

const MINUTE = 60_000;
const due = (sinceAsked: number, sinceTouched: number, back = false) =>
  isDue({ now: 100 * MINUTE, asked: 100 * MINUTE - sinceAsked, touched: 100 * MINUTE - sinceTouched, back });

test('the page asks every 30 seconds', () => {
  expect(due(29_000, 10_000)).toBe(false);
  expect(due(30_000, 10_000)).toBe(true);
});

test('it waits for whoever is typing', () => {
  expect(due(MINUTE, 1000)).toBe(false);
  expect(due(MINUTE, 3000)).toBe(true);
});

test('coming back to the tab asks at once', () => {
  expect(due(10_000, 0, true)).toBe(true);
  expect(due(2000, 0, true)).toBe(false);
});

test('it stops when nobody is there', () => {
  expect(due(MINUTE, 14 * MINUTE)).toBe(true);
  expect(due(MINUTE, 15 * MINUTE)).toBe(false);
});

test('what the server tells is asked at once, unless someone is typing', () => {
  const told = (sinceAsked: number, sinceTouched: number) =>
    isDue({ now: MINUTE, asked: MINUTE - sinceAsked, touched: MINUTE - sinceTouched, back: false, told: true });
  expect(told(1000, 3000)).toBe(true);
  expect(told(500, 3000)).toBe(false);
  expect(told(1000, 1000)).toBe(false);
});
