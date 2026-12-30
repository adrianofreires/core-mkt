import { moduleText, restoreNumber, t, typedColor, type Format } from '../../../../web/ui-kit';
import { nameOf, optionText, type Field, type Option, type Status } from '../types';
import { decimalOf } from '../numbers';
import { plain, type Table } from './read';
import { richOf } from './rich';

// Turns the table of a file into rows of a kind of record, as sdk/import.go describes them.

export interface ImportField extends Field {
  role?: 'status' | 'rank' | 'email' | 'note' | 'finished' | 'client' | 'into' | 'part' | 'archived' | 'record';
  /** The names that other tools give to the column, in their plain form and in order of preference. */
  words: string[] | null;
  many?: boolean;
  /** Those of a number, by the country in the field By. The empty one is for a row without it. */
  formats?: Record<string, Format[]>;
  by?: string;
  /** A record without it is incomplete. */
  wanted?: boolean;
}

export interface Kind {
  key: string;
  /** The key of the kind that takes these records. */
  into?: string;
  path: string;
  texts: string;
  fields: ImportField[];
  statuses: (Status & { kind?: string })[] | null;
  takers: Option[];
  parts: number;
}

export const byRole = (kind: Kind, role: ImportField['role']) => kind.fields.find((field) => field.role === role);
export const byKind = (kind: Kind, name: Field['kind']) => kind.fields.find((field) => field.kind === name);

const labelOf = (field: ImportField) => plain(nameOf(field));

/** Every name of a column that some kind recognizes. */
export const knownNames = (kinds: Kind[]) =>
  new Set(kinds.flatMap((kind) => kind.fields.flatMap((field) => [labelOf(field), ...(field.words ?? [])])));

/** How well a name fits a field: the lower, the better, and -1 for not at all. */
function fits(field: ImportField, name: string): number {
  return name === labelOf(field) ? 0 : (field.words ?? []).indexOf(name) + 1 || -1;
}

/** The name of the field of each column, or an empty text. A field of one column takes the best one. */
export function guessMap(table: Table, kind: Kind): string[] {
  const names = table.headers.map(plain);
  const filled = names.map((_, at) => table.rows.some((row) => row[at]));
  const map = names.map(() => '');
  for (const field of kind.fields) {
    const found = names
      .map((name, at) => ({ at, name, rank: filled[at] && !map[at] ? fits(field, name) : -1 }))
      .filter((one) => one.rank >= 0)
      .sort((a, b) => a.rank - b.rank);
    // Asana has the name and the e-mail of the same person, and the e-mail is certain.
    const mail = found.some((one) => one.name === 'assignee email');
    const chosen = field.many ? found.filter((one) => !(mail && one.name === 'assignee')) : found.slice(0, 1);
    for (const one of chosen) map[one.at] = field.name;
  }
  // The list of Trello says how far the work is, and has the name that ClickUp gives to a project.
  const status = byRole(kind, 'status')?.name;
  const list = names.indexOf('list name');
  if (status && list >= 0 && filled[list] && !map.includes(status)) map[list] = status;

  return map;
}

/** What the file seems to bring: the kind that recognizes more columns, or the one that the person asked. */
export function guessKind(table: Table, kinds: Kind[], asked: string): Kind {
  const score = (kind: Kind) => {
    const map = guessMap(table, kind);

    return map.includes(kind.fields[0].name) ? new Set(map.filter(Boolean)).size : 0;
  };
  const first = kinds.find((kind) => kind.key === asked) ?? kinds[0];

  return kinds.reduce((best, kind) => (score(kind) > score(best) ? kind : best), first);
}

export function split(text: string): string[] {
  const list = text.replace(/^\[|\]$/g, '');

  return list
    .split(list.includes('\n') ? '\n' : /[,;]/)
    .map((one) => one.trim())
    .filter(Boolean);
}

/** Notion writes a link to another page as "Name (https://...)". */
const unlinked = (text: string) => text.replace(/\s*\(https?:\/\/[^)]*\)/g, '').trim();

const MONTHS = [
  'jan',
  'fev|feb',
  'mar',
  'abr|apr',
  'mai|may',
  'jun',
  'jul',
  'ago|aug',
  'set|sep',
  'out|oct',
  'nov',
  'dez|dec',
].map((one) => new RegExp(`^(${one})`));

export type Order = 'dmy' | 'mdy';

/** The civil date of an instant where the person is: 23:00 in Brazil is already tomorrow in UTC. */
function dayOf(instant: Date, zone: string): string | null {
  if (Number.isNaN(instant.getTime())) return null;
  const parts = new Intl.DateTimeFormat('en', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' })
    .formatToParts(instant)
    .reduce<Record<string, string>>((all, part) => ({ ...all, [part.type]: part.value }), {});

  return `${parts.year}-${parts.month}-${parts.day}`;
}

function dateOf(year: number, month: number, day: number): string | null {
  const full = year < 100 ? 2000 + year : year;
  const date = new Date(Date.UTC(full, month - 1, day));
  const valid = date.getUTCMonth() === month - 1 && date.getUTCDate() === day && full > 1990 && full < 2100;

  return valid ? date.toISOString().slice(0, 10) : null;
}

/** The date as 2026-04-10, an empty text for none, and null for what is not a date. */
export function date(text: string, order: Order, zone = 'UTC'): string | null {
  const value = text.trim();
  if (!value) return '';
  if (/^\d{4}-\d\d-\d\dT.*(Z|[+-]\d\d:?\d\d)$/.test(value)) return dayOf(new Date(value), zone);
  if (/^\d{13}$/.test(value)) return dayOf(new Date(Number(value)), zone);
  let part = /^(\d{4})[-/](\d{1,2})[-/](\d{1,2})/.exec(value);
  if (part) return dateOf(+part[1], +part[2], +part[3]);
  part = /^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4}|\d{2})(?!\d)/.exec(value);
  if (part) return order === 'dmy' ? dateOf(+part[3], +part[2], +part[1]) : dateOf(+part[3], +part[1], +part[2]);
  // Excel counts the days since the end of 1899.
  if (/^\d{5}(\.\d+)?$/.test(value)) return dayOf(new Date((Math.floor(Number(value)) - 25569) * 86400000), 'UTC');
  const words = plain(value).match(/[a-z]+|\d+/g) ?? [];
  const month = words.findIndex((word) => MONTHS.some((one) => one.test(word)));
  const numbers = words.filter((word) => /^\d+$/.test(word)).map(Number);
  if (month < 0 || numbers.length < 2) return null;
  const year = numbers.find((number) => number > 31) ?? numbers[1];
  const day = numbers.find((number) => number > 0 && number <= 31) ?? 0;

  return dateOf(year, MONTHS.findIndex((one) => one.test(words[month])) + 1, day);
}

/** 03/04 is April in Brazil and March in the United States. It is sure when some date of the file tells. */
export function orderOf(values: string[]): { order: Order; sure: boolean; example: string } {
  const parts = values
    .map((value) => /^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4}|\d{2})(?!\d)/.exec(value.trim()))
    .filter((part) => part !== null);
  if (parts.some((part) => +part[1] > 12)) return { order: 'dmy', sure: true, example: '' };
  if (parts.some((part) => +part[2] > 12)) return { order: 'mdy', sure: true, example: '' };
  const doubt = parts.find((part) => +part[1] !== +part[2]);

  return { order: 'dmy', sure: !doubt, example: doubt?.[0] ?? '' };
}

/** A number of hours from 2, 2,5, 2h30, 1:30, 90m, or milliseconds. */
export function hours(text: string): number | null {
  const value = text.trim().toLowerCase().replace(',', '.');
  if (!value) return 0;
  if (/^\d+(\.\d+)?$/.test(value)) return Number(value) >= 60000 ? Number(value) / 3600000 : Number(value);
  const part =
    /^(?:(\d+(?:\.\d+)?)\s*(?:h(?:oras?|ours?|rs?)?|:)\.?)?\s*(?:e\s*)?(?:(\d+)\s*(?:m(?:in(?:utos?|utes?|s)?)?\.?)?)?$/.exec(
      value,
    );
  if (!part || (!part[1] && !/m/.test(value))) return null;

  return Number(part[1] ?? 0) + Number(part[2] ?? 0) / 60;
}

const yes = (text: string) => !!text.trim() && !/^(nao|no|false|falso|0|n)$/.test(plain(text));

/** One of low, normal, high, and urgent, or the choice with that name. */
export function rankOf(text: string, options: Option[]): string {
  const word = plain(text);
  const same = options.find((one) => plain(optionText(one)) === word);
  if (same || !word) return same?.value ?? '';
  const name = /^(1|urgent|critic|highest|blocker|imediat)/.test(word)
    ? 'urgent'
    : /^(2|high|alta|import)/.test(word)
      ? 'high'
      : /^(4|5|low|baixa|minor|trivial)/.test(word)
        ? 'low'
        : 'normal';

  return options.some((one) => one.value === name) ? name : '';
}

const MEANINGS: [string, RegExp][] = [
  ['finished', /conclu|complet|\bdone\b|feit|finaliz|entreg|closed|fechad|resolv|publicad/],
  ['client', /client|aguard|wait|bloque|block/],
  ['review', /revis|review|aprova/],
  ['doing', /doing|progress|andamento|fazendo|execu|produ|working/],
];

/** The status of the agency that a name of the file means: the same name, or the same kind of work. */
export function statusFor(text: string, kind: Kind): string {
  const statuses = kind.statuses ?? [];
  const word = plain(text);
  const same = statuses.find((one) => plain(optionText(one)) === word);
  if (same || !word) return same?.value ?? '';
  // "Incompleta" and "não concluída" are not finished.
  const open = /^(in|nao |not |un)/.test(word) && !/^in (progress|review)/.test(word);
  const meaning = MEANINGS.find(([name, words]) => !(open && name === 'finished') && words.test(word))?.[0];
  const found = statuses.find((one) => (one.kind ? one.kind === meaning : one.final && meaning === 'finished'));

  return found?.value ?? statuses.find((one) => !one.final)?.value ?? '';
}

export interface Match {
  id: string;
  /** The whole name or the e-mail is the same. */
  sure: boolean;
}

/** Who of the team a name of the file is. "emails" has what the server found, by address. */
export function personFor(text: string, people: Option[], emails: Record<string, string>): Match {
  const mail = emails[text.trim().toLowerCase()];
  if (mail && people.some((one) => one.value === mail)) return { id: mail, sure: true };
  const word = plain(text);
  const exact = people.filter((one) => plain(optionText(one)) === word);
  if (exact.length === 1) return { id: exact[0].value, sure: true };
  const first = word.split(/[ .@_]/)[0];
  const near = people.filter((one) => plain(optionText(one)).split(' ')[0] === first);

  return { id: near.length === 1 && first ? near[0].value : '', sure: false };
}

/** A time such as 09:30, from 9:30, 9h30, 9h, 9:30 PM, or the part of a day that Excel keeps. */
export function timeOf(text: string, exact = false): string | null {
  const value = plain(text);
  const pad = (number: number) => String(number).padStart(2, '0');
  if (exact && /^0?\.\d+$|^0$/.test(value)) {
    const minutes = Math.round(Number(value) * 24 * 60);

    return `${pad(Math.floor(minutes / 60) % 24)}:${pad(minutes % 60)}`;
  }
  const part = /^(\d{1,2})(?:[:h](\d{2})?(?:[:m]\d{0,2}(?:\.\d+)?s?)?)?\s*([ap])?\.?m?\.?$/.exec(value);
  if (!part || (!part[3] && !/[:h]/.test(value))) return null;
  const hour = (Number(part[1]) % (part[3] ? 12 : 24)) + (part[3] === 'p' ? 12 : 0);
  if (Number(part[1]) > (part[3] ? 12 : 23) || Number(part[2] ?? 0) > 59) return null;

  return `${pad(hour)}:${part[2] ?? '00'}`;
}

/** A date with its time, on the clock of the agency. A date alone starts the day. */
export function momentOf(text: string, order: Order, zone: string, exact = false): string | null {
  const value = text.trim();
  if (/^\d{4}-\d\d-\d\dT.*(Z|[+-]\d\d:?\d\d)$/.test(value)) {
    const at = new Date(value);
    if (Number.isNaN(at.getTime())) return null;
    const time = new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: '2-digit', minute: '2-digit' }).format(at);

    return `${dayOf(at, zone)}T${time}`;
  }
  const day = date(value, order, zone);
  if (!day) return day;
  const serial = /^\d{5}(\.\d+)$/.exec(value);
  const rest = serial ? `0${serial[1]}` : (/^\S+?(?:T|,?\s+)(.+)$/.exec(value)?.[1] ?? '');
  const time = rest ? timeOf(rest.replace(/^(as|at|às)\s+/i, ''), exact || !!serial) : '00:00';

  return time && `${day}T${time}`;
}

/** Two dates, from "2026-03-01/2026-03-31" or "01/03/2026 a 31/03/2026". */
export function periodOf(text: string, order: Order, zone = 'UTC'): string | null {
  const value = text.trim();
  const iso = /^(\d{4}-\d\d-\d\d)?(?:\/|\.\.)(\d{4}-\d\d-\d\d)?$/.exec(value);
  const ends = iso ? [iso[1] ?? '', iso[2] ?? ''] : value.split(/\s+(?:a|à|até|ate|to|until|-|–|—)\s+/i);
  const days = ends.map((end) => date(end, order, zone));
  if (days.length > 2 || days.includes(null) || !days.some(Boolean)) return null;

  return `${days[0]}..${days[1] ?? days[0]}`;
}

interface Choosing {
  field: ImportField;
  emails: Record<string, string>;
  picked: Record<string, string>;
}

/** The name of what the person says that a choice of the file is, in "picked". */
/** The currency of every amount of the file, which the person says once. */
export const CURRENCY = 'currency';
export const currencyOf = (field: ImportField, picked: Record<string, string>) =>
  picked[CURRENCY] ?? field.currencies?.[0] ?? '';

export const optionKey = (field: string, name: string) => `option:${field}:${plain(name)}`;

/** The choice of a custom field that a text of the file means, or nothing when the person has to say it. */
export function choiceOf(text: string, { field, emails, picked }: Choosing): string | undefined {
  const options = (field.options ?? []).filter((one) => one.value);
  const said = picked[optionKey(field.name, text)];
  if (said !== undefined) return said;
  const word = plain(text);
  const same = options.find((one) => plain(optionText(one)) === word || plain(one.value) === word);
  if (same) return same.value;
  if (options.some((one) => one.as === 'person')) {
    const match = personFor(text, options, emails);

    return match.sure ? match.id : undefined;
  }
  if (options.length === 2 && options.every((one) => one.value === '1' || one.value === '0')) {
    if (/^(sim|s|yes|y|true|verdadeiro|x)$/.test(word)) return '1';
    if (/^(nao|n|no|false|falso)$/.test(word)) return '0';
  }

  return undefined;
}

interface Item {
  text: string;
  done: boolean;
  about: string;
}

const MAX_ITEM = 200;
const MAX_ABOUT = 2000;
export const MAX_ITEMS = 200;
export const MAX_NAME = 160;
export const MAX_TAGS = 10;
export const MAX_TAG = 30;

/** The items of a checklist, from lines, from "1. one 2. two", or from the JSON of ClickUp. */
export function itemsOf(text: string): Item[] {
  let lines: { text: string; done: boolean }[] = [];
  try {
    const read: unknown = JSON.parse(text);
    if (read && typeof read === 'object')
      lines = Object.values(read)
        .flat(2)
        .map((one: unknown) => {
          const item = (one && typeof one === 'object' ? one : { name: one }) as { name?: unknown; resolved?: unknown };

          // A name that is not a text stays as it is in the file, so that nothing is lost.
          const name = typeof item.name === 'string' ? item.name : item.name == null ? '' : JSON.stringify(item.name);

          return { text: name, done: !!item.resolved };
        });
  } catch {
    // It is a text.
  }
  if (!lines.length)
    lines = (text.includes('\n') ? text.split('\n') : text.split(/;\s*|(?:^|\s+)\d+[.)]\s+/)).map((one) => ({
      text: one.replace(/^\s*(?:[-•*]\s*)?(\[.?\]|[-•*]|\d+[.)])\s*/, ''),
      done: /^\s*(?:[-•*]\s*)?\[x\]/i.test(one),
    }));

  return lines
    .map((one) => ({ ...one, text: one.text.trim() }))
    .filter((one) => one.text)
    .map(({ text: all, done }) => {
      const letters = [...all];
      if (letters.length <= MAX_ITEM) return { text: all, done, about: '' };

      // The whole text goes below the item, so that nothing is lost.
      return { text: `${letters.slice(0, MAX_ITEM - 1).join('')}…`, done, about: letters.slice(0, MAX_ABOUT).join('') };
    });
}

/** An option and how many of it, from a text such as "Instagram: 3" or "Instagram". */
export function amountOf(text: string, options: Option[]): [string, number] | undefined {
  const find = (name: string) => options.find((one) => plain(optionText(one)) === plain(name))?.value;
  const alone = find(text);
  if (alone !== undefined) return [alone, 1];
  const parts = /^(.+?)[\s:(x]+(\d+)\)?$/.exec(text.trim());
  const option = parts ? find(parts[1]) : undefined;

  return option === undefined ? undefined : [option, Number(parts![2])];
}

/** A value that the person has to fix. Column is -1 when no column of the file has it. */
export interface Wrong {
  column: number;
  text: string;
}

/** A row of the file, before the person says who is who. */
export interface Draft {
  /** Its position in the file, and its line there. */
  at: number;
  line: number;
  name: string;
  into: string;
  client: string;
  status: string;
  people: string[];
  parent: string;
  /** The other tool says that it is finished, and maybe when. */
  done: boolean;
  finished: string;
  archived: boolean;
  /** The texts that go to the description, each with the name of its column. */
  notes: [string, string][];
  lists: { name: string; items: Item[] }[];
  /** How many of each option, such as pieces for a channel. A part of another record has none. */
  amounts: { field: string; option: string; count: number }[];
  /** The options of the file that the agency does not have. */
  unknown: string[];
  /** The same for the custom fields, which stay empty until the person says what each one is. */
  odd: { field: string; text: string }[];
  /** The values of the other fields, by name. */
  values: Record<string, string[]>;
  wrong: Wrong[];
}

interface Reading {
  table: Table;
  kind: Kind;
  /** The field of each column. */
  map: string[];
  order: Order;
  zone: string;
  /** What the person corrected, by "row:column". */
  fixes: Record<string, string>;
  /** Who of the team has each address, and what the person chose for a name of the file. */
  emails?: Record<string, string>;
  picked?: Record<string, string>;
}

export function drafts({ table, kind, map, order, zone, fixes, emails = {}, picked = {} }: Reading): Draft[] {
  const columns = new Map(
    kind.fields.map((field) => [field.name, map.flatMap((name, at) => (name === field.name ? [at] : []))]),
  );
  const seconds = table.headers.map((name) => plain(name) === 'original estimate'); // Of Jira.

  // Excel keeps 12% as 0.12.
  const parts = new Set(
    kind.fields
      .filter((field) => {
        const at = columns.get(field.name)?.[0] ?? -1;

        return table.exact && field.unit === '%' && at >= 0 && table.rows.every((row) => !(Math.abs(+row[at]) > 1));
      })
      .map((field) => field.name),
  );

  /** What a custom field gets from a text of the file. */
  const customOf = (field: ImportField, text: string): { values: string[]; odd: string[]; wrong?: string } => {
    const of = (value: string | null, wrong: string) =>
      value === null ? { values: [], odd: [], wrong } : { values: value ? [value] : [], odd: [] };
    if (!text) return of('', '');
    switch (field.kind) {
      case 'select':
      case 'choices': {
        const choosing = { field, emails, picked };
        // A name may have a comma.
        const alone = field.kind === 'select' || choiceOf(text, choosing) !== undefined;
        const names = alone ? [text] : unique(split(text));
        const found = names.map((name) => choiceOf(name, choosing));

        return {
          values: [...new Set(found.filter((one): one is string => !!one))],
          odd: names.filter((name, at) => found[at] === undefined || picked[optionKey(field.name, name)] !== undefined),
        };
      }
      case 'date':
        return of(date(text, order, zone), t('core.import.not_a_date', { value: text }));
      case 'moment':
        return of(momentOf(text, order, zone, table.exact), t('core.import.not_a_date', { value: text }));
      case 'period':
        return of(periodOf(text, order, zone), t('core.import.not_a_date', { value: text }));
      case 'time':
        return of(timeOf(text, table.exact), t('core.import.not_a_time', { value: text }));
      case 'money': {
        const number = decimalOf(text, { exact: table.exact });

        return of(number && `${number} ${currencyOf(field, picked)}`, t('core.fields.not_a_number'));
      }
      case 'decimal': {
        const number = decimalOf(text, { exact: table.exact });
        if (field.unit === 'h' && number === null) {
          const time = hours(text);

          return of(time === null ? null : String(Math.round(time * 100) / 100), t('core.fields.not_a_number'));
        }
        const share = number !== null && parts.has(field.name);

        return of(share ? String(+(+number * 100).toFixed(4)) : number, t('core.fields.not_a_number'));
      }
      case 'format': {
        const written = restoreNumber(field.format!, text);

        return of(written, moduleText(`${field.format!.label}_wrong`));
      }
      case 'color':
        return of(typedColor(text), '');
      case 'link':
        return of(/^[\w-]+(\.[\w-]+)+([/?#]|$)/.test(text) ? `https://${text}` : text, '');
      case 'rich':
        return of(richOf(text), '');
    }
    if (field.max && [...text].length > field.max) return of(null, t('core.form.too_long', { max: field.max }));

    return of(field.role === 'record' ? unlinked(text) : text, '');
  };

  return table.rows.map((source, at) => {
    const cell = (column: number) => (fixes[`${at}:${column}`] ?? source[column]).trim();
    const draft: Draft = {
      at,
      line: table.lines[at],
      name: '',
      into: '',
      client: '',
      status: '',
      people: [],
      parent: '',
      done: false,
      finished: '',
      archived: false,
      notes: [],
      amounts: [],
      unknown: [],
      odd: [],
      lists: [],
      values: {},
      wrong: [],
    };
    for (const field of kind.fields) {
      const all = columns.get(field.name) ?? [];
      const column = all[0] ?? -1;
      const filled = all.map((one) => [table.headers[one], cell(one)]).filter(([, text]) => text) as [string, string][];
      const text = filled[0]?.[1] ?? '';
      const refuse = (reason: string) => draft.wrong.push({ column, text: reason });
      switch (field.role) {
        case 'into':
          draft.into = unlinked(text).split('\n')[0].trim();
          // Asana lists every project of the task. Elsewhere, a comma is part of the name.
          if (plain(table.headers[column] ?? '') === 'projects') draft.into = draft.into.split(',')[0].trim();
          if ([...draft.into].length > (field.max ?? MAX_NAME))
            refuse(t('core.form.too_long', { max: field.max ?? MAX_NAME }));
          continue;
        case 'client':
          draft.client = unlinked(text);
          if (field.required && !text) refuse(t('core.form.required'));
          if ([...draft.client].length > MAX_NAME) refuse(t('core.form.too_long', { max: MAX_NAME }));
          continue;
        case 'status':
          draft.status = text;
          continue;
        case 'part':
          draft.parent = /^null$/i.test(text) ? '' : unlinked(text);
          continue;
        case 'archived':
          draft.archived = yes(text);
          continue;
        case 'finished':
          draft.done = yes(text);
          // Some tools have a date here, and others only yes or no.
          draft.finished = (draft.done && date(text, order, zone)) || '';
          continue;
        case 'note':
          draft.notes = filled;
          continue;
        case 'rank': {
          const rank = rankOf(text, field.options ?? []);
          if (rank) draft.values[field.name] = [rank];
          continue;
        }
      }
      if (field.text && field !== kind.fields[0]) {
        const read = customOf(field, text);
        if (read.wrong) refuse(read.wrong);
        else if (read.values.length) draft.values[field.name] = read.values;
        draft.odd.push(...read.odd.map((one) => ({ field: field.name, text: one })));
        continue;
      }
      switch (field.kind) {
        case 'people':
          draft.people = unique(filled.flatMap(([, value]) => split(unlinked(value))));
          continue;
        case 'tags': {
          const tags = unique(filled.flatMap(([, value]) => split(value)));
          if (tags.length > MAX_TAGS) refuse(t('core.form.too_many_tags', { max: MAX_TAGS }));
          if (tags.some((tag) => [...tag].length > MAX_TAG)) refuse(t('core.form.tag_too_long', { max: MAX_TAG }));
          if (tags.length) draft.values[field.name] = tags;
          continue;
        }
        case 'amounts': {
          const names = unique(filled.flatMap(([, value]) => split(value)));
          const found = names.map((name) => amountOf(name, field.options ?? []));
          const rows = new Map(found.flatMap((one) => (one ? [one] : [])));
          for (const [option, count] of rows) {
            if (count < 1 || count > (field.max ?? Infinity))
              refuse(t('core.form.number', { min: 1, max: field.max ?? 0 }));
            draft.amounts.push({ field: field.name, option, count });
          }
          draft.unknown.push(...names.filter((_, i) => !found[i]));
          continue;
        }
        case 'checklists':
          for (const [name, value] of filled) {
            const items = itemsOf(value);
            for (let from = 0; from < items.length; from += MAX_ITEMS)
              draft.lists.push({ name: [...name].slice(0, 80).join(''), items: items.slice(from, from + MAX_ITEMS) });
          }
          continue;
        case 'date': {
          const day = date(text, order, zone);
          if (day === null) refuse(t('core.import.not_a_date', { value: text }));
          if (day) draft.values[field.name] = [day];
          continue;
        }
        case 'hours': {
          const read = seconds[column] && /^\d+$/.test(text) ? Number(text) / 3600 : hours(text);
          if (read === null) refuse(t('core.import.not_hours', { value: text }));
          if (read) draft.values[field.name] = [String(Math.round(read * 100) / 100)];
          continue;
        }
        case 'check':
          if (yes(text)) draft.values[field.name] = ['1'];
          continue;
        case 'select': {
          const choice = (field.options ?? []).find((one) => plain(optionText(one)) === plain(text));
          if (choice) draft.values[field.name] = [choice.value];
          continue;
        }
      }
      if (field === kind.fields[0]) draft.name = text;
      if (field.required && !text) refuse(t('core.form.required'));
      if ([...text].length > (field.max ?? MAX_NAME)) refuse(t('core.form.too_long', { max: field.max ?? MAX_NAME }));
      if (field.role === 'email' && text && !/^[^\s@<>,;]+@[^\s@<>,;]+$/.test(text)) refuse(t('core.import.email'));
      if (text) draft.values[field.name] = [text];
    }
    for (const { name, formats, by = '' } of kind.fields) {
      const text = draft.values[name]?.[0];
      const known = formats?.[draft.values[by]?.[0] ?? ''];
      if (!text || !known?.length) continue;
      const written = known.map((format) => restoreNumber(format, text)).find((one) => one !== null);
      if (written) draft.values[name] = [written];
      else draft.wrong.push({ column: columns.get(name)?.[0] ?? -1, text: t('core.import.wrong_number') });
    }
    const { start, due } = draft.values;
    if (start && due && due[0] < start[0])
      draft.wrong.push({ column: columns.get('due')?.[0] ?? -1, text: t('core.import.due_before_start') });

    return draft;
  });
}

export function unique(list: string[]): string[] {
  const seen = new Set<string>();

  return list.filter((one) => {
    const name = plain(one);
    if (!name || seen.has(name)) return false;
    seen.add(name);

    return true;
  });
}
