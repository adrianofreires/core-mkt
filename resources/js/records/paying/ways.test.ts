import { describe, expect, it } from 'vite-plus/test';
import { readWays, writeWays, type PayOffer } from './ways';

const taker = (id: string) => ({ id, name: id, place: '', placeName: '', new: false });
const offers: PayOffer[] = [
  { way: 'pix', name: 'Pix', default: 'a', options: [taker('a')] },
  { way: 'boleto', name: 'Boleto', default: '', options: [taker('a')] },
  { way: 'card', name: 'Card', default: 's', options: [taker('a'), taker('s')] },
];

describe('the ways to pay one record', () => {
  it('follows the settings until somebody chooses', () => {
    expect(readWays('', offers)).toEqual({ pix: 'a', card: 's' });
    expect(writeWays({ pix: 'a', card: 's' }, offers)).toBe('');
  });
  it('keeps only what is not the same as the settings', () => {
    expect(writeWays({ pix: 'a' }, offers)).toBe('pix');
    expect(writeWays({ pix: 'a', card: 'a' }, offers)).toBe('pix,card:a');
    expect(writeWays({ pix: 'a', boleto: 'a', card: 's' }, offers)).toBe('pix,boleto:a,card');
    expect(writeWays({}, offers)).toBe('none');
  });
  it('reads what it wrote', () => {
    for (const text of ['', 'none', 'pix', 'pix,card:a', 'boleto:a'])
      expect(writeWays(readWays(text, offers), offers)).toBe(text);
  });
  it('leaves a service that is gone', () => {
    expect(readWays('card:gone,gold', offers)).toEqual({ card: 's' });
  });
});
