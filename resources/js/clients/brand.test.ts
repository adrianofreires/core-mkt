import { describe, expect, it } from 'vite-plus/test';
import type { Stored } from '../files/files';
import {
  channelsOf,
  hexOf,
  hexes,
  isEmpty,
  keptLogos,
  mainColors,
  pictureOf,
  readsOn,
  variablesOf,
  type Logo,
  type Sections,
} from './brand';

const color = (code: string) => `#${code}`;
const file = (id: string, name: string, more: Partial<Stored> = {}): Stored => ({
  id,
  name,
  kind: 'image',
  size: 10,
  by: '',
  at: '',
  state: 'ready',
  shows: false,
  keeps: false,
  ...more,
});

describe('the colors of a brand', () => {
  it('reads a whole palette that somebody pasted', () => {
    expect(hexes(`${color('4a2c1d')}, E8833A\n${color('FFF')}; 4A2C1D`)).toEqual(
      ['4A2C1D', 'E8833A', 'FFFFFF'].map(color),
    );
    expect(hexes(`decades 12345 #12 red ${color('1234567')}`)).toEqual([]);
  });

  it('goes to RGB and back', () => {
    expect(channelsOf(color('E8833A'))).toEqual([232, 131, 58]);
    expect(hexOf([232, 131, 58])).toBe(color('E8833A'));
  });

  it('says which text can be read over each one', () => {
    expect(readsOn(color('4A2C1D'))).toBe('white');
    expect(readsOn(color('FBF4EA'))).toBe('black');
    expect(readsOn(color('757575'))).toBe('both');
  });

  it('gives each variable a name of its own', () => {
    const hex = color('000000');
    const names = ['Café torrado', 'Café  Torrado!', '日本', ' 2ª cor '].map((name) => ({ name, hex }));
    expect(variablesOf(names).split('\n')).toEqual(
      ['cafe-torrado', 'cafe-torrado-2', 'color-3', '2-cor'].map((name) => `--${name}: ${hex};`),
    );
  });

  it('finds those of a picture, without the white, the transparent, and the almost equal', () => {
    const pixel = (times: number, ...channels: number[]) => Array.from({ length: times }, () => channels).flat();
    const picture = new Uint8ClampedArray([
      ...pixel(9, 255, 255, 255, 255),
      ...pixel(8, 200, 0, 0, 10),
      ...pixel(3, 74, 44, 29, 255),
      ...pixel(2, 76, 46, 30, 255),
      ...pixel(1, 232, 131, 58, 255),
    ]);
    expect(mainColors(picture)).toEqual(['4A2C1D', 'E8833A'].map(color));
  });
});

describe('the logos of a brand', () => {
  const logo = (id: string, files: string[]): Logo => ({
    id,
    version: 'main',
    on: 'light',
    note: '',
    files,
    found: [],
  });

  it('leaves out the files that went away', () => {
    const files = [file('a', 'a.png'), file('b', 'b.svg', { state: 'refused' })];
    expect(keptLogos([logo('1', ['a', 'b']), logo('2', ['b', 'c'])], files)).toEqual([logo('1', ['a'])]);
  });

  it('shows the drawing first, and then the small picture', () => {
    const png = file('a', 'a.PNG', { thumbnail: '/small' });
    expect(pictureOf([png, file('b', 'b.svg')], '/brand')).toBe('/brand/files/b/picture');
    expect(pictureOf([png, file('b', 'b.svg', { state: 'checking' })], '/brand')).toBe('/small');
    expect(pictureOf([file('c', 'c.pdf', { thumbnail: '/x' })], '/brand')).toBeUndefined();
  });
});

it('knows a brand that has nothing', () => {
  const sections: Sections = {
    logos: [],
    rules: { room: '', min: '', never: [] },
    colors: [],
    fonts: [],
    style: { how: '', avoid: '', refs: [], links: [] },
    voice: { people: '', traits: [], how: '', say: [], avoid: [], never: [], good: [] },
    more: { guide: '' },
  };
  expect(isEmpty({ sections, custom: [] })).toBe(true);
  expect(isEmpty({ sections: { ...sections, voice: { ...sections.voice, good: ['Hi'] } }, custom: [] })).toBe(false);
});
