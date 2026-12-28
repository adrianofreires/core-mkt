import { expect, test } from 'vite-plus/test';
import cases from '../../../web/ui-kit/testdata/repeat.json';
import { nextDates, nextTurns, settle, type RepeatRule } from './repeat';

const WEEK = { week: [0, 1, 2, 3, 4], holidays: [] };

test.each(cases)('$why', ({ base, rule, next }) => {
  const chosen = rule as RepeatRule;
  const amount = rule.end === 'never' ? next.length : 10;
  expect(nextDates(chosen, base, amount).map((date) => settle(chosen, date, WEEK))).toEqual(next);
});

test('turns that move to the same day are one', () => {
  const daily = { ...(cases[0].rule as RepeatRule), every: 1, weekend: 'monday' as const };
  const calendar = { ...WEEK, holidays: [{ name: 'A', from: '2030-01-14', to: '2030-01-14', yearly: false }] };
  // From a Thursday.
  expect(nextTurns(daily, '2030-01-10', 3, calendar)).toEqual(['2030-01-11', '2030-01-15', '2030-01-16']);
});
