import { formatDateTime, t } from '../../../../web/ui-kit';
import type { Place } from '../reviews/review';

// The types of internal/core/comments, as the server sends them.

export interface Comment {
  id: string;
  /** The comment that it answers. */
  root?: string;
  author: string;
  name: string;
  /** The HTML of sdk.RichTalk. */
  text: string;
  at: string;
  edited?: string;
  /** Someone deleted it, and it stays because of its answers. */
  gone?: boolean;
  /** Who says that they have seen it. */
  aware?: { id: string; name: string }[];
  /** Of a conversation about a version of the record: see reviews/review.ts. */
  number?: number;
  version?: number;
  place?: Place;
  resolved?: string;
  resolvedBy?: string;
}

export interface Talk {
  key: string;
  id: string;
  path: string;
  tab?: string;
  texts: string;
  /** The membership of whoever reads. */
  me: string;
  /** The oldest first. */
  comments: Comment[];
  /** How many conversations came before these. */
  earlier: number;
  count: number;
  /** The person may delete what others wrote. */
  moderates: boolean;
  /** The person may say that any conversation is done, and not only their own. */
  resolves?: boolean;
  /** The comment that the address asks for. */
  focus?: string;
}

const SHOWN = 4;

/** How many of these conversations wait behind the button. One alone takes no more room than the button does. */
export function folded(roots: Comment[], comments: Comment[], focus?: string): number {
  const wanted = comments.find(({ id }) => id === focus);
  const extra = roots.length - SHOWN;
  if (extra < 2) return 0;
  if (wanted && roots.slice(0, extra).some(({ id }) => id === (wanted.root ?? wanted.id))) return 0;

  return extra;
}

/** What others wrote after the latest comment that the page had. Earlier ones only come when someone asks. */
export function arrivals(before: Comment[], now: Comment[], me: string): Comment[] {
  const known = new Set(before.map(({ id }) => id));
  const latest = before.reduce((last, { at }) => (at > last ? at : last), '');

  return now.filter(({ id, at, author, gone }) => !known.has(id) && !gone && author !== me && at >= latest);
}

/** The text of a comment, without its format. */
export const plain = (html: string) => {
  const page = new DOMParser().parseFromString(html.replace(/<\/(p|li|h2|h3)>|<br>/g, '$& '), 'text/html');

  return (page.body.textContent ?? '').replace(/\s+/g, ' ').trim();
};
const escape = (text: string) =>
  text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');

const TITLE = 80;

/** A comment as a part of the record: its start is the name, and all of it is the description. */
export function partOf(comment: Comment): { titles: string[]; text: string[] } {
  const whole = plain(comment.text);
  const cut = whole.slice(0, TITLE);
  const title = whole.length > TITLE ? `${cut.slice(0, Math.max(cut.lastIndexOf(' '), TITLE / 2)).trimEnd()}…` : whole;
  const from = escape(t('core.comments.part_from', { name: comment.name }));

  const html = `${comment.text}<p><em>${from}</em></p>`;

  return { titles: [title], text: [html] };
}

/** How an answer to someone starts. The space does not break, or the editor would take it away. */
export const callTo = ({ author, name }: Comment) =>
  `<p><span data-mention="${escape(author)}">@${escape(name)}</span>\u00a0</p>`;

/** The address of a comment. */
export const linkTo = ({ path, tab }: Talk, id: string) =>
  `${path}?${new URLSearchParams({ ...(tab && { tab }), comment: id })}`;

/** When someone wrote it: only the time for today, and the day too for the rest. */
export function stamp(at: string, timeZone: string, locale: string, now = new Date()): string {
  const day = (when: Date) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(when);
  const when = new Date(at);
  const time = new Intl.DateTimeFormat(locale, { timeStyle: 'short', timeZone }).format(when);
  if (day(when) === day(now)) return time;
  if (day(when) === day(new Date(now.getTime() - 24 * 60 * 60_000))) return t('core.comments.yesterday', { time });

  return formatDateTime(when, timeZone);
}
