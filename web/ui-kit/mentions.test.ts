import { expect, test } from 'vite-plus/test';
import { calling, choicesFor } from './mentions';

test('an @ calls someone at the start of a word only', () => {
  expect(calling('@')).toBe('');
  expect(calling('Oi @an')).toBe('an');
  expect(calling('(@Ana Li')).toBe('Ana Li');
  expect(calling('Fala com @João D')).toBe('João D');
  expect(calling('ana@example')).toBeNull();
  expect(calling('Oi @ana, tudo')).toBeNull();
  expect(calling('Oi')).toBeNull();
});

const circle = {
  sees: [
    { id: 'ana', name: 'Ana Lima' },
    { id: 'joao', name: 'João Dias' },
  ],
  hidden: [{ id: 'davi', name: 'Davi Reis' }],
  all: ['ana', 'joao'],
};
const found = (typed: string, me = 'ana', from = circle) => choicesFor(typed, from, me, 'Todos').map(({ id }) => id);

test('the list has who sees the record, without who writes', () => {
  expect(found('')).toEqual(['all', 'joao']);
  expect(found('joao')).toEqual(['joao']);
  expect(found('dias')).toEqual(['joao']);
  expect(found('João d')).toEqual(['joao']);
  expect(found('tod')).toEqual(['all']);
  expect(found('x')).toEqual([]);
});

test('who does not see it shows only when someone looks for them, and is not a choice', () => {
  expect(found('da')).toEqual(['davi']);
  expect(choicesFor('da', circle, 'ana', 'Todos')[0].hidden).toBe(true);
});

test('nobody calls everyone when that is only who writes', () => {
  expect(found('', 'ana', { ...circle, all: ['ana'] })).toEqual(['joao']);
});
