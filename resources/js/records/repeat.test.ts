import { expect, test } from 'vite-plus/test';
import cases from '../../../web/ui-kit/testdata/repeat.json';
import { nextDates, settle, type RepeatRule } from './repeat';

test.each(cases)('$why', ({ base, rule, next }) => {
  const chosen = rule as RepeatRule;
  const amount = rule.end === 'never' ? next.length : 10;
  expect(nextDates(chosen, base, amount).map((date) => settle(chosen, date))).toEqual(next);
});
