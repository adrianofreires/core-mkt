/*
 * What a color that someone chose becomes on the screen. The server calculates the brand of the agency for the
 * pages (internal/core/branding/oklch.go), and the browser shows it before anyone saves it, so both follow the
 * same cases: web/ui-kit/testdata/brand.json.
 */
type Color = [red: number, green: number, blue: number];

const toLinear = (c: number) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const fromLinear = (c: number) => {
  if (c <= 0) return 0;
  if (c >= 1) return 1;

  return c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;
};
const channel = (value: number) => Math.min(255, Math.max(0, Math.round(value * 255)));
const gray = (value: number): Color => [value / 255, value / 255, value / 255];

const parse = (hex: string) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255) as Color;
const write = (color: Color) =>
  `#${color
    .map((value) => channel(value).toString(16).padStart(2, '0'))
    .join('')
    .toUpperCase()}`;

const luminance = ([r, g, b]: Color) => 0.2126 * toLinear(r) + 0.7152 * toLinear(g) + 0.0722 * toLinear(b);

function contrastOf(one: Color, other: Color): number {
  const [dark, light] = [luminance(one), luminance(other)].sort((a, b) => a - b);

  return (light + 0.05) / (dark + 0.05);
}

/** Björn Ottosson's OKLab, as lightness, chroma, and hue. */
function toLCH(color: Color): [number, number, number] {
  const [r, g, b] = color.map(toLinear);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const a = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const c = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;

  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, Math.hypot(a, c), Math.atan2(c, a)];
}

function fromLCH(lightness: number, chroma: number, hue: number): Color {
  const a = chroma * Math.cos(hue);
  const b = chroma * Math.sin(hue);
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3;

  return [
    fromLinear(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    fromLinear(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    fromLinear(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  ];
}

const WHITE: Color = [1, 1, 1];
const INK = gray(17); // The dark text on a light button.
const NIGHT = gray(24); // --surface-base of the dark theme.
const LIGHT_FROM = 0.72;
const READABLE = 4.5;
const TARGET = 4.55; // A little more, because the color is rounded afterwards.

/** The same color, only as much lighter or darker as it takes to be read. */
function readable(color: Color, against: Color, lighter: boolean): Color {
  if (contrastOf(color, against) >= READABLE) return color;
  const [lightness, chroma, hue] = toLCH(color);
  let near = lightness;
  let far = lighter ? 0.98 : 0.05;
  for (let step = 0; step < 28; step++) {
    const middle = (near + far) / 2;
    if (contrastOf(fromLCH(middle, chroma, hue), against) >= TARGET) far = middle;
    else near = middle;
  }

  return fromLCH(far, chroma, hue);
}

/** Whether a text is a color such as the ones that the database keeps. */
export const isColor = (text: string) => /^#[0-9a-f]{6}$/i.test(text);

/** What a person typed, as a color or on the way to one. */
export function typedColor(text: string): string {
  const code = text.trim().toUpperCase();

  return code && !code.startsWith('#') ? `#${code}` : code;
}

export interface Accent {
  solid: string;
  onSolid: string;
  soft: string;
  text: string;
}

const soft = (color: Color, alpha: number) => write(color) + channel(alpha).toString(16).padStart(2, '0').toUpperCase();

/** The accent of an agency without a color of its own. */
export const NEUTRAL: Accent = {
  solid: write(gray(23)),
  onSolid: write(WHITE),
  soft: soft(gray(23), 0.08),
  text: write(gray(23)),
};

/** The accent that a color becomes, on a light page. */
export function accentOf(hex: string): Accent {
  const color = parse(hex);
  const light = toLCH(color)[0] >= LIGHT_FROM;
  const onSolid = light ? INK : WHITE;
  const solid = readable(color, onSolid, light);

  return {
    solid: write(solid),
    onSolid: write(onSolid),
    soft: soft(solid, 0.1),
    text: write(readable(color, WHITE, false)),
  };
}

/** How much of the color of a tag is behind its name: also in tag.css. */
const TINT = 0.14;
const inks = new Map<string, { day: string; night: string }>();

/** What the name of a tag is written in, over a soft tone of its color, in each theme. */
export function inkOf(hex: string): { day: string; night: string } {
  let ink = inks.get(hex);
  if (!ink) {
    const color = parse(hex);
    const on = (base: Color, lighter: boolean) =>
      write(readable(color, color.map((value, at) => value * TINT + base[at] * (1 - TINT)) as Color, lighter));
    ink = { day: on(WHITE, false), night: on(NIGHT, true) };
    inks.set(hex, ink);
  }

  return ink;
}
