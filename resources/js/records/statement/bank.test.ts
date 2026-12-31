import { beforeAll, expect, test } from 'vite-plus/test';
import texts from '../../../../lang/core/en.json';
import { setCatalog } from '../../../../web/ui-kit/i18n';
import { orderOf } from '../import/convert';
import { csv, table } from '../import/read';
import { KNOWN, enough, guess, isOfx, movements, ofx, withoutHeader } from './bank';

beforeAll(() => setCatalog(texts as never));

const read = (text: string, currency = 'BRL') => {
  const found = withoutHeader(table(csv(text), KNOWN));
  const roles = guess(found);
  const at = roles.indexOf('date');

  return {
    roles,
    ...movements(found, roles, orderOf(found.rows.map((row) => row[at])).order, currency),
  };
};

const SGML = `OFXHEADER:100
DATA:OFXSGML

<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>BRL
<BANKACCTFROM><BANKID>001<ACCTID>12345-6<ACCTTYPE>CHECKING</BANKACCTFROM>
<BANKTRANLIST><DTSTART>20260101<DTEND>20260131
<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20260105100000[-3:BRT]<TRNAMT>1500.00<FITID>A1<NAME>PIX RECEBIDO<MEMO>PIX RECEBIDO Padaria Sol &amp; Lua
</STMTTRN>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260106<TRNAMT>-89,9<FITID>A2<MEMO>Tarifa
</STMTTRN>
<STMTTRN><TRNTYPE>OTHER<DTPOSTED>20260106<TRNAMT>1410.10<FITID>A3<MEMO>SALDO DO DIA
</STMTTRN>
</BANKTRANLIST><LEDGERBAL><BALAMT>1410.10<DTASOF>20260131</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`;

test('reads an OFX without closing tags', () => {
  expect(isOfx(SGML)).toBe(true);
  expect(ofx(SGML, 'USD')).toEqual({
    currency: 'BRL',
    source: '3456',
    balance: 141010,
    balance_on: '2026-01-31',
    balances: 1,
    unread: 0,
    lines: [
      {
        day: '2026-01-05',
        amount: 150000,
        text: 'PIX RECEBIDO Padaria Sol & Lua',
        id: 'A1',
      },
      { day: '2026-01-06', amount: -8990, text: 'Tarifa', id: 'A2' },
    ],
  });
});

test('reads an OFX that is XML, and one that writes what left without a sign', () => {
  const xml = `<?xml version="1.0"?><OFX><STMTRS><CURDEF>JPY</CURDEF><STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20260102</DTPOSTED><TRNAMT>1200</TRNAMT><FITID></FITID><NAME>Rent</NAME></STMTTRN><STMTTRN><TRNTYPE>CREDIT</TRNTYPE><DTPOSTED>20260103</DTPOSTED><TRNAMT>500</TRNAMT></STMTTRN></STMTRS></OFX>`;
  const file = ofx(xml, 'BRL');
  expect(file.lines).toEqual([
    { day: '2026-01-02', amount: -1200, text: 'Rent', id: '' },
    { day: '2026-01-03', amount: 500, text: '', id: '' },
  ]);
  expect(file.balance_on).toBe('');
});

test('refuses an OFX of a card or of two accounts', () => {
  expect(() => ofx('<OFX><CCSTMTRS></OFX>', 'BRL')).toThrow();
  expect(() => ofx('<OFX><STMTRS></STMTRS><STMTRS></STMTRS></OFX>', 'BRL')).toThrow();
});

test('reads a table with a signed amount, and the balance that adds up', () => {
  const file = read(
    'Extrato Conta Corrente\nConta ;123\n\nData Lançamento;Histórico;Descrição;Valor;Saldo\n07/01/2026;Pix enviado;Joana Lima;-1.200,00;800,50\n06/01/2026;Pix recebido;Loja Azul;2.000,50;2.000,50\n',
  );
  expect(file.roles).toEqual(['date', 'text', 'text', 'amount', 'balance']);
  expect(file.lines).toEqual([
    {
      day: '2026-01-07',
      amount: -120000,
      text: 'Pix enviado - Joana Lima',
      id: '',
    },
    {
      day: '2026-01-06',
      amount: 200050,
      text: 'Pix recebido - Loja Azul',
      id: '',
    },
  ]);
  expect(file).toMatchObject({ balance: 80050, balance_on: '2026-01-07' });
});

test('reads one column for what came in and another for what left', () => {
  const file = read('Data,Título,Entrada(R$),Saída(R$)\n02/01/2026,Cliente,"1.000,00",\n03/01/2026,Café,,"12,00"\n');
  expect(file.roles).toEqual(['date', 'text', 'in', 'out']);
  expect(file.lines.map((line) => line.amount)).toEqual([100000, -1200]);
});

test('reads a column that says which way the money went, and rows with only a balance', () => {
  const file = read(
    'Date,Description,Type,Amount\n01/15/2026,Opening balance,C,500.00\n01/15/2026,Rent,D,300.00\n01/16/2026,Sale,C,50.00\n,Total,,\n',
    'USD',
  );
  expect(file.roles).toEqual(['date', 'text', 'sign', 'amount']);
  expect(file.lines.map(({ day, amount }) => [day, amount])).toEqual([
    ['2026-01-15', -30000],
    ['2026-01-16', 5000],
  ]);
  expect(file).toMatchObject({ balances: 1, unread: 1, balance_on: '' });
});

test('reads a table without a header', () => {
  const file = read('05/01/2026;PIX TRANSF ANA;-100,00\n06/01/2026;TED RECEBIDA;250,00\n');
  expect(file.lines).toHaveLength(2);
  expect(file.lines[0]).toEqual({
    day: '2026-01-05',
    amount: -10000,
    text: 'PIX TRANSF ANA',
    id: '',
  });
});

test('knows a thousand from a decimal by the whole file', () => {
  const amounts = (values: string[], currency = 'BRL') =>
    read(`Data;Descrição;Valor\n${values.map((value) => `05/01/2026;x;${value}`).join('\n')}`, currency).lines.map(
      (line) => line.amount,
    );
  expect(amounts(['1.234', '10,50'])).toEqual([123400, 1050]);
  expect(amounts(['1.234', '7'])).toEqual([123400, 700]);
  expect(amounts(['1.234'], 'KWD')).toEqual([1234]);
  expect(amounts(['R$ 1.234,56 D', '(20,00)', '30,00-', '- R$ 5,00', '+4,00'])).toEqual([
    -123456, -2000, -3000, -500, 400,
  ]);
});

test('does not take a word such as saldo inside a name for a balance', () => {
  const file = read('Data;Descrição;Valor\n05/01/2026;Saldo de estoque Ltda;10,00\n05/01/2026;SALDO ANTERIOR;99,00\n');
  expect(file.lines.map((line) => line.text)).toEqual(['Saldo de estoque Ltda']);
});

test('says when the columns are not enough', () => {
  expect(enough(guess(table(csv('Nome;Cidade\nAna;Recife\n'), KNOWN)))).toBe(false);
});
