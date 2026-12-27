import { moduleText, t } from '../../../../web/ui-kit';
import { WEB } from '../../../../web/ui-kit/rich';
import { encodeRow } from '../fields';
import { optionText } from '../types';
import { MAX_TAG, MAX_TAGS, byKind, byRole, type Draft, type Kind, type Wrong } from './convert';
import { plain, type Table } from './read';

// Joins the rows of a file with what the person answered, and writes what the server receives.

/** A record that takes the rows, by its ID or by the name of one to create. */
export interface Into {
  id: string;
  name: string;
  client: string;
}

export interface Ready extends Omit<Draft, 'status' | 'people' | 'into'> {
  status: string;
  people: string[];
  /** People of the file who are not in the team. Their names go to the description. */
  outside: string[];
  into: Into | null;
  /** The position in the file of the row that this one is a part of, or -1. */
  whole: number;
}

export interface Answers {
  statusOf: (name: string) => string;
  personOf: (name: string) => string;
  /** The record that takes a row, from the name that it has. */
  intoOf: (name: string, client: string) => Into | null;
  /** The client of the rows without one. */
  client: string;
  keepFinished: boolean;
  keepArchived: boolean;
  /** The rows that the person left out, by their position. */
  out: Set<number>;
}

export interface Prepared {
  rows: Ready[];
  finished: number;
  archived: number;
}

/**
 * The position of the row that each one is a part of, or -1. The files name it by its code or by its name.
 * There is one level here: a part of a part belongs to the first one.
 */
function wholesOf(drafts: Draft[], table: Table): number[] {
  const byName = new Map<string, number[]>();
  const byCode = new Map<string, number>();
  const codes = table.headers.flatMap((name, at) =>
    /^(task id|id|issue id|issue key|chave da item|card id)$/.test(plain(name)) ? [at] : [],
  );
  drafts.forEach((draft, at) => {
    const name = plain(draft.name);
    byName.set(name, [...(byName.get(name) ?? []), at]);
    for (const code of codes) if (table.rows[at][code]) byCode.set(table.rows[at][code], at);
  });
  const above = drafts.map((draft, at) => {
    if (!draft.parent) return -1;
    const code = byCode.get(draft.parent);
    if (code !== undefined && code !== at) return code;
    const same = (byName.get(plain(draft.parent)) ?? []).filter((one) => one !== at);

    return same.find((one) => plain(drafts[one].into) === plain(draft.into)) ?? same[0] ?? -1;
  });

  return above.map((_, at) => {
    const seen = new Set([at]);
    let top = above[at];
    while (top >= 0 && above[top] >= 0 && !seen.has(top)) {
      seen.add(top);
      top = above[top];
    }

    return seen.has(top) ? -1 : top; // Two rows that are each a part of the other are none.
  });
}

export function prepare(drafts: Draft[], table: Table, kind: Kind, answers: Answers): Prepared {
  const last = kind.statuses?.find((one) => one.final)?.value ?? '';
  const ends = !!byRole(kind, 'finished');
  const wholes = kind.parts > 0 ? wholesOf(drafts, table) : drafts.map(() => -1);
  const statuses = drafts.map((draft) =>
    ends && draft.done ? last : draft.status ? answers.statusOf(draft.status) : '',
  );
  const isFinished = (at: number) => ends && statuses[at] === last;
  let finished = 0;
  let archived = 0;
  const kept = drafts.map((draft, at) => {
    if (draft.archived) archived++;
    if (isFinished(at)) finished++;

    return (
      !(draft.archived && !answers.keepArchived) && !(isFinished(at) && !answers.keepFinished) && !answers.out.has(at)
    );
  });

  const parts = new Map<number, number>();
  const rows = drafts.flatMap((draft, at): Ready[] => {
    let whole = wholes[at];
    if (whole >= 0 && !kept[whole]) {
      // The rest of a finished task still has to be done. What was put away, or left out, takes its parts too.
      const only = isFinished(whole) && !answers.keepFinished && !answers.out.has(whole) && !drafts[whole].archived;
      if (!only) return [];
      whole = -1;
    }
    if (!kept[at]) return [];
    const top = whole >= 0 ? drafts[whole] : draft;
    const client = top.client || answers.client;
    const into = kind.into ? answers.intoOf(top.into, client) : null;
    const wrong: Wrong[] = [...draft.wrong];
    if (whole >= 0) {
      const count = (parts.get(whole) ?? 0) + 1;
      parts.set(whole, count);
      if (count > kind.parts) {
        const column = table.headers.findIndex((_, i) => table.rows[at][i] === draft.parent);
        wrong.push({ column, text: t('core.import.too_many_parts', { max: kind.parts }) });
      }
    }
    const known = draft.people.map((name) => ({ name, id: answers.personOf(name) }));

    return [
      {
        ...draft,
        ...amountsOf(draft, kind, whole >= 0),
        client,
        wrong,
        whole,
        into,
        status: statuses[at],
        people: [...new Set(known.map((one) => one.id).filter(Boolean))],
        outside: known.filter((one) => !one.id).map((one) => one.name),
      },
    ];
  });

  return { rows, finished, archived };
}

/**
 * What each field of amounts receives. An option that the agency does not have, and those of a part, which has
 * none, become tags, or go to the description when they do not fit there: nothing of the file is lost.
 */
function amountsOf(draft: Draft, kind: Kind, isPart: boolean): Pick<Ready, 'values' | 'notes'> {
  const { values, notes } = draft;
  const nameOf = (one: Draft['amounts'][number]) => {
    const option = kind.fields
      .find((field) => field.name === one.field)
      ?.options?.find((other) => other.value === one.option);

    return option ? optionText(option) : '';
  };
  const loose = [...draft.unknown, ...(isPart ? draft.amounts.map(nameOf) : [])];
  const next = { ...values };
  if (!isPart)
    for (const { field, option, count } of draft.amounts)
      next[field] = [...(next[field] ?? []), encodeRow([option, String(count)])];
  if (!loose.length) return { values: next, notes };

  const field = byKind(kind, 'tags');
  const tags = [...((field && values[field.name]) || [])];
  const rest: string[] = [];
  for (const name of loose) {
    if (tags.some((tag) => plain(tag) === plain(name))) continue;
    if (field && tags.length < MAX_TAGS && [...name].length <= MAX_TAG) tags.push(name);
    else rest.push(name);
  }
  if (field && tags.length) next[field.name] = tags;
  const label = moduleText(byKind(kind, 'amounts')?.label ?? '');

  return { values: next, notes: rest.length ? [...notes, [label, rest.join(', ')]] : notes };
}

const escape = (text: string) =>
  text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** A plain text as the small HTML of sdk.Rich, with its addresses as links. */
export function richOf(text: string): string {
  return text
    .replace(/\r/g, '')
    .split(/\n{2,}/)
    .filter((one) => one.trim())
    .map((paragraph) => {
      const lines = paragraph
        .trim()
        .split('\n')
        .map((line) =>
          line
            .split(/(https?:\/\/[^\s<>"]+)/)
            .map((piece) => (piece.startsWith(WEB) ? `<a href="${escape(piece)}">${escape(piece)}</a>` : escape(piece)))
            .join(''),
        );

      return `<p>${lines.join('<br>')}</p>`;
    })
    .join('');
}

/** The description: the texts of the file, and who had the work and is not in the team. */
export function noteOf(row: Ready): string {
  const notes = row.notes.map(([name, text]) => (row.notes.length > 1 ? `${name}: ${text}` : text));
  if (row.outside.length) notes.push(t('core.import.outside_note', { names: row.outside.join(', ') }));

  return richOf(notes.join('\n\n'));
}

export interface Batch {
  id: string;
  file: string;
  into: Into[];
  rows: { values: Record<string, string[]>; into?: number; client: string; part?: number }[];
}

/** What the server receives, and the position in the file of each of its rows. A whole goes before its parts. */
export function batchOf(kind: Kind, rows: Ready[], id: string, file: string): { batch: Batch; at: number[] } {
  const into: Into[] = [];
  const places = new Map<string, number>();
  const sent = new Map<number, number>();
  const people = byKind(kind, 'people');
  const status = byRole(kind, 'status');
  const note = byRole(kind, 'note');
  const finished = byRole(kind, 'finished');
  const lists = byKind(kind, 'checklists');
  const batch: Batch = { id, file, into, rows: [] };
  const at: number[] = [];
  for (const row of [...rows.filter((one) => one.whole < 0), ...rows.filter((one) => one.whole >= 0)]) {
    const values = { ...row.values };
    const set = (field: { name: string } | undefined, value: string[]) => {
      if (field && value.some(Boolean)) values[field.name] = value;
    };
    set(people, row.people);
    set(status, [row.status]);
    set(note, [noteOf(row)]);
    set(finished, [row.finished]);
    if (row.lists.length)
      set(lists, [
        JSON.stringify(
          row.lists.map((list) => ({
            name: list.name,
            items: list.items.map((item) => ({ text: item.text, about: item.about, by: item.done ? 'x' : '' })),
          })),
        ),
      ]);
    let place: number | undefined;
    if (row.into) {
      const key = row.into.id || `:${plain(row.into.name)}`;
      place = places.get(key);
      if (place === undefined) {
        place = into.length;
        places.set(key, place);
        into.push(row.into);
      }
    }
    sent.set(row.at, batch.rows.length);
    at.push(row.at);
    batch.rows.push({
      values,
      into: place,
      client: row.client,
      part: row.whole < 0 ? undefined : sent.get(row.whole),
    });
  }

  return { batch, at };
}
