import { useEffect, useState } from 'react';
import type { MessageKey } from '../../../web/ui-kit';
import { inPortal } from '../entry';
import { endingOf, openPath, type Folder, type Stored } from '../files/files';
import type { CustomValue, Field } from '../records/types';

export const VERSIONS = ['main', 'horizontal', 'symbol', 'mono'] as const;
export const ROLES = ['main', 'second', 'support', 'text', 'background'] as const;
export const USES = ['titles', 'texts', 'details'] as const;
export type Ground = 'light' | 'dark';

export interface Logo {
  id: string;
  version: (typeof VERSIONS)[number];
  /** The background that it was made for. */
  on: Ground;
  note: string;
  /** One of each format. */
  files: string[];
  /** The colors that take most of it. */
  found: string[];
}
export interface Rules {
  room: string;
  min: string;
  never: string[];
}
export interface Color {
  id: string;
  name: string;
  hex: string;
  role: (typeof ROLES)[number];
  cmyk: string;
  pantone: string;
}
export interface Font {
  id: string;
  name: string;
  use: (typeof USES)[number];
  from: 'google' | 'other';
  weights: number[];
  /** What somebody wrote about the weights of a font that is not of Google. */
  styles: string;
  url: string;
  file: string;
  /** A picture of it, whose file never came. */
  sample: string;
  instead: string;
}
export interface Style {
  how: string;
  avoid: string;
  refs: string[];
  links: { name: string; url: string }[];
}
export interface Voice {
  people: string;
  traits: string[];
  how: string;
  say: string[];
  avoid: string[];
  /** What the brand may not promise. */
  never: string[];
  /** Whole texts that got the voice right. */
  good: string[];
}
export interface Sections {
  logos: Logo[];
  rules: Rules;
  colors: Color[];
  fonts: Font[];
  style: Style;
  voice: Voice;
  more: { guide: string };
}
export type Section = keyof Sections;

/** The brand of a client, on its page or for a task. */
export interface Brand {
  sections: Sections;
  /** Those that the person saw. A change to another one is refused. */
  revisions: Record<Section, number>;
  last: { section: Section; by: string; at: string } | null;
  client: string;
  path: string;
  files: Folder;
  custom: CustomValue[];
  fields?: Field[];
  edits: boolean;
}

export const CHANGED: Record<Section, MessageKey> = {
  logos: 'core.client_brand.last_logos',
  rules: 'core.client_brand.last_rules',
  colors: 'core.client_brand.last_colors',
  fonts: 'core.client_brand.last_fonts',
  style: 'core.client_brand.last_style',
  voice: 'core.client_brand.last_voice',
  more: 'core.client_brand.last_more',
};

export const hasRules = (one: Rules) => !!(one.room || one.min || one.never.length);
export const hasStyle = (one: Style) => !!(one.how || one.avoid || one.refs.length || one.links.length);
export const hasVoice = (one: Voice) =>
  !!(
    one.people ||
    one.how ||
    one.traits.length ||
    one.say.length ||
    one.avoid.length ||
    one.never.length ||
    one.good.length
  );
export const isEmpty = ({ sections: all, custom }: Pick<Brand, 'sections' | 'custom'>) =>
  !all.logos.length &&
  !all.colors.length &&
  !all.fonts.length &&
  !all.more.guide &&
  !hasRules(all.rules) &&
  !hasStyle(all.style) &&
  !hasVoice(all.voice) &&
  !custom.length;

/** The files of a brand that are still there: the antivirus may have taken one away after somebody saved it. */
export const filesOf = (ids: string[], files: Stored[]) =>
  ids
    .map((id) => files.find((file) => file.id === id))
    .filter((file) => !!file && file.state !== 'refused') as Stored[];

/** The logos as the next change sends them, without the files that went away. */
export const keptLogos = (logos: Logo[], files: Stored[]) =>
  logos
    .map((logo) => ({ ...logo, files: filesOf(logo.files, files).map(({ id }) => id) }))
    .filter((logo) => logo.files.length > 0);

export const formatOf = (name: string) => endingOf(name).replace('jpeg', 'jpg');
export const LOGO_FILES = ['svg', 'png', 'jpg', 'webp', 'pdf', 'ai', 'eps'];
const DRAWN = ['png', 'webp', 'jpg'];

/** An address that shows a logo: its own drawing, or the small picture that the server made. */
export function pictureOf(files: Stored[], path: string): string | undefined {
  const svg = files.find((file) => file.state === 'ready' && formatOf(file.name) === 'svg' && file.size <= 2 << 20);
  if (svg) return `${path}/files/${svg.id}/picture`;

  return files.find((file) => file.thumbnail && DRAWN.includes(formatOf(file.name)))?.thumbnail;
}

export const saveOf = (id: string, path: string) => openPath(id, true, `${path}/files`);

export const channelsOf = (hex: string) => [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16));
export const hexOf = (channels: number[]) =>
  `#${channels
    .map((one) => one.toString(16).padStart(2, '0'))
    .join('')
    .toUpperCase()}`;

function luminance(hex: string): number {
  const [r, g, b] = channelsOf(hex).map((one) => {
    const c = one / 255;

    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });

  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The text that can be read over a color, by the 4.5 to 1 of WCAG. One of them always can. */
export function readsOn(hex: string): 'white' | 'black' | 'both' {
  const light = luminance(hex);
  const white = 1.05 / (light + 0.05) >= 4.5;
  const black = (light + 0.05) / 0.05 >= 4.5;

  return white && black ? 'both' : white ? 'white' : 'black';
}

/** Every color in a text, such as a whole palette that somebody pasted. */
export function hexes(text: string): string[] {
  const found = [...text.matchAll(/(?<![0-9a-z])#?([0-9a-f]{6}|[0-9a-f]{3})(?![0-9a-z])/gi)].map(([, code]) => {
    const whole = code.length === 3 ? [...code].map((one) => one + one).join('') : code;

    return `#${whole.toUpperCase()}`;
  });

  return [...new Set(found)];
}

/** The palette as custom properties of CSS, each with a name of its own. */
export function variablesOf(colors: Pick<Color, 'name' | 'hex'>[]): string {
  const used = new Set<string>();

  return colors
    .map(({ name, hex }, at) => {
      const plain = name
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '');
      let variable = plain || `color-${at + 1}`;
      for (let next = 2; used.has(variable); next++) variable = `${plain || 'color'}-${next}`;
      used.add(variable);

      return `--${variable}: ${hex};`;
    })
    .join('\n');
}

/** The colors that take most of a list of pixels, without its white and what is almost the same as another. */
export function mainColors(pixels: Uint8ClampedArray): string[] {
  const count = new Map<string, number>();
  for (let at = 0; at < pixels.length; at += 4) {
    const color = Array.from(pixels.slice(at, at + 3));
    if (pixels[at + 3] < 250 || Math.min(...color) > 240) continue;
    const hex = hexOf(color);
    count.set(hex, (count.get(hex) ?? 0) + 1);
  }
  const picked: string[] = [];
  for (const [hex] of [...count].sort((a, b) => b[1] - a[1])) {
    const far = (other: string) => {
      const now = channelsOf(hex);

      return Math.hypot(...channelsOf(other).map((one, at) => one - now[at])) > 48;
    };
    if (picked.every(far)) picked.push(hex);
    if (picked.length === 5) break;
  }

  return picked;
}

/** The colors of a picture that is a data address: the page may not read the pixels of another one. */
export async function colorsIn(address: string): Promise<string[]> {
  const side = 96;
  const image = new Image();
  image.src = address;
  try {
    await image.decode();
  } catch {
    return [];
  }
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = side;
  const paper = canvas.getContext('2d', { willReadFrequently: true });
  if (!paper) return [];
  paper.drawImage(image, 0, 0, side, side);

  return mainColors(paper.getImageData(0, 0, side, side).data);
}

export const dataOf = (file: Blob) =>
  new Promise<string>((done, failed) => {
    const reader = new FileReader();
    reader.onload = () => done(reader.result as string);
    reader.onerror = () => failed(new Error('The browser did not read the file'));
    reader.readAsDataURL(file);
  });

export const fontsPath = () => (inPortal(window.location.pathname) ? '/portal/fonts' : '/app/fonts');

/** The weight of a sample: the first that the brand uses. */
export const sampleWeight = ({ weights }: Pick<Font, 'weights'>) => (weights.includes(400) ? 400 : (weights[0] ?? 400));

const loads = new Map<string, Promise<string>>();

/** Brings a font of Google through this server, and gives the name that shows it on the page. */
function load(name: string, weight: number): Promise<string> {
  const key = `${name}/${weight}`;
  const before = loads.get(key);
  if (before) return before;
  const family = `Sample ${key.replace('/', ' ')}`;
  const loading = new FontFace(family, `url("${fontsPath()}/${encodeURIComponent(name)}/${weight}")`)
    .load()
    .then((face) => {
      document.fonts.add(face);

      return family;
    });
  loads.set(key, loading);
  loading.catch(() => loads.delete(key));

  return loading;
}

/** Shows a font of Google: its family once it came, false when it did not come, and undefined on the way. */
export function useGoogleFont(name: string, weight: number): string | false | undefined {
  const [found, setFound] = useState<{ key: string; family: string | false }>();
  const key = `${name}/${weight}`;
  useEffect(() => {
    if (!name) return;
    let here = true;
    load(name, weight).then(
      (family) => here && setFound({ key, family }),
      () => here && setFound({ key, family: false }),
    );

    return () => {
      here = false;
    };
  }, [key]);

  return found?.key === key ? found.family : undefined;
}

/** Whether this computer has a font: a text in it is not as wide as in the one that would stand for it. */
export function installed(name: string): boolean {
  const paper = document.createElement('canvas').getContext('2d');
  if (!paper || !name || /["\\]/.test(name)) return false;

  return ['monospace', 'serif', 'sans-serif'].some((other) => {
    const width = (font: string) => {
      paper.font = `72px ${font}`;

      return paper.measureText('mmmwwwiiil10').width;
    };

    return width(`"${name}", ${other}`) !== width(other);
  });
}

/** A text in a font of this computer, as a picture without a background, so that its file never leaves here. */
export function drawSample(family: string, text: string): string {
  const canvas = document.createElement('canvas');
  canvas.width = 900;
  canvas.height = 96;
  const paper = canvas.getContext('2d');
  if (!paper) return '';
  paper.font = `56px "${family}"`;
  paper.textBaseline = 'middle';
  paper.fillText(text, 2, 48, 896);

  return canvas.toDataURL('image/png');
}
