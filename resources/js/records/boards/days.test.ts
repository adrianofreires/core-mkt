import { expect, test } from 'vite-plus/test';
import { addDays, addMonths, daysBetween, daysIntoWeek, monthGrid, weekGrid } from './days';

test('days pass months, years, and leap days', () => {
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
  expect(addDays('2028-03-01', -1)).toBe('2028-02-29');
  expect(daysBetween('2026-10-01', '2026-11-01')).toBe(31);
  expect(addMonths('2026-01-31', 1)).toBe('2026-02-01');
  expect(addMonths('2026-01-15', -1)).toBe('2025-12-01');
});

test('the week starts on the day of the language', () => {
  expect(daysIntoWeek('2026-12-25', 'pt-BR')).toBe(5); // A Friday.
  expect(daysIntoWeek('2026-12-25', 'de-DE')).toBe(4);
  expect(weekGrid('2026-12-25', 'pt-BR')[0]).toBe('2026-12-20');
});

test('the grid of a month has only the weeks that it needs', () => {
  const august = monthGrid('2026-08-10', 'pt-BR'); // It starts on a Saturday.
  expect([august.length, august[0], august.at(-1)]).toEqual([42, '2026-07-26', '2026-09-05']);
  expect(monthGrid('2026-12-25', 'pt-BR')).toHaveLength(35);
});
