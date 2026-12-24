// What a rich text may have. The lists are those of sdk/rich.go, which refuses the rest.

export const FONTS = ['arial', 'georgia', 'times', 'verdana', 'mono', 'courier'];
export const WEB = 'https://';
export const SIZES = ['10', '12', '14', '16', '18', '20', '24', '28', '32', '40', '48'];

/** The font of a text from another program, when there is one like it here. */
export function fontOf(family: string): string | null {
  const name = family.toLowerCase();
  if (name.includes('courier')) return 'courier';
  if (name.includes('mono') || name.includes('consolas')) return 'mono';

  return FONTS.find((font) => name.includes(font)) ?? null;
}

/** The size of a text from another program, in pixels or in points, or null for the usual one. */
export function sizeOf(size: string): string | null {
  const number = parseFloat(size) * (size.endsWith('pt') ? 4 / 3 : 1);
  if (!number || !/(px|pt)$/.test(size)) return null;
  const nearest = SIZES.reduce((best, one) =>
    Math.abs(Number(one) - number) < Math.abs(Number(best) - number) ? one : best,
  );

  // Most programs write in one of these, which here is no choice of anyone.
  return nearest === '14' || nearest === '16' ? null : nearest;
}

/** The color of a text from another program. Black is no color: it is dark letters on white paper. */
export function inkOf(color: string): string | null {
  const parts = color.match(/\d+(\.\d+)?/g);
  if (!color.startsWith('rgb') || !parts || parts.length < 3) return null;
  if (parts.slice(0, 3).every((part) => Number(part) === 0)) return null;

  return `#${parts
    .slice(0, 3)
    .map((part) => Math.round(Number(part)).toString(16).padStart(2, '0'))
    .join('')}`;
}

/** The address of a link that someone typed, or null when it goes nowhere that sdk.WebAddress accepts. */
export function linkOf(text: string): string | null {
  const typed = text.trim();
  if (!typed) return null;
  if (/^[^\s@/:]+@[^\s@/]+$/.test(typed)) return `mailto:${typed}`;
  const address = /^(https?:|mailto:)/i.test(typed)
    ? typed
    : /^[a-z][a-z\d+.-]*:(?!\d)/i.test(typed)
      ? ''
      : WEB + typed;

  return address && URL.canParse(address) ? address : null;
}
