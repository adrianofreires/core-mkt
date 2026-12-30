import { beforeAll, expect, test, vi } from 'vite-plus/test';
import numbers from '../../../../web/ui-kit/testdata/formats.json';
import type { Format } from '../../../../web/ui-kit';
import texts from '../../../../lang/core/en.json';
import { setCatalog } from '../../../../web/ui-kit/i18n';
import {
  CURRENCY,
  date,
  drafts,
  guessKind,
  guessMap,
  hours,
  itemsOf,
  knownNames,
  orderOf,
  personFor,
  statusFor,
  type ImportField,
  type Kind,
} from './convert';
import { batchOf, prepare, type Answers } from './prepare';
import { plain, read, type Found } from './read';
import { richOf } from './rich';

beforeAll(() => {
  vi.stubGlobal('document', { documentElement: { lang: 'en' } });
  setCatalog({
    ...texts,
    ...Object.fromEntries([...tasks.fields, ...contacts.fields].map((one) => [one.label, one.label])),
    ...Object.fromEntries(
      ['open', 'doing', 'client', 'done', 'low', 'normal', 'high', 'urgent'].map((one) => [one, one]),
    ),
  });
});

const field = (name: string, kind: string, words: string[], more: Partial<ImportField> = {}) =>
  ({ name, kind, label: `x.${name}`, words, ...more }) as ImportField;
const option = (value: string) => ({ value, label: value });
const named = (text: string) => ({ value: text.toLowerCase(), text });

const tasks: Kind = {
  key: 'projects.task',
  into: 'projects.project',
  path: '/tasks',
  texts: '',
  parts: 50,
  takers: [],
  statuses: [
    { value: 's1', label: 'open' },
    { value: 's2', label: 'doing', kind: 'doing' },
    { value: 's3', label: 'client', kind: 'client' },
    { value: 's4', label: 'done', kind: 'finished', final: true },
  ] as Kind['statuses'],
  fields: [
    field('title', 'text', ['nome da tarefa', 'tarefa', 'task name', 'nome', 'name', 'acao', 'item'], {
      required: true,
      max: 160,
    }),
    field('project', 'text', ['projeto', 'project', 'projects', 'list name'], { role: 'into', max: 160 }),
    field('client', 'text', ['cliente'], { role: 'client' }),
    field('status', 'select', ['status', 'list', 'section/column', 'group'], { role: 'status' }),
    field(
      'people',
      'people',
      ['responsavel', 'responsaveis', 'assignee', 'assignees', 'assignee email', 'members', 'person'],
      { many: true },
    ),
    field('start', 'date', ['inicio', 'start date']),
    field('due', 'date', ['prazo', 'due date', 'date']),
    field('priority', 'select', ['prioridade', 'priority'], {
      role: 'rank',
      options: ['low', 'normal', 'high', 'urgent'].map(option),
    }),
    field('hours', 'hours', ['horas', 'time estimated']),
    field('pieces', 'amounts', ['canal', 'channels'], {
      many: true,
      max: 999,
      options: ['Instagram', 'Blog'].map(named),
    }),
    field('tags', 'tags', ['tags', 'labels'], { many: true }),
    field('checklist', 'checklists', ['checklist', 'checklists', 'como (passos)'], { many: true }),
    field('parent', 'text', ['parent task', 'parent', 'parent id'], { role: 'part' }),
    field('description', 'rich', ['notes', 'por que', 'description'], { role: 'note', many: true }),
    field('finished', 'date', ['completed at', 'due date complete'], { role: 'finished' }),
    field('archived', 'check', ['archived'], { role: 'archived' }),
  ],
};
const contacts: Kind = {
  ...tasks,
  key: 'core.contact',
  into: undefined,
  parts: 0,
  statuses: null,
  fields: [
    field('name', 'text', ['nome', 'name'], { required: true, max: 160 }),
    field('client', 'text', ['empresa', 'company'], { role: 'client', required: true }),
    field('job', 'text', ['cargo']),
    field('email', 'text', ['e-mail', 'email'], { role: 'email' }),
  ],
};
const known = knownNames([tasks, contacts]);

const open = (source: string | Uint8Array, name = 'file.csv') =>
  read(name, typeof source === 'string' ? new TextEncoder().encode(source) : source, known);
const draftsOf = ({ table }: Found, kind = tasks) =>
  drafts({ table, kind, map: guessMap(table, kind), order: 'dmy', zone: 'America/Sao_Paulo', fixes: {} });
const answers: Answers = {
  statusOf: (name) => statusFor(name, tasks),
  personOf: (name) => (plain(name).startsWith('ana') ? 'm1' : ''),
  intoOf: (name, client) => (name ? { id: '', name, client } : null),
  client: '',
  keepFinished: true,
  keepArchived: false,
  out: new Set(),
};
const ready = (found: Found, more: Partial<Answers> = {}) =>
  prepare(draftsOf(found), found.table, tasks, { ...answers, ...more });

/** Writes a ZIP, with some files compressed. */
async function zip(files: Record<string, string | Uint8Array>, deflated = false): Promise<Uint8Array> {
  const local: number[] = [];
  const central: number[] = [];
  const two = (n: number) => [n & 255, (n >> 8) & 255];
  const four = (n: number) => [...two(n & 0xffff), ...two(n >>> 16)];
  for (const [name, content] of Object.entries(files)) {
    const raw = typeof content === 'string' ? new TextEncoder().encode(content) : content;
    const stream = new Blob([raw.slice()]).stream().pipeThrough(new CompressionStream('deflate-raw'));
    const data = deflated ? new Uint8Array(await new Response(stream).arrayBuffer()) : raw;
    const title = new TextEncoder().encode(name);
    const about = [
      ...two(20),
      ...two(0),
      ...two(deflated ? 8 : 0),
      ...four(0),
      ...four(0),
      ...four(data.length),
      ...four(raw.length),
    ];
    central.push(
      ...four(0x02014b50),
      ...two(20),
      ...about,
      ...two(title.length),
      ...Array<number>(12).fill(0),
      ...four(local.length),
      ...title,
    );
    local.push(...four(0x04034b50), ...about, ...two(title.length), ...two(0), ...title, ...data);
  }
  const count = two(Object.keys(files).length);

  return new Uint8Array([
    ...local,
    ...central,
    ...four(0x06054b50),
    ...four(0),
    ...count,
    ...count,
    ...four(central.length),
    ...four(local.length),
    0,
    0,
  ]);
}

test('a spreadsheet in CSV may use semicolons, quotes, lines inside a cell, and the letters of Windows', async () => {
  const { table } = await open('\ufeffNome;Notes;Prazo\r\n"Um; dois";"a\nb ""c""";10/04/2026\r\n\r\nTrês;;\r\n');
  expect(table.headers).toEqual(['Nome', 'Notes', 'Prazo']);
  expect(table.rows).toEqual([
    ['Um; dois', 'a\nb "c"', '10/04/2026'],
    ['Três', '', ''],
  ]);
  const windows = Uint8Array.from('Nome;Status\nCria\u00e7\u00e3o;x', (c) => c.charCodeAt(0));
  expect((await open(windows)).table.rows[0][0]).toBe('Criação');
});

test('a spreadsheet of Excel is read, also when the cells skip columns', async () => {
  const sheet = `<worksheet><sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="inlineStr"><is><t>Prazo</t></is></c><c r="C1" t="s"><v>1</v></c></row>
    <row r="2"><c r="A2" t="s"><v>2</v></c><c r="C2"><v>6</v></c></row></sheetData></worksheet>`;
  const strings =
    '<sst><si><t>Tarefa</t></si><si><t>Horas</t></si><si><r><t>Fotos </t></r><r><t>&amp; v&#xED;deo</t></r></si></sst>';
  const file = await zip(
    { '[Content_Types].xml': '', 'xl/sharedStrings.xml': strings, 'xl/worksheets/sheet1.xml': sheet },
    true,
  );
  const found = await open(file, 'plan.xlsx');
  expect(found.table).toMatchObject({ headers: ['Tarefa', 'Prazo', 'Horas'], rows: [['Fotos & vídeo', '', '6']] });
  expect(found.title).toBe('plan');
});

test('the groups of monday.com become a column', async () => {
  const found = await open(
    'Launch\n\nThis week\nName,Person,Date\nA,Ana,2026-04-10\n\nLater\nName,Person,Date\nB,,\n,,2026-04-10\n',
  );
  expect(found).toMatchObject({ tool: 'monday.com', title: 'Launch' });
  expect(found.table.headers.at(-1)).toBe('Group');
  expect(found.table.rows.map((row) => row.at(-1))).toEqual(['This week', 'Later']);
});

test('the table of Notion is inside a ZIP, sometimes inside another', async () => {
  const code = '0123456789abcdef0123456789abcdef';
  const inner = await zip({
    [`Tasks ${code}.csv`]: 'Name,Status\nA,Doing\n',
    [`Tasks ${code}_all.csv`]: 'Name,Status,Projects\nA,Doing,Site (https://www.notion.so/x)\nB,Done,\n',
    'A.md': '# A',
  });
  for (const file of [inner, await zip({ 'Part-1.zip': inner })]) {
    const found = await open(file, 'export.zip');
    expect(found).toMatchObject({ tool: 'Notion', title: 'Tasks' });
    expect(draftsOf(found).map((one) => [one.name, one.into])).toEqual([
      ['A', 'Site'],
      ['B', ''],
    ]);
  }
});

const board = {
  name: 'Site',
  lists: [
    { id: 'l1', name: 'Doing' },
    { id: 'l2', name: 'Old', closed: true },
  ],
  members: [{ id: 'm', fullName: 'Ana Souza' }],
  cards: [
    {
      id: 'c1',
      idList: 'l1',
      name: 'Home',
      desc: 'See https://x.example',
      idMembers: ['m', 'gone'],
      labels: [{ name: 'Web' }],
      due: '2026-04-11T01:00:00.000Z',
      badges: { attachments: 2 },
    },
    { id: 'c2', idList: 'l1', name: 'Done one', dueComplete: true },
    { id: 'c3', idList: 'l2', name: 'Archived' },
  ],
  checklists: [
    {
      idCard: 'c1',
      checkItems: [
        { name: 'second', pos: 2 },
        { name: 'first', pos: 1, state: 'complete' },
      ],
    },
  ],
  actions: [{ type: 'commentCard' }, { type: 'updateCard' }],
};

test('a board of Trello becomes tasks, and says what does not enter', async () => {
  const found = await open(JSON.stringify(board), 'board.json');
  expect(found).toMatchObject({ tool: 'Trello', title: 'Site' });
  expect(found.left).toHaveLength(2);
  const headers = Object.fromEntries(found.table.headers.map((name, at) => [plain(name), at]));
  expect(Object.keys(headers)).toHaveLength(10);
  // Late in Brazil is already the next day in UTC.
  expect(date('2026-04-11T01:00:00.000Z', 'dmy', 'America/Sao_Paulo')).toBe('2026-04-10');
  expect(found.table.rows[0]).toContain('[x] first\n[ ] second');
});

test('the plan that an AI writes becomes projects, tasks, and subtasks', async () => {
  const plan = {
    projetos: [
      {
        nome: 'Plano 2027',
        cliente: 'Padaria',
        tarefas: [
          {
            tarefa: 'Escrever',
            responsaveis: ['Ana', 'Zé'],
            prazo: '2027-01-20',
            horas: 6,
            prioridade: 'high',
            checklist: ['a', { nome: 'b', feito: true }],
            subtarefas: [{ tarefa: 'Fotos' }],
          },
        ],
      },
      { nome: 'Vazio' },
    ],
  };
  const found = await open(JSON.stringify(plan), 'plan.json');
  expect(found.left).toHaveLength(1);
  const { rows } = ready(found);
  const { batch, at } = batchOf(tasks, rows, 'id', 'plan.json');
  expect(batch.into).toEqual([{ id: '', name: 'Plano 2027', client: 'Padaria' }]);
  expect(at).toEqual([0, 1]);
  expect(batch.rows[0]).toMatchObject({
    into: 0,
    values: { title: ['Escrever'], people: ['m1'], due: ['2027-01-20'], hours: ['6'], priority: ['high'] },
  });
  expect(batch.rows[0].values.description[0]).toContain('Zé');
  expect(JSON.parse(batch.rows[0].values.checklist[0])[0].items).toEqual([
    { text: 'a', about: '', by: '' },
    { text: 'b', about: '', by: 'x' },
  ]);
  expect(batch.rows[1]).toMatchObject({ into: 0, part: 0, values: { title: ['Fotos'] } });
});

test('the steps of a plan of PEMD become a checklist', async () => {
  const found = await open(
    'Ação;Como (passos);Por quê;Responsável;Horas\nCampanha;1. Listar 2. Criar 3. Ligar;Vender;Ana;10h\n',
  );
  expect(found.tool).toBe('PEMD');
  const [draft] = draftsOf(found);
  expect(draft.lists[0].items.map((one) => one.text)).toEqual(['Listar', 'Criar', 'Ligar']);
  expect(draft).toMatchObject({ name: 'Campanha', values: { hours: ['10'] }, notes: [['Por quê', 'Vender']] });
});

test.each([
  ['nothing', 'Nome;Prazo\n', 'file.csv'],
  ['an empty file', '', 'file.csv'],
  ['a damaged JSON', '{"a":', 'file.json'],
  ['a JSON without a list', '{"a":1}', 'file.json'],
  ['a PDF', '%PDF-1.7', 'file.pdf'],
  ['a damaged ZIP', 'PK\u0003\u0004nothing', 'file.xlsx'],
  ['a picture', 'GIF89a\0\0', 'file.csv'],
])('%s has a reason that a person understands', async (_, source, name) => {
  await expect(open(source, name)).rejects.toThrow(/^[A-Z].*\s.*\.$/);
});

test('subtasks have one level, and are never a circle', async () => {
  const names = async (rows: string) =>
    ready(await open(`Name,Task ID,Parent ID\n${rows}`)).rows.map((row) => [row.name, row.whole]);
  expect(await names('A,1,\nB,2,1\nC,3,2\nD,4,nowhere')).toEqual([
    ['A', -1],
    ['B', 0],
    ['C', 0],
    ['D', -1],
  ]);
  expect(await names('A,1,2\nB,2,1')).toEqual([
    ['A', -1],
    ['B', -1],
  ]);
  expect(await names('A,1,1')).toEqual([['A', -1]]);
});

test('what the person leaves out takes its parts, and a finished one does not', async () => {
  const found = await open('Name,Status,Parent task\nA,Done,\nB,,A\nC,,\nD,,C');
  const names = (more: Partial<Answers>) => ready(found, more).rows.map((row) => row.name);
  expect(names({})).toEqual(['A', 'B', 'C', 'D']);
  expect(names({ keepFinished: false })).toEqual(['B', 'C', 'D']);
  expect(names({ out: new Set([2]) })).toEqual(['A', 'B']);
});

test('the kind is the one that recognizes more columns', async () => {
  const people = await open('Nome;Cargo;Empresa;E-mail\nBia;Sócia;Padaria;bia@x\n');
  expect(guessKind(people.table, [tasks, contacts], tasks.key)).toBe(contacts);
  const plan = await open('Tarefa;Prazo\nA;\n');
  expect(guessKind(plan.table, [tasks, contacts], contacts.key)).toBe(tasks);
});

test.each<[string, string | null]>([
  ['2026-04-10', '2026-04-10'],
  ['2026/4/9 10:00', '2026-04-09'],
  ['10/04/2026', '2026-04-10'],
  ['10-04-26', '2026-04-10'],
  ['31/02/2027', null],
  ['46122', '2026-04-10'],
  ['10 de abril de 2026', '2026-04-10'],
  ['Apr 10, 2026', '2026-04-10'],
  ['', ''],
  ['soon', null],
])('the date %j is %j', (text, want) => {
  expect(date(text, 'dmy')).toBe(want);
});

test('the order of the day and the month comes from the file, or is a doubt', () => {
  expect(orderOf(['03/04/2026', '25/04/2026'])).toMatchObject({ order: 'dmy', sure: true });
  expect(orderOf(['03/04/2026', '04/25/2026'])).toMatchObject({ order: 'mdy', sure: true });
  expect(orderOf(['03/04/2026', '05/05/2026'])).toEqual({ order: 'dmy', sure: false, example: '03/04/2026' });
  expect(orderOf(['2026-04-03']).sure).toBe(true);
});

test.each<[string, number | null]>([
  ['2,5', 2.5],
  ['2h30', 2.5],
  ['2 h 30 min', 2.5],
  ['1:30', 1.5],
  ['90m', 1.5],
  ['7200000', 2],
  ['10 horas', 10],
  ['', 0],
  ['umas 6', null],
])('%j are %j hours', (text, want) => {
  expect(hours(text)).toBe(want);
});

test('a status means the one of the agency that is the same kind of work', () => {
  const all = {
    Doing: 's2',
    'Em andamento': 's2',
    Concluída: 's4',
    'Não concluída': 's1',
    'Aguardando cliente': 's3',
    Ideas: 's1',
  };
  for (const [name, want] of Object.entries(all)) expect(statusFor(name, tasks), name).toBe(want);
});

test('a person is certain by the e-mail or the whole name, and only a guess by the first name', () => {
  const team = [
    { value: 'm1', text: 'Ana Souza' },
    { value: 'm2', text: 'Caio Prado' },
    { value: 'm3', text: 'Caio Reis' },
  ];
  expect(personFor('ANA@x.com', team, { 'ana@x.com': 'm1' })).toEqual({ id: 'm1', sure: true });
  expect(personFor('ana souza', team, {})).toEqual({ id: 'm1', sure: true });
  expect(personFor('Ana Lima', team, {})).toEqual({ id: 'm1', sure: false });
  expect(personFor('Caio', team, {}).id).toBe('');
});

test('a channel of the file is one of the agency, or a tag, and a subtask has none', () => {
  const table = {
    headers: ['Nome', 'Canal', 'Tags', 'Parent task'],
    lines: [2, 3, 4],
    rows: [
      ['Carrossel', 'instagram: 4, Blog', 'SEO', ''],
      ['Post', 'Blog (2), Orkut, Um canal que tem um nome muito comprido', 'orkut', ''],
      ['Arte', 'Instagram', '', 'Carrossel'],
    ],
  };
  const map = guessMap(table as never, tasks);
  expect(map[1]).toBe('pieces');
  const read = drafts({ table: table as never, kind: tasks, map, order: 'dmy', zone: 'UTC', fixes: {} });
  const answers: Answers = {
    statusOf: () => 's1',
    personOf: () => '',
    intoOf: () => null,
    client: '',
    keepFinished: true,
    keepArchived: true,
    out: new Set(),
  };
  const { rows } = prepare(read, table as never, tasks, answers);
  expect(rows[0].values).toMatchObject({ pieces: ['["instagram","4"]', '["blog","1"]'], tags: ['SEO'] });
  expect(rows[1].values).toMatchObject({ pieces: ['["blog","2"]'], tags: ['orkut'] });
  expect(rows[1].notes.at(-1)?.[1]).toBe('Um canal que tem um nome muito comprido');
  expect(rows[2].values).toEqual({ title: ['Arte'], tags: ['Instagram'] });
});

test('a text of the file is never HTML', () => {
  expect(richOf('<b>a</b>\nb\n\nhttps://x.example/?a=1&b=2')).toBe(
    '<p>&lt;b&gt;a&lt;/b&gt;<br>b</p><p><a href="https://x.example/?a=1&amp;b=2">https://x.example/?a=1&amp;b=2</a></p>',
  );
});

test('the numbers of a country are checked, and get back the zeros that a spreadsheet lost', () => {
  const { formats } = numbers as unknown as { formats: Record<string, Format> };
  const clients: Kind = {
    ...contacts,
    fields: [
      field('name', 'text', ['name'], { required: true, max: 160 }),
      field('country', 'select', ['country'], { text: 'Country', options: ['BR', 'US'].map(option) }),
      field('document', 'text', ['document'], {
        by: 'country',
        formats: { BR: [formats.alphanumeric, formats.digits], '': [formats.alphanumeric, formats.digits] },
      }),
    ],
  };
  const table = {
    headers: ['Name', 'Country', 'Document'],
    lines: [2, 3, 4, 5],
    rows: [
      ['A', 'BR', '191000000116'],
      ['B', '', '52998224725'],
      ['C', 'US', '12-3'],
      ['D', 'BR', '11222333000182'],
    ],
  } as unknown as Found['table'];
  const read = drafts({
    table,
    kind: clients,
    map: ['name', 'country', 'document'],
    order: 'dmy',
    zone: 'UTC',
    fixes: {},
  });
  expect(read.map((one) => one.values.document)).toEqual([
    ['00.191.000/0001-16'],
    ['529.982.247-25'],
    ['12-3'],
    ['11222333000182'],
  ]);
  expect(read.map((one) => one.wrong.map(({ column }) => column))).toEqual([[], [], [], [2]]);
});

test('an item of a checklist whose name is not a text stays as it is in the file', () => {
  const names = (value: unknown) => itemsOf(JSON.stringify(value)).map((one) => one.text);

  expect(names({ List: [{ name: 'Brief', resolved: true }, { name: 7 }, { name: null }] })).toEqual(['Brief', '7']);
  expect(names([{ name: { text: 'Brief' } }])).toEqual(['{"text":"Brief"}']);
});

test('every amount of the file gets the currency that the person says once', () => {
  const kind: Kind = {
    ...tasks,
    fields: [
      field('name', 'text', ['name'], { required: true, max: 160 }),
      field('budget', 'money', ['budget'], { text: 'Budget', currencies: ['BRL', 'EUR'] }),
    ],
  };
  const table = { headers: ['Name', 'Budget'], lines: [2, 3], rows: [['A', '1,500.50'], ['B', 'x']] };
  const read = (picked = {}) =>
    drafts({ table: table as never, kind, map: ['name', 'budget'], order: 'dmy', zone: 'UTC', fixes: {}, picked });

  expect(read()[0].values.budget).toEqual(['1500.5 BRL']); // The main one, until somebody chooses.
  expect(read({ [CURRENCY]: 'EUR' })[0].values.budget).toEqual(['1500.5 EUR']);
  expect(read()[1].wrong).toHaveLength(1);
});
