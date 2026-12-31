import { t, type MessageKey, type MessageValues } from '../../../../web/ui-kit';

// Reads the file of a person into one table: CSV, Excel, JSON, the export of Trello, or the ZIP of Notion. It
// runs in the browser, and the file itself never leaves it.

export interface Table {
  headers: string[];
  rows: string[][];
  /** The line of each row in the file, for the person to find it. */
  lines: number[];
  /** A program wrote the values, as Excel does: 2.345 is never two thousand. */
  exact?: boolean;
}

export interface Found {
  /** Where the file seems to come from. */
  tool: string;
  table: Table;
  /** The name of the project or of the board, when the file has one. */
  title: string;
  /** What the file has and does not enter. */
  left: string[];
}

/** Why a file cannot be read, for the person. */
export class Unreadable extends Error {
  constructor(key: MessageKey, values?: MessageValues) {
    super(t(key, values));
  }
}

export const MAX_BYTES = 10 * 1024 * 1024;
/** What a compressed file may become, against one made to fill the memory. */
const MAX_INFLATED = 100 * 1024 * 1024;

/** A text without accents, capitals, and double spaces, to compare names. */
export const plain = (text: string) =>
  text
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '')
    .toLowerCase()
    .trim()
    .replace(/\s+/g, ' ');

/** Excel in Windows still writes CSV files that are not UTF-8. */
export function decode(bytes: Uint8Array): string {
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder(bytes[0] === 0xff && bytes[1] === 0xfe ? 'utf-16le' : 'windows-1252').decode(bytes);
  }
}

export function csv(text: string): string[][] {
  // The names of the columns may be on any of the first lines.
  const first = text.slice(0, 4000);
  const mark = [',', ';', '\t'].sort((a, b) => first.split(b).length - first.split(a).length)[0];
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') cell += c;
      else if (text[i + 1] === '"') {
        cell += '"';
        i++;
      } else quoted = false;
    } else if (c === '"' && !cell) quoted = true;
    else if (c === mark) {
      row.push(cell);
      cell = '';
    } else if (c === '\n') {
      row.push(cell.replace(/\r$/, ''));
      rows.push(row);
      row = [];
      cell = '';
    } else cell += c;
  }
  if (cell || row.length) rows.push([...row, cell]);

  return rows;
}

interface Zipped {
  name: string;
  method: number;
  size: number;
  at: number;
}

/** The files inside a ZIP, and how to open one. */
function unzip(bytes: Uint8Array) {
  const damaged = new Unreadable('core.import.damaged_file');
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  let end = bytes.length - 22;
  while (end >= 0 && view.getUint32(end, true) !== 0x06054b50) end--;
  if (end < 0) throw damaged;
  const files: Zipped[] = [];
  try {
    for (let i = 0, at = view.getUint32(end + 16, true); i < view.getUint16(end + 10, true); i++) {
      const length = view.getUint16(at + 28, true);
      files.push({
        name: new TextDecoder().decode(bytes.subarray(at + 46, at + 46 + length)),
        method: view.getUint16(at + 10, true),
        size: view.getUint32(at + 20, true),
        at: view.getUint32(at + 42, true),
      });
      at += 46 + length + view.getUint16(at + 30, true) + view.getUint16(at + 32, true);
    }
  } catch {
    throw damaged;
  }

  const open = async (file: Zipped): Promise<Uint8Array> => {
    try {
      const from = file.at + 30 + view.getUint16(file.at + 26, true) + view.getUint16(file.at + 28, true);
      const data = bytes.slice(from, from + file.size);
      if (file.method === 0) return data;

      return await inflate(data);
    } catch {
      throw damaged;
    }
  };

  return { files, open };
}

async function inflate(data: Uint8Array<ArrayBuffer>): Promise<Uint8Array> {
  const reader = new Blob([data]).stream().pipeThrough(new DecompressionStream('deflate-raw')).getReader();
  const parts: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    parts.push(value);
    size += value.length;
    if (size > MAX_INFLATED) {
      await reader.cancel();
      throw new Error('The file is too large');
    }
  }
  const all = new Uint8Array(size);
  let at = 0;
  for (const part of parts) {
    all.set(part, at);
    at += part.length;
  }

  return all;
}

const ENTITIES: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" };
export const unescape = (text: string) =>
  text.replace(/&(#x?)?(\w+);/g, (all, mark: string | undefined, code: string) => {
    if (!mark) return ENTITIES[code] ?? all;
    const point = parseInt(code, mark === '#x' ? 16 : 10);

    return point <= 0x10ffff ? String.fromCodePoint(point) : all;
  });

/** The elements with a name in a part of a spreadsheet, whose XML a program always writes. */
function elements(xml: string, name: string): { attributes: string; inside: string }[] {
  const all = xml.matchAll(new RegExp(`<(?:\\w+:)?${name}(\\s[^>]*?)?(?:/>|>([\\s\\S]*?)</(?:\\w+:)?${name}>)`, 'g'));

  return [...all].map(([, attributes = '', inside = '']) => ({ attributes, inside }));
}

const wordsOf = (xml: string) =>
  elements(xml.replace(/<(\w+:)?rPh\b[\s\S]*?<\/(\w+:)?rPh>/g, ''), 't')
    .map((one) => unescape(one.inside))
    .join('');
const attribute = (attributes: string, name: string) => new RegExp(`\\s${name}="([^"]*)"`).exec(attributes)?.[1] ?? '';

async function xlsx(zip: ReturnType<typeof unzip>): Promise<string[][]> {
  const xml = async (name: string | undefined) => {
    const file = zip.files.find((one) => one.name === name);

    return file && new TextDecoder().decode(await zip.open(file));
  };
  const words = elements((await xml('xl/sharedStrings.xml')) ?? '', 'si').map((one) => wordsOf(one.inside));
  const other = zip.files.find((one) => /^xl\/worksheets\/[^/]+\.xml$/.test(one.name))?.name;
  const sheet = (await xml('xl/worksheets/sheet1.xml')) ?? (await xml(other));
  if (!sheet) throw new Unreadable('core.import.no_sheet');

  return elements(sheet, 'row').map((row) => {
    const cells: string[] = [];
    for (const { attributes, inside } of elements(row.inside, 'c')) {
      const letters = attribute(attributes, 'r').replace(/\d/g, '');
      const at = letters ? [...letters].reduce((sum, one) => sum * 26 + one.charCodeAt(0) - 64, 0) - 1 : cells.length;
      while (cells.length < at && at < 1000) cells.push('');
      const value = unescape(elements(inside, 'v')[0]?.inside ?? '');
      const type = attribute(attributes, 't');
      cells[Math.min(at, 1000)] =
        type === 's' ? (words[Number(value)] ?? '') : type === 'inlineStr' ? wordsOf(inside) : value;
    }

    return cells;
  });
}

/**
 * Finds the names of the columns. They are not always on the first row: some tools put the name of the board,
 * and of each group, on rows of their own.
 */
export function table(raw: string[][], known: Set<string>): Table & { above: string } {
  const all = raw
    .map((cells, at) => ({ cells: cells.map((cell) => (cell ?? '').trim()), line: at + 1 }))
    .filter((one) => one.cells.some(Boolean));
  if (!all.length) throw new Unreadable('core.import.empty_file');
  const filled = (cells: string[]) => cells.filter(Boolean).length;
  const score = (cells: string[]) =>
    cells.filter((cell) => known.has(plain(cell))).length * 10 + Math.min(9, filled(cells));
  const header = all.slice(0, 10).reduce((best, one) => (score(one.cells) > score(best.cells) ? one : best));
  const from = all.indexOf(header);
  const title = header.cells.join('\n');
  const headers = header.cells.map((name, at) => name || t('core.import.column', { number: at + 1 }));
  const width = Math.max(...all.slice(from).map((one) => one.cells.length));
  while (headers.length < width) headers.push(t('core.import.column', { number: headers.length + 1 }));

  // The export of monday.com repeats the names of the columns below the name of each group.
  const alone = (cells: string[]) => headers.length > 2 && filled(cells) === 1 && !!cells[0];
  const isHeader = (at: number) => all[at]?.cells.join('\n') === title;
  const grouped = from > 0 && all.some((_, at) => at > from && isHeader(at));
  let group = from > 0 && alone(all[from - 1].cells) ? all[from - 1].cells[0] : '';
  const rows: string[][] = [];
  const lines: number[] = [];
  for (let at = from + 1; at < all.length; at++) {
    const { cells, line } = all[at];
    if (isHeader(at)) continue;
    if (grouped && alone(cells) && isHeader(at + 1)) {
      group = cells[0];
      continue;
    }
    if (grouped && !cells[0]) continue; // The totals of a group have no name.
    const row = headers.map((_, at) => cells[at] ?? '');
    rows.push(grouped ? [...row, group] : row);
    lines.push(line);
  }
  if (grouped) headers.push(t('core.import.group'));
  if (!rows.length) throw new Unreadable('core.import.only_header');

  return { headers, rows, lines, above: from > 0 ? (all[0].cells.find(Boolean) ?? '') : '' };
}

// The content of a JSON is of a stranger: every value is read with one of these.
type Json = Record<string, unknown>;
const isObject = (value: unknown): value is Json => !!value && typeof value === 'object' && !Array.isArray(value);
const objects = (value: unknown): Json[] => (Array.isArray(value) ? value.filter(isObject) : []);
const text = (value: unknown): string =>
  typeof value === 'string' ? value : typeof value === 'number' ? String(value) : '';

/** An item of a checklist, as convert.ts reads it. */
const item = (name: string, done: boolean) => `[${done ? 'x' : ' '}] ${name.replace(/\s+/g, ' ')}`;

function trello(board: Json): Found {
  const by = (list: unknown) => new Map(objects(list).map((one) => [one.id, one]));
  const lists = by(board.lists);
  const members = by(board.members);
  const labels = by(board.labels);
  const cards = objects(board.cards);
  const yes = t('core.import.yes');
  const checklists = objects(board.checklists);
  const position = (one: Json) => Number(one.pos) || 0;
  const rows = cards.map((card) => {
    const list = lists.get(card.idList);
    const tags = objects(card.labels).length
      ? objects(card.labels)
      : (Array.isArray(card.idLabels) ? card.idLabels : []).map((id) => labels.get(id));

    return [
      text(card.name),
      text(list?.name),
      text(card.desc),
      (Array.isArray(card.idMembers) ? card.idMembers : [])
        .map((id) => text(members.get(id)?.fullName))
        .filter(Boolean)
        .join('\n'),
      tags
        .map((one) => text(one?.name) || text(one?.color))
        .filter(Boolean)
        .join('\n'),
      text(card.start),
      text(card.due),
      card.dueComplete ? yes : '',
      checklists
        .filter((one) => one.idCard === card.id)
        .sort((a, b) => position(a) - position(b))
        .flatMap((one) => objects(one.checkItems).sort((a, b) => position(a) - position(b)))
        .map((one) => item(text(one.name), one.state === 'complete'))
        .join('\n'),
      card.closed || list?.closed ? yes : '',
    ];
  });
  if (!rows.length) throw new Unreadable('core.import.empty_file');

  const comments = objects(board.actions).filter((one) => one.type === 'commentCard').length;
  const files = cards.reduce((sum, card) => {
    const badges = isObject(card.badges) ? Number(card.badges.attachments) || 0 : 0;

    return sum + (objects(card.attachments).length || badges);
  }, 0);

  return {
    tool: 'Trello',
    title: text(board.name),
    left: [
      ...(comments ? [t('core.import.comments', { count: comments })] : []),
      ...(files ? [t('core.import.attachments', { count: files })] : []),
    ],
    table: {
      headers: [
        t('core.import.trello_card'),
        t('core.import.trello_list'),
        t('core.import.trello_description'),
        t('core.import.trello_members'),
        t('core.import.trello_labels'),
        t('core.import.trello_start'),
        t('core.import.trello_due'),
        t('core.import.trello_done'),
        t('core.import.trello_checklist'),
        t('core.import.trello_archived'),
      ],
      rows,
      lines: rows.map((_, at) => at + 1),
    },
  };
}

const PROJECTS = ['projetos', 'projects'];
const TASKS = ['tarefas', 'tasks'];
const pick = (from: Json, names: string[]) => names.map((name) => from[name]).find((value) => value !== undefined);
const nameOf = (one: Json) => text(pick(one, ['nome', 'name', 'tarefa', 'task', 'text', 'title']));

function cellOf(name: string, value: unknown): string {
  if (value === true) return t('core.import.yes');
  if (Array.isArray(value)) {
    const checklist = /check|passos|steps/i.test(name);

    return value
      .map((one) => {
        const said = isObject(one) ? nameOf(one) : text(one);

        return checklist && said ? item(said, isObject(one) && !!(one.done ?? one.feito)) : said;
      })
      .filter(Boolean)
      .join('\n');
  }

  return isObject(value) ? nameOf(value) : text(value);
}

function json(source: string): Found {
  let data: unknown;
  try {
    data = JSON.parse(source);
  } catch {
    throw new Unreadable('core.import.damaged_json');
  }
  if (isObject(data) && Array.isArray(data.cards) && Array.isArray(data.lists)) return trello(data);

  let tool = t('core.import.from_json');
  const left: string[] = [];
  let list = objects(data);
  const projects = isObject(data) ? objects(pick(data, PROJECTS)) : [];
  if (projects.length) {
    // The format of the instructions for an AI.
    tool = t('core.import.from_plan');
    const tasks = (one: Json) => objects(pick(one, TASKS));
    const empty = projects.filter((one) => !tasks(one).length).length;
    if (empty === projects.length) list = projects;
    else {
      if (empty) left.push(t('core.import.empty_projects', { count: empty }));
      list = projects.flatMap((one) =>
        tasks(one).flatMap((task) => {
          const within = { projeto: nameOf(one), cliente: pick(one, ['cliente', 'client']) };
          // A task of a task is a subtask.
          const parts = objects(pick(task, ['subtarefas', 'subtasks']));

          return [
            { ...within, ...without(task, ['subtarefas', 'subtasks']) },
            ...parts.map((part) => ({ ...within, ...part, parent: nameOf(task) })),
          ];
        }),
      );
    }
  } else if (isObject(data)) {
    list = objects(Object.values(data).find((one) => objects(one).length > 0));
  }
  if (!list.length) throw new Unreadable('core.import.no_list');
  const headers = [...new Set(list.flatMap((one) => Object.keys(one)))];

  return {
    tool,
    title: '',
    left,
    table: {
      headers,
      rows: list.map((one) => headers.map((name) => cellOf(name, one[name]).trim())),
      lines: list.map((_, at) => at + 1),
      exact: true,
    },
  };
}

const without = (from: Json, names: string[]) =>
  Object.fromEntries(Object.entries(from).filter(([name]) => !names.includes(name)));

/** The columns that only the export of one tool has. */
const MARKS: [string, string[]][] = [
  ['Asana', ['section/column', 'blocked by (dependencies)', 'assignee email']],
  ['ClickUp', ['task content', 'space name', 'task custom id']],
  ['Microsoft Planner', ['bucket name', 'nome do bucket']],
  ['Jira', ['issue key', 'chave da item', 'issue id']],
  ['Trello', ['card name', 'card id']],
  ['PEMD', ['como (passos)']],
];

function named(raw: string[][], from: string, file: string, known: Set<string>): Found {
  const { above, ...read } = table(raw, known);
  const names = read.headers.map(plain);
  const grouped = above && names[names.length - 1] === plain(t('core.import.group'));
  const tool = MARKS.find(([, marks]) => marks.some((mark) => names.includes(mark)))?.[0];
  const at = names.findIndex((name) => /anexo|attachment/.test(name));
  const files = at < 0 ? 0 : read.rows.filter((row) => row[at] && row[at] !== '[]').length;
  const name = file.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ');

  return {
    tool: tool ?? (grouped ? 'monday.com' : from),
    table: read,
    title: above || name,
    left: files ? [t('core.import.attachments_of', { count: files })] : [],
  };
}

async function notion(zip: ReturnType<typeof unzip>, file: string, known: Set<string>): Promise<Found> {
  const tables = zip.files.filter((one) => /\.csv$/i.test(one.name));
  if (!tables.length) {
    // Notion puts the export of a large page in a ZIP inside another.
    const inner = zip.files.find((one) => /\.zip$/i.test(one.name));
    if (inner) return notion(unzip(await zip.open(inner)), file, known);
    throw new Unreadable('core.import.no_table');
  }
  // Each table comes twice: as the person sees it, and with every row.
  const whole = tables.filter((one) => /_all\.csv$/i.test(one.name));
  const choices = (whole.length ? whole : tables).sort((a, b) => b.size - a.size);
  // The name of the file ends with a code of Notion.
  const title = (choices[0].name.split('/').pop() ?? file).replace(/( [0-9a-f]{32})?(_all)?\.csv$/i, '');
  const text = decode(await zip.open(choices[0])).replace(/^\ufeff/, '');
  const found = named(csv(text), 'Notion', `${title}.csv`, known);
  if (choices.length > 1) found.left.push(t('core.import.other_tables', { count: choices.length - 1 }));

  return found;
}

/** Reads a file. "known" has the names of columns that some kind of record recognizes, in their plain form. */
export async function read(file: string, bytes: Uint8Array, known: Set<string>): Promise<Found> {
  if (bytes.length > MAX_BYTES) throw new Unreadable('core.import.too_big');
  const starts = (...all: number[]) => all.every((byte, at) => bytes[at] === byte);
  if (starts(0x50, 0x4b)) {
    const zip = unzip(bytes);
    if (zip.files.some((one) => one.name === '[Content_Types].xml')) {
      const found = named(await xlsx(zip), t('core.import.from_excel'), file, known);
      found.table.exact = true;

      return found;
    }

    return notion(zip, file, known);
  }
  if (starts(0xd0, 0xcf)) throw new Unreadable('core.import.old_excel');
  if (starts(0x25, 0x50, 0x44, 0x46)) throw new Unreadable('core.import.pdf');
  const text = decode(bytes).replace(/^\ufeff/, '');
  if (text.includes('\0')) throw new Unreadable('core.import.unknown_type');

  return /^\s*[[{]/.test(text) ? json(text) : named(csv(text), t('core.import.from_csv'), file, known);
}
