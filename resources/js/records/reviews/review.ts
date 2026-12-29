import { t } from '../../../../web/ui-kit';
import type { Comment } from '../comments/talk';
import type { Option } from '../types';

// The types of internal/core/reviews, as the server sends them.

/** A file or a video of a version. */
export interface Item {
  /** That of the file, or the address of the video. */
  id: string;
  name: string;
  kind: 'image' | 'video' | 'audio' | 'pdf' | 'link' | 'file';
  size?: number;
  state: 'checking' | 'ready' | 'refused' | 'gone';
  thumbnail?: string;
  url?: string;
  embed?: string;
  tall?: boolean;
}

/** What a person calls a video: the server only knows its site. */
export const siteName = (site: string) => t(site === 'vimeo' ? 'core.reviews.on_vimeo' : 'core.reviews.on_youtube');
export const nameOf = ({ url, name }: Pick<Item, 'url' | 'name'>) => (url ? siteName(name) : name);

export interface Version {
  number: number;
  /** Only whoever may send it sees it. */
  draft?: boolean;
  by: string;
  at: string;
  caption: string;
  note?: string;
  items: Item[];
}

export interface Decision {
  version: number;
  by: string;
  at: string;
  kind: 'approve' | 'change' | 'reopen';
  reasons: string[];
  message?: string;
  fingerprint: string;
}

export interface Tray {
  key: string;
  id: string;
  /** In bytes. */
  limit: number;
  accepts: string[];
  stored: boolean;
  scanned: boolean;
  /** How many files and videos a version has at most. */
  most: number;
}

export interface Review {
  key: string;
  state: 'draft' | 'review' | 'changes' | 'approved';
  /** The last one that somebody sent, or 0. */
  version: number;
  versions: Version[];
  decisions: Decision[];
  reviewers: { id: string; name: string; approved: boolean }[];
  needsAll: boolean;
  sends: boolean;
  decides: boolean;
  reopens: boolean;
  /** The person sent it, and the agency asks for someone else. */
  ownWork: boolean;
  closed?: boolean;
  reasons: Option[] | null;
  /** How many others wait for the person, and the address of the first one. */
  waiting: number;
  next?: string;
  tray?: Tray;
}

/** Where a comment points. Every number is a percentage of the image: see comments.Place. */
export interface Place {
  caption?: boolean;
  slide?: number;
  x?: number;
  y?: number;
  w?: number;
  h?: number;
  marks?: Mark[];
}

export interface Mark {
  is: 'pen' | 'arrow';
  at: [number, number][];
}

export type Tool = 'point' | 'area' | 'arrow' | 'pen';

const MOST_POINTS = 1800;
const round = (n: number) => Math.round(n * 100) / 100;
const within = (n: number) => round(Math.min(100, Math.max(0, n)));

/** A corner and a size, whatever the way that somebody dragged. Too small is a point. */
export function areaOf(slide: number, a: [number, number], b: [number, number]): Place {
  const [x, y] = [within(Math.min(a[0], b[0])), within(Math.min(a[1], b[1]))];
  const [w, h] = [Math.abs(b[0] - a[0]), Math.abs(b[1] - a[1])];

  return w > 2 && h > 2
    ? { slide, x, y, w: round(Math.min(w, 100 - x)), h: round(Math.min(h, 100 - y)) }
    : { slide, x: within(a[0]), y: within(a[1]) };
}

/** The number of a drawing goes at the start of an arrow, or at the corner of what the hand drew. */
export function drawn(slide: number, marks: Mark[]): Place {
  const [first] = marks;
  const xs = first.at.map(([x]) => x);
  const ys = first.at.map(([, y]) => y);
  const arrow = first.is === 'arrow';

  return { slide, marks, x: arrow ? xs[0] : Math.min(...xs), y: arrow ? ys[0] : Math.min(...ys) };
}

/** A line of the hand without the points that change nothing, or undefined for a touch that did not move. */
export function lineOf(points: [number, number][], room = MOST_POINTS): Mark | undefined {
  const [from] = points;
  if (!points.some(([x, y]) => Math.abs(x - from[0]) > 1.5 || Math.abs(y - from[1]) > 1.5)) return undefined;
  let step = 0.3;
  let kept = points;
  do {
    kept = [];
    for (const [x, y] of points) {
      const last = kept.at(-1);
      if (!last || Math.hypot(x - last[0], y - last[1]) >= step) kept.push([within(x), within(y)]);
    }
    step *= 2;
  } while (kept.length > Math.max(2, room));

  return { is: 'pen', at: kept };
}

/** How many points the lines of a comment may still take. */
export const roomIn = (marks: Mark[]) => MOST_POINTS - marks.reduce((sum, { at }) => sum + at.length, 0);

/** The path of the lines of a comment, over an image that is 100 wide. */
export function pathOf(marks: Mark[], ratio: number): string {
  return marks
    .map(({ is, at }) => {
      const points = at.map(([x, y]) => [x, y / ratio]);
      const line = points.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(2)} ${y.toFixed(2)}`).join('');
      if (is === 'pen') return points.length > 1 ? line : `${line}l.01 0`;
      const [a, b] = [points[0], points.at(-1)!];
      const turn = Math.atan2(b[1] - a[1], b[0] - a[0]);
      const wing = (by: number) =>
        `${(b[0] - 5 * Math.cos(turn + by)).toFixed(2)} ${(b[1] - 5 * Math.sin(turn + by)).toFixed(2)}`;

      return `${line}M${wing(0.55)}L${b[0].toFixed(2)} ${b[1].toFixed(2)}L${wing(-0.55)}`;
    })
    .join('');
}

export interface Word {
  text: string;
  is: 'same' | 'out' | 'in';
}

/** Which words left and which came, so that nobody has to read two texts side by side. */
export function words(before: string, after: string): Word[] {
  const a = before.split(/(?<=\s)/);
  const b = after.split(/(?<=\s)/);
  const all: Word[] = [];
  const put = (text: string, is: Word['is']) => {
    const last = all.at(-1);
    if (last?.is === is) last.text += text;
    else if (text) all.push({ text, is });
  };
  // Most of a text stays, and the table below grows with what does not.
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) put(a[start++], 'same');
  let end = 0;
  while (end < a.length - start && end < b.length - start && a.at(-1 - end) === b.at(-1 - end)) end++;
  const [x, y] = [a.slice(start, a.length - end), b.slice(start, b.length - end)];
  const longest = Array.from({ length: x.length + 1 }, () => new Uint16Array(y.length + 1));
  for (let i = x.length - 1; i >= 0; i--)
    for (let j = y.length - 1; j >= 0; j--)
      longest[i][j] = x[i] === y[j] ? longest[i + 1][j + 1] + 1 : Math.max(longest[i + 1][j], longest[i][j + 1]);
  let i = 0;
  let j = 0;
  while (i < x.length || j < y.length) {
    if (i < x.length && j < y.length && x[i] === y[j]) {
      put(x[i++], 'same');
      j++;
    } else if (i < x.length && (j >= y.length || longest[i + 1][j] >= longest[i][j + 1])) put(x[i++], 'out');
    else put(y[j++], 'in');
  }
  a.slice(a.length - end).forEach((word) => put(word, 'same'));

  return all;
}

/** The conversations of a version, and those that earlier ones left open. */
export function threads(comments: Comment[], version: number) {
  const roots = comments.filter(({ number, gone }) => number && !gone);

  return {
    open: roots.filter(({ resolved }) => !resolved),
    here: roots.filter((one) => one.version === version),
    before: roots.filter((one) => !one.resolved && (one.version ?? 0) < version),
  };
}

/** What happened to the versions, the newest first. */
export function eventsOf({ versions, decisions }: Pick<Review, 'versions' | 'decisions'>) {
  return [
    ...versions
      .filter(({ draft }) => !draft)
      .map(({ number, by, at, note }) => ({ kind: 'sent' as const, version: number, by, at, note })),
    ...decisions.map((one) => ({ ...one, note: undefined })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at) || Number(a.kind === 'sent') - Number(b.kind === 'sent'));
}
