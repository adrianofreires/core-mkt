// @vitest-environment happy-dom
import { expect, test } from 'vite-plus/test';
import { arrivals, callTo, folded, linkTo, partOf, type Comment, type Talk } from './talk';

const at = (minute: number) => `2030-01-07T10:${String(minute).padStart(2, '0')}:00Z`;
const say = (id: string, minute = 0, more: Partial<Comment> = {}): Comment => ({
  id,
  author: 'ana',
  name: 'Ana Lima',
  text: '<p>Hi</p>',
  at: at(minute),
  ...more,
});

test('the last four conversations show, and one alone does not hide', () => {
  const roots = ['1', '2', '3', '4', '5', '6'].map((id) => say(id));
  expect(folded(roots.slice(0, 4), roots)).toBe(0);
  expect(folded(roots.slice(0, 5), roots)).toBe(0);
  expect(folded(roots, roots)).toBe(2);
  expect(folded(roots, roots, '6')).toBe(2);
  expect(folded(roots, [...roots, say('7', 0, { root: '1' })], '7')).toBe(0);
});

test('only what others wrote meanwhile is new', () => {
  const before = [say('5', 5)];
  const own = say('8', 8, { author: 'me' });
  expect(arrivals(before, [say('1', 1), ...before, say('7', 7), own], 'me').map(({ id }) => id)).toEqual(['7']);
  expect(arrivals([], [say('1', 1)], 'me')).toHaveLength(1);
});

test('a comment becomes a part, with a short name and all of its text', () => {
  const text = `<p>Swap the logo</p><p>${'word '.repeat(30)}</p>`;
  const { titles, text: whole } = partOf(say('1', 0, { text, name: 'A <b>' }));
  expect(titles[0].startsWith('Swap the logo word')).toBe(true);
  expect(titles[0].length).toBeLessThanOrEqual(81);
  expect(titles[0].endsWith('word…')).toBe(true);
  expect(whole[0].startsWith(text)).toBe(true);
  expect(whole[0]).not.toContain('A <b>');
  expect(partOf(say('2')).titles).toEqual(['Hi']);
});

test('names and addresses go escaped', () => {
  expect(callTo(say('1', 0, { name: '<i>' }))).toBe('<p><span data-mention="ana">@&lt;i&gt;</span>\u00a0</p>');
  const talk = { path: '/app/projects/1' } as Talk;
  expect(linkTo(talk, '2')).toBe('/app/projects/1?comment=2');
  expect(linkTo({ ...talk, tab: 'comments' }, '2')).toBe('/app/projects/1?tab=comments&comment=2');
});
