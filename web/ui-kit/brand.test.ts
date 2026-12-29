import { expect, test } from 'vite-plus/test';
import { accentOf, inkOf, isColor, typedColor } from './brand';
import cases from './testdata/brand.json';
import gradients from './testdata/gradient.json';

test.each(cases)('$why', ({ color, solid, onSolid, text }) => {
  expect(accentOf(color)).toMatchObject({ solid, onSolid, text });
});

test.each(gradients)('$why', ({ color, color2, fill, onFill }) => {
  expect(accentOf(color, color2)).toMatchObject({ fill, onFill });
});

/** WCAG 2.1, written again, so that a mistake in the calculation does not hide itself. */
function contrast(one: string, base: number[]): number {
  const light = (values: number[]) =>
    values.reduce((sum, value, at) => {
      const c = value / 255;
      return sum + [0.2126, 0.7152, 0.0722][at] * (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
    }, 0);
  const [dark, bright] = [light(channels(one)), light(base)].sort((a, b) => a - b);

  return (bright + 0.05) / (dark + 0.05);
}
const channels = (hex: string) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16));

test('the name of a tag can be read in any color', () => {
  for (const digit of ['00', '55', 'AA', 'FF'].flatMap((r) =>
    ['00', '55', 'AA', 'FF'].flatMap((g) => ['00', '55', 'AA', 'FF'].map((b) => r + g + b)),
  )) {
    const hex = `#${digit}`;
    for (const [ink, base] of [
      [inkOf(hex).day, 255],
      [inkOf(hex).night, 24],
    ] as const) {
      const tint = channels(hex).map((value) => value * 0.14 + base * 0.86);
      expect(contrast(ink, tint), `${hex} on ${base}`).toBeGreaterThanOrEqual(4.5);
    }
  }
});

test('a color comes with or without the sign', () => {
  const [{ color }] = cases;
  const digits = color.slice(1);
  expect(typedColor(` ${digits.toLowerCase()}`)).toBe(color);
  expect(typedColor(color)).toBe(color);
  expect(typedColor('')).toBe('');
  expect([color, color.toLowerCase()].every(isColor)).toBe(true);
  expect(['', digits, color.slice(0, 6), `${color.slice(0, 6)}G`, `${color};`].some(isColor)).toBe(false);
});
