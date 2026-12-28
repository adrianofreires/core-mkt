import { expect, test, vi } from 'vite-plus/test';
import texts from '../../../lang/core/en.json';
import { setCatalog } from '../../../web/ui-kit/i18n';
import { asKind, defaultInput, kindGroups, kindName, withoutOption, type CustomField } from './custom';

const field: CustomField = {
  id: 'f',
  key: 'core.client',
  name: 'Segment',
  kind: 'choice',
  options: [
    { id: 'a', name: 'Fashion' },
    { id: 'b', name: 'Food' },
    { id: 'c', name: 'Old', off: true },
  ],
  target: '',
  currency: '',
  help: '',
  default: ['a'],
  width: 6,
  required: false,
  restricted: false,
  inList: true,
  off: false,
  used: 2,
  uses: { a: 2 },
};

test('an option that some record has goes out of use, and another one goes away', () => {
  expect(withoutOption(field, 'a').options[0]).toEqual({ id: 'a', name: 'Fashion', off: true });
  expect(withoutOption(field, 'a').default).toEqual([]);
  expect(withoutOption(field, 'b').options.map((one) => one.id)).toEqual(['a', 'c']);
  expect(withoutOption(field, 'b').default).toEqual(['a']);
});

test('another kind leaves out what does not go with it', () => {
  expect(asKind(field, 'rich', 'core.client')).toMatchObject({ target: '', default: [], width: 12, inList: false });
  expect(asKind(field, 'record', 'core.client')).toMatchObject({ target: 'core.client', width: 6, inList: true });
});

test('the default value offers only the options in use', () => {
  const samples = {
    choice: { name: 'default', kind: 'select' as const, label: '', value: [], options: [{ value: '' }] },
  };
  expect(defaultInput(field, samples, 'Default', '')?.options?.map((one) => one.value)).toEqual(['', 'a', 'b']);
  expect(defaultInput({ ...field, kind: 'record' }, samples, 'Default', '')).toBeUndefined();
});

test('a country brings kinds of field, and a field keeps its own while the country is off', () => {
  vi.stubGlobal('document', { documentElement: { lang: 'en' } });
  setCatalog({ ...texts, 'land.module.name': 'Land', 'land.format.vat': 'VAT' });
  const locals = [{ kind: 'land.vat', group: 'land.module.name' }] as const;
  expect(kindName('land.vat')).toBe('VAT');
  expect(kindGroups([...locals], 'text').at(-1)).toEqual({ name: 'Land', kinds: ['land.vat'] });
  expect(kindGroups([], 'land.vat').at(-1)).toEqual({ name: 'Land', kinds: ['land.vat'] });
  expect(kindGroups([], 'text')).toHaveLength(5);
});
