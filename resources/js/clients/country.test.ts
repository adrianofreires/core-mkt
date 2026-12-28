import { expect, test } from 'vite-plus/test';
import { fill, others, placeOf, type Details, type Finding } from './country';

const NOTHING: Details = {
  name: '',
  legalName: '',
  email: '',
  phone: '',
  postalCode: '',
  street: '',
  number: '',
  extra: '',
  district: '',
  city: '',
  region: '',
};
const found: Finding = {
  ...NOTHING,
  name: 'Padaria Aurora',
  legalName: 'PADARIA AURORA LTDA',
  email: 'office@example.com',
  phone: '(41) 3000-0099',
  postalCode: '80000-000',
  street: 'Rua das Flores',
  number: '80',
  city: 'Curitiba',
  region: 'PR',
  status: '',
  warning: '',
  day: '',
};

test('an answer fills only what is empty, and never an e-mail or a phone', () => {
  const part = fill(found, { ...NOTHING, name: 'Aurora' });
  expect(part).toEqual({
    legalName: 'PADARIA AURORA LTDA',
    postalCode: '80000-000',
    street: 'Rua das Flores',
    number: '80',
    city: 'Curitiba',
    region: 'PR',
  });
  expect(others(found, { ...NOTHING, name: 'Aurora', ...part })).toEqual(['name', 'email', 'phone']);
});

test('an address goes whole or not at all', () => {
  expect(fill(found, { ...NOTHING, city: 'Maringá' })).toEqual({
    name: 'Padaria Aurora',
    legalName: 'PADARIA AURORA LTDA',
  });
});

test('the postal code of a whole city leaves the street to the person', () => {
  expect(placeOf(found)).toEqual({ city: 'Curitiba', region: 'PR', street: 'Rua das Flores', district: '' });
  expect(placeOf({ ...found, street: '' })).toEqual({ city: 'Curitiba', region: 'PR' });
});
