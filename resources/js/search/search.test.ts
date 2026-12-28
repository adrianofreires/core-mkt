import { expect, test } from 'vite-plus/test';
import { fits, listWith, marked, searchable, wordsOf, type Found } from './search';

const shown = (text: string, search: string) =>
  marked(text, wordsOf(search))
    .map((part) => (part.on ? `[${part.text}]` : part.text))
    .join('');

test('the parts that match keep their accents', () => {
  expect(shown('Lançamento da coleção', 'colecao LANC')).toBe('[Lanç]amento da [coleção]');
  expect(shown('Site: fotos', 'video')).toBe('Site: fotos');
  expect(shown('PRJ-2026-0001', '2026-0001')).toBe('PRJ-[2026-0001]');
  expect(shown('Site', '')).toBe('Site');
});

test('a letter that is written with several, or that has none in the plain text', () => {
  expect(shown('Cafe\u0301 novo', 'cafe')).toBe('[Café] novo');
  expect(shown('🚀 Lançar', 'lancar')).toBe('🚀 [Lançar]');
  expect(shown('Agência  nova', 'nova')).toBe('Agência  [nova]');
});

test('a page has every word, in any order', () => {
  expect(fits('Configurações', wordsOf('acoes config'))).toBe(true);
  expect(fits('Configurações', wordsOf('config tarefas'))).toBe(false);
  expect(fits('Tarefas', wordsOf('  '))).toBe(true);
});

test('one letter is not enough', () => {
  expect([' a ', 'ab', 'é', '🚀', ''].map(searchable)).toEqual([false, true, false, false, false]);
});

test('the list opens with the same text, in every status', () => {
  const found: Found = { key: 'projects.task', title: '', path: '/app/projects-tasks', icon: 'folder', hits: [], total: 9, tab: 'all' };
  expect(listWith(found, ' a&b c ')).toBe('/app/projects-tasks?tab=all&search=a%26b+c&status=');
  expect(listWith({ ...found, tab: undefined }, 'ab')).toBe('/app/projects-tasks?search=ab&status=');
});
