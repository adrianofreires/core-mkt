import { readFileSync } from 'node:fs';
import { expect, test } from 'vite-plus/test';

type Color = [red: number, green: number, blue: number, alpha: number];

const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8');

/** The colors of one theme, by the name of the token. */
function colorsOf(selector: string): Map<string, Color> {
  const start = css.indexOf(selector);
  const block = css.slice(css.indexOf('{', start), css.indexOf('\n}', start));
  const colors = new Map<string, Color>();
  for (const [, name, hex, rgba] of block.matchAll(/--([a-z0-9-]+): (?:#([0-9A-F]{6})|rgba\(([^)]+)\));/g)) {
    if (hex) colors.set(name, [...[0, 2, 4].map((at) => parseInt(hex.slice(at, at + 2), 16)), 1] as Color);
    else colors.set(name, rgba.split(',').map(Number) as Color);
  }

  return colors;
}

const light = colorsOf(':root,');
const themes = { light, dark: new Map([...light, ...colorsOf('[data-theme="dark"]')]) };

const over = (top: Color, below: Color): Color =>
  [...[0, 1, 2].map((at) => top[at] * top[3] + below[at] * (1 - top[3])), 1] as Color;

function luminance(color: Color): number {
  const [r, g, b] = color.map((part) => {
    const c = part / 255;

    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });

  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(one: Color, other: Color): number {
  const [dark, bright] = [luminance(one), luminance(other)].sort((a, b) => a - b);

  return (bright + 0.05) / (dark + 0.05);
}

const SURFACES = ['surface-canvas', 'surface-base', 'surface-subtle', 'surface-elevated'];
const STATUSES = ['positive', 'warning', 'danger', 'info', 'portal'].map((name) => `status-${name}`);

for (const [theme, colors] of Object.entries(themes)) {
  const of = (name: string): Color => {
    const color = colors.get(name);
    if (!color) throw new Error(`${theme} has no ${name}`);

    return color;
  };
  const pairs: [text: string, background: string, below?: string][] = [
    ...['text-primary', 'text-secondary', 'text-tertiary', ...STATUSES].flatMap((text) =>
      SURFACES.map((surface): [string, string] => [text, surface]),
    ),
    ...STATUSES.flatMap((status) =>
      ['surface-canvas', 'surface-base', 'surface-elevated'].map((surface): [string, string, string] => [
        status,
        `${status}-soft`,
        surface,
      ]),
    ),
    ...['neutral', 'blue', 'teal', 'amber', 'orange', 'rose', 'green', 'brown'].map((tag): [string, string] => [
      `tag-${tag}-fg`,
      `tag-${tag}-bg`,
    ]),
    ['accent-on-solid', 'accent-solid'],
    ['accent-on-fill', 'accent-fill'],
    ['status-portal-on-solid', 'status-portal'],
  ];
  test(`every text of the ${theme} theme is easy to read (WCAG 2.1 AA)`, () => {
    const hard = pairs.flatMap(([text, background, below]) => {
      const ratio = contrast(of(text), below ? over(of(background), of(below)) : of(background));

      return ratio < 4.5 ? [`${text} on ${background}${below ? ` over ${below}` : ''}: ${ratio.toFixed(2)}`] : [];
    });
    expect(hard).toEqual([]);
  });
}
