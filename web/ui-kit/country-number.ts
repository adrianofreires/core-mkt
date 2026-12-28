/** How a number is written, and how to know that nobody mistyped it: sdk.Format, which has the same rules. */
export interface Format {
  /** The key of its name. The other texts about it have a longer one. */
  label: string;
  /** 0 is a digit, A a digit or a letter, and the rest is as it is. */
  mask: string;
  weights: number[][] | null;
  example: string;
}

/** A number without its marks, in capitals. */
export const numberKey = (text: string) => text.toUpperCase().replace(/[^\p{L}\p{Nd}]/gu, '');

const isSlot = (char: string) => char === '0' || char === 'A';
const fits = (slot: string, char: string) => (slot === 'A' ? /^[0-9A-Z]$/ : /^[0-9]$/).test(char);

/** Puts the marks in as much of a number as there is, and leaves out what does not fit. */
export function writeNumber(format: Format, text: string): string {
  const rest = [...numberKey(text)];
  let out = '';
  let marks = '';
  for (const slot of format.mask) {
    if (!isSlot(slot)) {
      marks += slot;
      continue;
    }
    while (rest.length > 0 && !fits(slot, rest[0])) rest.shift();
    if (rest.length === 0) break;
    out += marks + rest.shift();
    marks = '';
  }

  return out;
}

/** The number with its marks, or null when it is not one. */
export function checkNumber(format: Format, text: string): string | null {
  const key = [...numberKey(text)];
  const slots = [...format.mask].filter(isSlot);
  const weights = format.weights ?? [];
  if (key.length !== slots.length || key.some((char, at) => !fits(slots[at], char))) return null;
  // The digits of 111.111.111-11 are right, but nobody has it.
  if (weights.length > 0 && key.every((char) => char === key[0])) return null;
  const right = weights.every((of, i) => {
    const digit = 11 - (of.reduce((sum, weight, at) => sum + (key[at].charCodeAt(0) - 48) * weight, 0) % 11);

    return key[key.length - weights.length + i] === String(digit > 9 ? 0 : digit);
  });

  return right ? writeNumber(format, text) : null;
}

/** The same for a number from a spreadsheet, which may have lost the zeros that it started with. */
export function restoreNumber(format: Format, text: string): string | null {
  const key = numberKey(text);
  const missing = [...format.mask].filter(isSlot).length - key.length;
  if (!key || missing < 0 || missing > (format.weights?.length ? 3 : 1)) return null;
  if (missing > 0 && !/^\d+$/.test(key)) return null;

  return checkNumber(format, '0'.repeat(missing) + key);
}
