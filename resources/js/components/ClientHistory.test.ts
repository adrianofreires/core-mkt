// @vitest-environment happy-dom
import { beforeAll, expect, test } from 'vite-plus/test';
import texts from '../../../lang/core/en.json';
import { setCatalog } from '../../../web/ui-kit/i18n';
import { moment, sentence, valueText, type Past } from './ClientHistory';

beforeAll(() => setCatalog(texts));

const past = (deed: Past['deed'], names?: string[]): Past => ({ id: '1', at: '', person: 'Ana', deed, names });

test('today and yesterday are those of the person, not of UTC', () => {
  const now = new Date('2030-01-08T02:00:00Z'); // Still the 7th in São Paulo.
  expect(moment('2030-01-07T04:00:00Z', 'America/Sao_Paulo', now)).toMatch(/^Today, 1:00/);
  expect(moment('2030-01-07T02:00:00Z', 'America/Sao_Paulo', now)).toMatch(/^Yesterday, 11:00/);
  expect(moment('2030-01-06T02:00:00Z', 'America/Sao_Paulo', now)).toContain('Jan 5, 2030');
});

test('a contact who left has no name in the sentence', () => {
  expect(sentence(past('contact_created', ['Zoé']))).toBe('created the contact \u0000');
  expect(sentence(past('contact_created'))).toBe('created a contact who is no longer here');
});

test('a new main contact and a photo say of whom they are', () => {
  expect(sentence(past('main_changed', ['Zoé']))).toContain('\u0000');
  expect(sentence(past('main_changed'))).not.toContain('\u0000');
  expect(sentence(past('photo_changed', ['Zoé']))).toContain('\u0000');
  expect(sentence(past('created'))).toBe('created this client');
});

test('codes become words', () => {
  expect(valueText('country', ['BR'])).toBe('Brazil');
  expect(valueText('kind', ['person'])).toBe('Person');
  expect(valueText('tags', ['Food', 'Retail'])).toBe('Food, Retail');
});
