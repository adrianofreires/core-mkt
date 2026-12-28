// @vitest-environment happy-dom
import { beforeAll, expect, test } from 'vite-plus/test';
import texts from '../../../lang/core/en.json';
import { setCatalog } from '../../../web/ui-kit/i18n';
import { addressLines, apart } from './types';

beforeAll(() => setCatalog(texts));

const agency = { locale: 'pt-BR', currency: 'BRL', timeZone: 'America/Sao_Paulo' };

test('only what differs from the agency is worth remembering', () => {
  expect(apart({ locale: '', currency: '', timeZone: '' }, agency)).toEqual([]);
  expect(apart(agency, agency)).toEqual([]);
  const [language, currency, time] = apart({ locale: 'en', currency: 'USD', timeZone: 'America/New_York' }, agency);
  expect(language).toBe('Speaks English');
  expect(currency).toBe('US Dollar');
  expect(time).toMatch(/ in New York now$/);
});

test('an address has only the lines that somebody filled', () => {
  const empty = { street: '', number: '', extra: '', district: '', city: '', region: '', postalCode: '' };
  expect(addressLines({ address: empty, country: 'US' })).toEqual([]);
  expect(
    addressLines({
      address: { ...empty, street: '100 Example Avenue', city: 'New York', region: 'NY', postalCode: '10001' },
      country: 'US',
    }),
  ).toEqual(['100 Example Avenue', 'New York, NY 10001', 'United States']);
  expect(
    addressLines({ address: { ...empty, street: 'Rua A', number: '10', district: 'Centro' }, country: '' }),
  ).toEqual(['Rua A, 10', 'Centro']);
});
