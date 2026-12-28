import { currentLocale } from '../../../web/ui-kit';

/**
 * A number that someone wrote, such as 1.500,50 in Portuguese and 1,500.50 in English, as 1500.5, or null when it
 * is not one. It never becomes a floating point number, so it keeps every digit. With exact, the text comes from a
 * program, and a point is always the decimal one.
 */
export function decimalOf(text: string, { exact = false, locale = currentLocale() } = {}): string | null {
  const value = text.replace(/[\s\u00a0\u202f'%]|[A-Z]{0,3}\$|€|£|^[A-Z]{3}\b/g, '');
  if (!/^-?[\d.,]*\d[\d.,]*$/.test(value)) return null;
  const mark = new Intl.NumberFormat(locale).formatToParts(1.5).find((part) => part.type === 'decimal')?.value ?? '.';
  const sign = value.startsWith('-') ? '-' : '';
  const digits = value.replace('-', '');
  const last = Math.max(digits.lastIndexOf('.'), digits.lastIndexOf(','));
  let at = last;
  if (last >= 0 && !(exact && digits[last] === '.')) {
    const used = digits[last];
    const both = digits.includes(used === '.' ? ',' : '.');
    // The same sign twice, or one that this language does not use before three digits, only makes groups.
    if (digits.indexOf(used) !== last || (!both && used !== mark && digits.length - last === 4)) at = -1;
  }
  const groups = (at < 0 ? digits : digits.slice(0, at)).split(/[.,]/);
  if (groups.length > 1 && groups.some((one, i) => (i ? one.length !== 3 : !one || one.length > 3))) return null;
  const whole = groups.join('').replace(/^0+(?=\d)/, '') || '0';
  const part = at < 0 ? '' : digits.slice(at + 1).replace(/0+$/, '');
  const number = part ? `${whole}.${part}` : whole;

  return number === '0' ? number : sign + number;
}

/** The opposite, for a person to read or to change, with at least so many decimal places. */
export function decimalText(value: string, grouped = true, locale = currentLocale(), places = 0): string {
  if (!/^-?\d+(\.\d+)?$/.test(value)) return value;

  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: places,
    maximumFractionDigits: 10,
    useGrouping: grouped,
  }).format(value as Intl.StringNumericLiteral);
}
