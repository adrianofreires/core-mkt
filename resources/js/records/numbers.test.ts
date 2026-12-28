import { describe, expect, it } from 'vite-plus/test';
import { decimalOf, decimalText } from './numbers';

describe('decimalOf', () => {
  const pt = (text: string) => decimalOf(text, { locale: 'pt-BR' });
  const en = (text: string) => decimalOf(text, { locale: 'en' });

  it('reads what people write in each language', () => {
    expect(['2.000', '1.500,50', '1500,5', '1.5', '-3', 'R$ 2.500,00', '0,50', '1.234.567', '007'].map(pt)).toEqual([
      '2000',
      '1500.5',
      '1500.5',
      '1.5',
      '-3',
      '2500',
      '0.5',
      '1234567',
      '7',
    ]);
    expect(['2,000', '1,500.50', '1.500', '1,5', 'USD 10', '12%'].map(en)).toEqual([
      '2000',
      '1500.5',
      '1.5',
      '1.5',
      '10',
      '12',
    ]);
  });

  it('keeps the point of a program', () => {
    expect(decimalOf('2.345', { exact: true, locale: 'pt-BR' })).toBe('2.345');
    expect(decimalOf('2.345', { locale: 'pt-BR' })).toBe('2345');
  });

  it('refuses what is not a number', () => {
    expect(['', 'abc', '1.2.3', '1,,2', '--1', '12 meses', '10/03/2027'].map(pt)).toEqual(Array(7).fill(null));
  });

  it('keeps every digit', () => {
    expect(pt('123.456.789.012.345,6789')).toBe('123456789012345.6789');
    expect(decimalText('123456789012345.6789', true, 'pt-BR')).toBe('123.456.789.012.345,6789');
    expect(decimalText('1500.5', false, 'pt-BR')).toBe('1500,5');
  });
});
