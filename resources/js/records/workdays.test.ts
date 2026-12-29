import { expect, test } from 'vite-plus/test';
import cases from '../../../web/ui-kit/testdata/workdays.json';
import { inYear, nextOf, skipped, workday, type Holiday } from './workdays';

test.each(cases)('$why', ({ week, holidays, from, workday: want }) => {
  expect(workday({ week, holidays }, from)).toBe(want);
});

const holiday = (from: string, to = from, yearly = false): Holiday => ({ name: 'A', from, to, yearly });

test('a holiday of every year shows its next dates', () => {
  const next = (one: Holiday, today: string) => {
    const { from, to } = nextOf(one, today);

    return [from, to];
  };
  expect(next(holiday('2020-12-25', '2020-12-25', true), '2030-12-25')).toEqual(['2030-12-25', '2030-12-25']);
  expect(next(holiday('2020-12-25', '2020-12-25', true), '2030-12-26')).toEqual(['2031-12-25', '2031-12-25']);
  expect(next(holiday('2020-12-24', '2021-01-02', true), '2031-01-01')).toEqual(['2030-12-24', '2031-01-02']);
  expect(next(holiday('2028-02-29', '2028-02-29', true), '2030-01-01')).toEqual(['2032-02-29', '2032-02-29']);
  expect(next(holiday('2028-02-27', '2028-02-29', true), '2030-01-01')).toEqual(['2030-02-27', '2030-02-28']);
  expect(next(holiday('2020-12-25'), '2030-01-01')).toEqual(['2020-12-25', '2020-12-25']);
});

test('a holiday of every year is in each one', () => {
  expect(inYear(holiday('2020-12-24', '2021-01-02', true), 2030)).toMatchObject({
    from: '2030-12-24',
    to: '2031-01-02',
  });
  expect(inYear(holiday('2028-02-29', '2028-02-29', true), 2030)).toBeUndefined();
});

test('only what takes days with work was skipped', () => {
  const calendar = {
    week: [0, 1, 2, 3, 4],
    // From Friday to Tuesday, and one on a Saturday.
    holidays: [holiday('2030-01-11', '2030-01-15'), holiday('2030-01-19')],
  };
  expect(skipped(calendar, '2030-01-07', '2030-01-31')).toEqual([holiday('2030-01-11', '2030-01-15')]);
  expect(skipped(calendar, '2030-01-16', '2030-01-31')).toEqual([]);
});
