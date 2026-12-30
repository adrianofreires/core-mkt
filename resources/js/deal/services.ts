import type { Bill, Service } from '../../../web/ui-kit';
import { currencyPlaces } from '../../../web/ui-kit';
import { plain, type Table } from '../records/import/read';
import { decimalOf } from '../records/numbers';

// Reads a spreadsheet of services, such as the items of Perfex: name, texts, price. The browser reads the file, the
// person sees what it found, and the server checks every line again.

export type Column = 'name' | 'includes' | 'excludes' | 'term' | 'needs' | 'price' | 'bill';
export const COLUMNS: Column[] = ['name', 'includes', 'excludes', 'term', 'needs', 'price', 'bill'];

const WORDS: Record<Column, string[]> = {
  name: ['name', 'nome', 'service', 'servico', 'item', 'product', 'produto', 'title', 'titulo'],
  includes: [
    'long description',
    'long_description',
    'descricao longa',
    'descricao detalhada',
    'includes',
    'included',
    'what is included',
    'o que esta incluido',
    'incluido',
    'inclui',
    'details',
    'detalhes',
  ],
  excludes: [
    'excludes',
    'what is not included',
    'not included',
    'o que nao esta incluido',
    'nao incluido',
    'nao inclui',
  ],
  term: ['deadline', 'term', 'delivery time', 'prazo', 'prazo de entrega'],
  needs: ['needs', 'what the client has to provide', 'o que o cliente precisa fornecer', 'o cliente fornece'],
  price: ['price', 'rate', 'preco', 'valor', 'amount', 'unit price', 'preco unitario', 'valor unitario', 'taxa'],
  bill: ['charged', 'billing', 'how it is charged', 'cobranca', 'como cobra', 'recorrencia', 'recurring'],
};
/** The name of a service in Perfex, and what it includes in a file that has a name too. */
const EITHER = ['description', 'descricao'];

export const knownColumns = () => new Set([...Object.values(WORDS).flat(), ...EITHER]);

/** Which column of the file has each thing, or -1. */
export function guess({ headers }: Table): Record<Column, number> {
  const names = headers.map(plain);
  const at = (words: string[]) => {
    const word = words.find((one) => names.includes(one));

    return word === undefined ? -1 : names.indexOf(word);
  };
  const map = Object.fromEntries(COLUMNS.map((column) => [column, at(WORDS[column])])) as Record<Column, number>;
  const about = at(EITHER);
  if (map.name < 0) map.name = about;
  else if (map.includes < 0) map.includes = about;

  return map;
}

function billOf(text: string): Bill | null {
  const word = plain(text);
  if (/^(month|mes\b|mensal|monthly|every month|todo mes|recorrente|recurring|sim|yes|1$)/.test(word)) return 'month';
  if (/^(once|uma vez|unic[oa]|avuls|one[- ]?(time|off)|nao|no$|0$)/.test(word)) return 'once';

  return null;
}

export interface Line {
  /** Its line in the file. */
  line: number;
  service: Service;
  /** Its price could not be read, so it enters without one. */
  unpriced: boolean;
}

/** The services of a file. A line without a name stays out, and so does the second one with the same name. */
export function linesOf(table: Table, map: Record<Column, number>, currency: string, usual: Bill, locale?: string) {
  const places = currencyPlaces(currency);
  const seen = new Set<string>();
  const out: number[] = [];
  const lines: Line[] = [];
  table.rows.forEach((row, at) => {
    const cell = (column: Column, max = 2000) => (row[map[column]] ?? '').trim().slice(0, max);
    const name = cell('name', 160).replace(/\s+/g, ' ');
    if (!name || seen.has(plain(name))) {
      out.push(table.lines[at]);
      return;
    }
    seen.add(plain(name));
    const text = cell('price');
    const number = text ? decimalOf(text, { exact: table.exact, ...(locale && { locale }) }) : '0';
    const [whole, part = ''] = (number ?? '').split('.');
    const price = Number(whole + part.slice(0, places).padEnd(places, '0'));
    // More decimal places than the currency has would become another price.
    const wrong = number === null || number.startsWith('-') || part.length > places || price > 1e12;
    lines.push({
      line: table.lines[at],
      unpriced: wrong,
      service: {
        id: '',
        name,
        includes: cell('includes'),
        excludes: cell('excludes'),
        term: cell('term', 160),
        needs: cell('needs'),
        money: 'agency',
        bill: billOf(cell('bill')) ?? usual,
        prices: wrong || !price ? [] : [{ amount: price, currency }],
        percent: 0,
        base: '',
        template: '',
      },
    });
  });

  return { lines, out };
}
