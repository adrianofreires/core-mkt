import { currencyPlaces } from '../../../../web/ui-kit';
import { date, type Order } from '../import/convert';
import { Unreadable, plain, unescape, type Table } from '../import/read';

// Finds the movements of an account in the file of a bank: OFX, which says what each thing is, or a table, whose columns have
// other names in each bank. It runs in the browser, and only the movements leave it.

export interface Movement {
  day: string;
  /** In minor units, and negative when the money left. */
  amount: number;
  text: string;
  id: string;
}

export interface BankFile {
  /** Empty when the file does not say them. Source is the end of the number of the account. */
  currency: string;
  source: string;
  balance: number;
  balance_on: string;
  lines: Movement[];
  /** The rows that are no movement: the money that the account had, and those without a date or an amount. */
  balances: number;
  unread: number;
}

/** Whether a file of text is OFX, of any version. */
export const isOfx = (text: string) => /<OFX>/i.test(text);

// Some banks list the balance of each day among the movements.
const BALANCE_ROW =
  /^(s a l d o|(saldo|balance|opening balance|closing balance|starting balance|ending balance)( (anterior|inicial|final|atual|total|parcial|disponivel|bloqueado|forward|brought forward|carried forward|(do|em|no) (dia|conta|periodo)|em \d).*)?$)/;
const isBalance = (text: string) => BALANCE_ROW.test(plain(text));

const joined = (texts: string[]) =>
  texts
    .map((text) => text.replace(/\s+/g, ' ').trim())
    .filter(
      (text, at, all) =>
        text && !all.some((other, i) => i !== at && other.includes(text) && (other !== text || i < at)),
    )
    .join(' - ');

const minor = (value: number, currency: string) => {
  const amount = Math.round(value * 10 ** currencyPlaces(currency));

  return Object.is(amount, -0) ? 0 : amount;
};

/** An amount of OFX, whose last mark is the decimal one, in any language. */
function plainAmount(text: string): number | null {
  const clean = text.replace(/[^\d.,+-]/g, '');
  const at = Math.max(clean.lastIndexOf(','), clean.lastIndexOf('.'));
  const whole = (at < 0 ? clean : clean.slice(0, at)).replace(/[.,]/g, '');
  const value = Number(at < 0 ? whole : `${whole}.${clean.slice(at + 1)}`);

  return clean && !Number.isNaN(value) ? value : null;
}

/** Reads OFX. "usual" is the currency of the account, for a file that does not say one. */
export function ofx(text: string, usual: string): BankFile {
  const all = (from: string, name: string) =>
    [...from.matchAll(new RegExp(`<${name}>([^<\\r\\n]*)`, 'gi'))].map((one) => unescape(one[1]).trim());
  const one = (from: string, name: string) => all(from, name)[0] ?? '';
  const day = (value: string) => date(value.replace(/^(\d{4})(\d\d)(\d\d).*/, '$1-$2-$3'), 'dmy') ?? '';

  if (/<CCSTMTRS>/i.test(text) && !/<STMTRS>/i.test(text)) throw new Unreadable('core.statement.is_card');
  const accounts = [...new Set(all(text, 'ACCTID'))].filter(Boolean);
  const statements = text.match(/<STMTRS>/gi)?.length ?? 0;
  // A transfer names the other account inside the movement.
  if (statements > 1 || /<CCSTMTRS>/i.test(text)) throw new Unreadable('core.statement.many_accounts');

  const found = one(text, 'CURDEF').toUpperCase();
  const currency = /^[A-Z]{3}$/.test(found) ? found : '';
  const file: BankFile = {
    currency,
    source: (accounts[0] ?? '').replace(/[^\da-z]/gi, '').slice(-4),
    balance: 0,
    balance_on: '',
    lines: [],
    balances: 0,
    unread: 0,
  };
  const debits: boolean[] = [];
  for (const block of text.split(/<STMTTRN>/i).slice(1)) {
    const inside = block.split(/<\/STMTTRN>|<\/BANKTRANLIST>/i)[0];
    const amount = plainAmount(one(inside, 'TRNAMT'));
    const line = {
      day: day(one(inside, 'DTPOSTED')),
      amount: minor(amount ?? 0, currency || usual),
      text: joined([one(inside, 'NAME'), one(inside, 'MEMO')]),
      id: one(inside, 'FITID'),
    };
    if (isBalance(line.text)) file.balances++;
    else if (amount === null || !line.day) file.unread++;
    else if (line.amount) {
      file.lines.push(line);
      debits.push(/^DEBIT$/i.test(one(inside, 'TRNTYPE')));
    }
  }
  // A few banks write what left without its sign, and only the kind of the movement tells.
  if (file.lines.every((line) => line.amount > 0))
    file.lines.forEach((line, at) => (line.amount *= debits[at] ? -1 : 1));

  const [, balance = ''] = text.split(/<LEDGERBAL>/i);
  const amount = plainAmount(one(balance, 'BALAMT'));
  const on = day(one(balance, 'DTASOF'));
  if (amount !== null && on)
    Object.assign(file, {
      balance: minor(amount, currency || usual),
      balance_on: on,
    });

  return file;
}

/** What a column of a table is. An empty role stays out. */
export type Role = '' | 'date' | 'text' | 'amount' | 'in' | 'out' | 'sign' | 'balance' | 'id';
export const ROLES: Role[] = ['', 'date', 'text', 'amount', 'in', 'out', 'sign', 'balance', 'id'];

// How banks call each column, in the plain form and without what is between parentheses.
const NAMES: Record<Exclude<Role, ''>, RegExp> = {
  date: /^(data|dt|date|fecha|dia)\b(?!.*(balancete|valor|value))|^(posting|transaction|booking|posted) date$/,
  balance: /^(saldo|balance|running balance)\b/,
  id: /^(id|identificador|identifier|fitid|codigo da (transacao|operacao)|id da (transacao|operacao)|(transaction|reference) (id|number))$/,
  in: /^(credito|creditos|entrada|entradas|credit|credits|deposit|deposits|money in|paid in|abono|valor (do )?credito)$/,
  out: /^(debito|debitos|saida|saidas|debit|debits|withdrawal|withdrawals|money out|paid out|cargo|valor (do )?debito)$/,
  sign: /^(d ?\/ ?c|c ?\/ ?d|tipo|natureza|sinal|type|tipo (de |da |do )?(lancamento|transacao|movimento|operacao)|debito ?\/ ?credito|inf\.?)$/,
  amount: /^(valor|valores|amount|value|quantia|importe|montante|total)\b/,
  text: /^(historico|descricao|lancamento|lancamentos|detalhe|detalhes|description|details|memo|name|payee|titulo|title|complemento|favorecido|beneficiario|estabelecimento|movimentacao|movimento|operacao|transacao|concepto|narrative|razao social)\b/,
};
export const KNOWN = new Set([
  'data',
  'date',
  'fecha',
  'dt',
  'data lancamento',
  'data do lancamento',
  'data movimento',
  'data mov.',
  'data da transacao',
  'historico',
  'descricao',
  'lancamento',
  'lancamentos',
  'detalhes',
  'description',
  'details',
  'titulo',
  'title',
  'complemento',
  'valor',
  'valor (r$)',
  'amount',
  'saldo',
  'saldo (r$)',
  'balance',
  'credito',
  'credito (r$)',
  'debito',
  'debito (r$)',
  'credit',
  'debit',
  'entrada',
  'entradas',
  'saida',
  'saidas',
  'tipo',
  'tipo lancamento',
  'type',
  'identificador',
  'favorecido',
]);

const LEFT = /^(d|deb|debito|debit|saida|saque|pagamento|out|withdrawal|payment|-)$/;
const CAME = /^(c|cred|credito|credit|entrada|deposito|recebimento|in|deposit|\+)$/;
const reads = (text: string) => !!date(text, 'dmy') || !!date(text, 'mdy');
const isDate = (text: string) => reads(text) && !/^\d+([.,]\d+)?$/.test(text.trim());
const AMOUNT = /^[-+(]?\s*(\p{Sc}|[A-Z]{1,3}\p{Sc}?)?\s*[-+]?\s*\d[\d.,\s'\u00a0\u202f]*\)?\s*[-+]?\s*([dc])?$/iu;
const isAmount = (text: string) => AMOUNT.test(text.trim());

/** What each column seems to be, by its name, and then by what it has. */
export function guess({ headers, rows }: Table): Role[] {
  const names = headers.map((name) => plain(name.replace(/\(.*?\)|r\$/gi, '')));
  const values = (at: number) => rows.map((row) => row[at]).filter(Boolean);
  const most = (at: number, fits: (text: string) => boolean) => {
    const own = values(at);

    return own.length > 0 && own.filter(fits).length > own.length / 2;
  };
  const roles: Role[] = headers.map(() => '');
  for (const role of Object.keys(NAMES) as Exclude<Role, ''>[])
    names.forEach((name, at) => {
      if (roles[at] || !NAMES[role].test(name) || (role !== 'text' && roles.includes(role))) return;
      if (role === 'sign' && !most(at, (text) => LEFT.test(plain(text)) || CAME.test(plain(text)))) return;
      if (role === 'date' && !most(at, reads)) return;
      roles[at] = role;
    });
  const free = () => headers.map((_, at) => at).filter((at) => !roles[at]);
  if (!roles.includes('date')) {
    const at = free().find((one) => most(one, isDate));
    if (at !== undefined) roles[at] = 'date';
  }
  if (!roles.some((role) => ['amount', 'in', 'out'].includes(role))) {
    const at = free().find((one) => most(one, (text) => isAmount(text) && !isDate(text)));
    if (at !== undefined) roles[at] = 'amount';
  }
  if (!roles.includes('text')) {
    const length = (at: number) => values(at).reduce((sum, text) => sum + (isAmount(text) ? 0 : text.length), 0);
    const [at] = free().sort((a, b) => length(b) - length(a));
    if (at !== undefined && length(at)) roles[at] = 'text';
  }

  return roles;
}

/** Whether the columns are enough to find the movements. */
export const enough = (roles: Role[]) =>
  roles.includes('date') && roles.some((role) => role === 'amount' || role === 'in' || role === 'out');

/** A table without a header has its first movement there. */
export function withoutHeader(table: Table): Table {
  if (!table.headers.some(isDate) || !table.headers.some((name) => isAmount(name) && !isDate(name))) return table;

  return {
    ...table,
    rows: [table.headers, ...table.rows],
    lines: [0, ...table.lines],
    headers: table.headers.map(() => ''),
  };
}

/** Which mark is the decimal one in every amount of a file, or none when nothing tells. */
function decimalOf(texts: string[], places: number): string {
  for (const text of texts) {
    const comma = text.lastIndexOf(',');
    const point = text.lastIndexOf('.');
    if (comma >= 0 && point >= 0) return comma > point ? ',' : '.';
    const at = Math.max(comma, point);
    if (at < 0) continue;
    const mark = text[at];
    const tail = /^\d*/.exec(text.slice(at + 1))![0].length;
    if (text.indexOf(mark) === at && tail !== 3) return mark;
    if (text.indexOf(mark) !== at) return mark === ',' ? '.' : ',';
  }

  // 1.234 alone is a thousand, except for a currency with three places.
  return places === 3 ? '.' : '';
}

function amountOf(text: string, decimal: string, exact: boolean): number | null {
  const value = text.trim();
  if (!value) return null;
  if (exact && /^-?\d+(\.\d+)?(e-?\d+)?$/i.test(value)) return Number(value);
  if (!isAmount(value)) return null;
  const digits = [...value].filter((c) => /\d/.test(c) || c === decimal).join('');
  const number = Number(decimal === ',' ? digits.replace(',', '.') : digits);
  if (Number.isNaN(number)) return null;

  return /-|\(|d$/i.test(value) ? -number : number;
}

/** The movements of a table, with what the person said about its columns. */
export function movements(table: Table, roles: Role[], order: Order, currency: string): BankFile {
  const at = (role: Role) => roles.indexOf(role);
  const texts = roles.flatMap((role, column) => (role === 'text' ? [column] : []));
  const money = roles.flatMap((role, column) => (['amount', 'in', 'out', 'balance'].includes(role) ? [column] : []));
  const decimal = decimalOf(
    table.rows.flatMap((row) => money.map((column) => row[column]).filter(Boolean)),
    currencyPlaces(currency),
  );
  const amount = (row: string[], role: Role) => (at(role) < 0 ? null : amountOf(row[at(role)], decimal, !!table.exact));
  const file: BankFile = {
    currency: '',
    source: '',
    balance: 0,
    balance_on: '',
    lines: [],
    balances: 0,
    unread: 0,
  };
  const said: { day: string; balance: number; amount: number }[] = [];
  for (const row of table.rows) {
    const day = date(row[at('date')], order) || '';
    const text = joined(texts.map((column) => row[column]));
    let value = amount(row, 'amount');
    if (value === null) {
      const came = amount(row, 'in');
      const left = amount(row, 'out');
      value = came === null && left === null ? null : Math.abs(came ?? 0) - Math.abs(left ?? 0);
    } else if (at('sign') >= 0) {
      const sign = plain(row[at('sign')]);
      if (LEFT.test(sign)) value = -Math.abs(value);
      else if (CAME.test(sign)) value = Math.abs(value);
    }
    const had = amount(row, 'balance');
    const none = isBalance(text) || (value === null && had !== null);
    // The balance of a day may be in the column of the amounts.
    const balance = had ?? (none ? value : null);
    if (day && balance !== null)
      said.push({
        day,
        balance: minor(balance, currency),
        amount: none ? 0 : minor(value ?? 0, currency),
      });
    if (none) file.balances++;
    else if (!day || value === null) file.unread++;
    else if (minor(value, currency))
      file.lines.push({
        day,
        amount: minor(value, currency),
        text,
        id: at('id') < 0 ? '' : row[at('id')],
      });
  }

  return { ...file, ...lastBalance(said) };
}

/** The balance at the end of the last day, only when the ones before it add up. Banks start with the first day or with the last. */
function lastBalance(said: { day: string; balance: number; amount: number }[]): {
  balance: number;
  balance_on: string;
} {
  const adds = (rows: typeof said) =>
    rows.length > 1 && rows.every((row, at) => !at || rows[at - 1].balance + row.amount === row.balance);
  const rows = adds(said) ? said : adds(said.toReversed()) ? said.toReversed() : [];
  const last = rows.at(-1);

  return last && rows.every((row) => row.day <= last.day)
    ? { balance: last.balance, balance_on: last.day }
    : { balance: 0, balance_on: '' };
}
