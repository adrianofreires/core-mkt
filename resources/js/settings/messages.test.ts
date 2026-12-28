import { expect, test } from 'vite-plus/test';
import en from '../../../lang/core/en.json';
import ptBR from '../../../lang/core/pt-BR.json';
import cases from '../../../web/ui-kit/testdata/messages.json';
import { filled, paragraphs, refusalOf } from './messages';

const FIELDS: Record<string, string[]> = { assigned: ['name', 'summary', 'agency'], reset: ['name', 'agency'] };

test.each(cases)('$why', ({ template, locale, text, refused }) => {
  const texts: Record<string, string> = locale === 'en' ? en : ptBR;
  const words = FIELDS[template].map((field) => texts[`core.messages.field_${field}`]);
  expect(refusalOf(text, words, 2000)?.key ?? '').toBe(refused);
});

test('a text has a limit, counted in what people call a character', () => {
  expect(refusalOf('🙂'.repeat(150), [], 150)).toBeUndefined();
  expect(refusalOf('a'.repeat(151), [], 150)).toEqual({ key: 'core.messages.long', values: { max: 150 } });
});

test('the preview fills the fields once', () => {
  const fields = [
    { name: 'name', word: 'nome', example: '{agência}' },
    { name: 'agency', word: 'agência', example: 'Exemplo' },
  ];
  expect(filled('{nome} em {agência}, {outro}', fields)).toBe('{agência} em Exemplo, {outro}');
  expect(paragraphs('Um\ndois\n \n\n\nTrês\n')).toEqual(['Um\ndois', 'Três']);
});
