import { describe, expect, test } from 'vite-plus/test';
import type { Comment } from '../comments/talk';
import { areaOf, drawn, eventsOf, isLocked, lineOf, pathOf, threads, words } from './review';

const mark = (before: string, after: string) =>
  words(before, after)
    .map(({ text, is }) => (is === 'same' ? text : is === 'out' ? `[-${text}]` : `[+${text}]`))
    .join('');

describe('words', () => {
  test.each([
    ['', '', ''],
    ['', 'New text', '[+New text]'],
    ['Old', '', '[-Old]'],
    ['The same', 'The same', 'The same'],
    ['Ice coffee for two', 'Ice coffee for four', 'Ice coffee for [-two][+four]'],
    ['One two three', 'One three', 'One [-two ]three'],
    ['A line\nand another', 'A line\nand one more', 'A line\nand [-another][+one more]'],
  ])('%j to %j', (before, after, want) => expect(mark(before, after)).toBe(want));
});

describe('places', () => {
  test('an area is the same whatever the way that somebody dragged', () => {
    expect(areaOf(0, [10, 20], [40, 60])).toEqual({ slide: 0, x: 10, y: 20, w: 30, h: 40 });
    expect(areaOf(0, [40, 60], [10, 20])).toEqual({ slide: 0, x: 10, y: 20, w: 30, h: 40 });
  });
  test('a small one is a point', () => expect(areaOf(2, [10, 20], [11, 60])).toEqual({ slide: 2, x: 10, y: 20 }));
  test('a touch that did not move is not a line', () =>
    expect(
      lineOf([
        [10, 10],
        [10.5, 11],
      ]),
    ).toBeUndefined());
  test('a long line loses points, and never its shape', () => {
    const wave = Array.from({ length: 20_000 }, (_, i): [number, number] => [
      (i / 20_000) * 100,
      50 + 40 * Math.sin(i / 300),
    ]);
    const line = lineOf(wave, 500)!;
    expect(line.at.length).toBeLessThanOrEqual(500);
    expect(line.at.length).toBeGreaterThan(100);
  });
  test('the number of a drawing', () => {
    expect(
      drawn(1, [
        {
          is: 'arrow',
          at: [
            [80, 70],
            [20, 10],
          ],
        },
      ]),
    ).toMatchObject({ slide: 1, x: 80, y: 70 });
    expect(
      drawn(1, [
        {
          is: 'pen',
          at: [
            [80, 10],
            [20, 70],
          ],
        },
      ]),
    ).toMatchObject({ slide: 1, x: 20, y: 10 });
  });
  test('a path follows the shape of the image', () =>
    expect(
      pathOf(
        [
          {
            is: 'pen',
            at: [
              [0, 0],
              [50, 100],
            ],
          },
        ],
        2,
      ),
    ).toBe('M0.00 0.00L50.00 50.00'));
});

test('an open conversation goes with the next versions', () => {
  const one = (number: number, version: number, more: Partial<Comment> = {}): Comment => ({
    id: `${number}`,
    author: 'a',
    name: 'Ana',
    text: '<p>Hi</p>',
    at: '',
    number,
    version,
    ...more,
  });
  const all = [
    one(1, 1),
    one(2, 1, { resolved: '2026-01-01' }),
    one(3, 2),
    { ...one(4, 2), number: undefined, root: '3' },
    one(5, 1, { gone: true }),
  ];
  const { open, here, before } = threads(all, 2);
  expect(open.map(({ id }) => id)).toEqual(['1', '3']);
  expect(here.map(({ id }) => id)).toEqual(['3']);
  expect(before.map(({ id }) => id)).toEqual(['1']);
});

test('the history has no drafts, and the newest comes first', () => {
  const version = { by: 'Ana', caption: '', items: [] };
  const events = eventsOf({
    versions: [
      { ...version, number: 1, at: '2026-01-01T10:00:00Z' },
      { ...version, number: 2, draft: true, at: '2026-01-03T10:00:00Z' },
    ],
    decisions: [
      { version: 1, by: 'Bruno', at: '2026-01-02T10:00:00Z', kind: 'change', reasons: ['Text'], fingerprint: '' },
    ],
  });
  expect(events.map(({ kind }) => kind)).toEqual(['change', 'sent']);
});

describe('the client', () => {
  const at = (minute: number) => `2026-12-29T10:0${minute}:00Z`;
  const answer = { reasons: [], fingerprint: 'f' };

  test('the history has what went to them, what came back, and what they said, the last one first', () => {
    const events = eventsOf({
      versions: [{ number: 1, by: 'Ana', at: at(0), draft: false, note: '' }],
      decisions: [],
      client: {
        sendings: [
          { version: 1, by: 'Ana', at: at(1), to: ['Marina'], backBy: 'Bia', backAt: at(2), answers: [] },
          {
            version: 1,
            by: 'Ana',
            at: at(3),
            to: ['Marina', 'Rafael'],
            answers: [
              { ...answer, name: 'Marina', at: at(4), kind: 'approve', via: 'portal' },
              { ...answer, name: 'Rafael', at: at(5), kind: 'change', via: 'team', by: 'Ana' },
            ],
          },
        ],
      },
    } as unknown as Parameters<typeof eventsOf>[0]);
    expect(events.map(({ kind, by }) => `${kind} ${by}`)).toEqual([
      'change Rafael',
      'approve Marina',
      'out_sent Ana',
      'out_back Bia',
      'out_sent Ana',
      'sent Ana',
    ]);
    // Whoever wrote down an answer from outside is always there.
    expect(events[0]).toMatchObject({ written: 'Ana', via: 'team' });
  });

  test.each([
    ['draft', false],
    ['review', false],
    ['changes', false],
    ['approved', true],
    ['client', true],
    ['client_changes', true],
    ['client_approved', true],
  ] as const)('a version in %s is locked: %s', (state, want) => expect(isLocked({ state })).toBe(want));
});
