import { describe, expect, it } from 'vite-plus/test';
import { amountIn } from '../money/money';
import { csv, table } from '../records/import/read';
import { guess, knownColumns, linesOf } from './services';

const read = (text: string) => table(csv(text), knownColumns());

describe('a file of services', () => {
  it('reads the items of Perfex, whose name is the description', () => {
    const file = read(
      'Description,Long Description,Rate,Tax,Unit,Group Name\nSocial media,"12 posts\nand a report",3200.00,,month,Marketing\nLogo,,1500.5,,,Design\n',
    );
    const { lines, out } = linesOf(file, guess(file), 'BRL', 'once', 'pt-BR');
    expect(out).toEqual([]);
    expect(lines.map(({ service }) => [service.name, service.includes, amountIn(service.prices, 'BRL'), service.bill])).toEqual([
      ['Social media', '12 posts\nand a report', 320000, 'once'],
      ['Logo', '', 150050, 'once'],
    ]);
  });

  it('reads one in Portuguese, with a name and a description', () => {
    const file = read('Nome;Descrição;Valor;Cobrança;Prazo\nSEO;Ajustes no site;"R$ 2.100,00";Mensal;30 dias\n');
    const { lines } = linesOf(file, guess(file), 'BRL', 'once', 'pt-BR');
    expect(lines[0].service).toMatchObject({
      name: 'SEO',
      includes: 'Ajustes no site',
      prices: [{ amount: 210000, currency: 'BRL' }],
      bill: 'month',
      term: '30 dias',
    });
  });

  it('leaves out a line without a name and a repeated one, and says which', () => {
    const file = read('Nome;Valor\nSEO;1\n;5\nseo;2\nLogo;abc\nSite;1,999\n');
    const { lines, out } = linesOf(file, guess(file), 'BRL', 'month', 'pt-BR');
    expect(out).toEqual([3, 4]);
    expect(lines.map(({ service, unpriced }) => [service.name, amountIn(service.prices, 'BRL'), unpriced])).toEqual([
      ['SEO', 100, false],
      ['Logo', 0, true],
      ['Site', 0, true],
    ]);
  });
});
