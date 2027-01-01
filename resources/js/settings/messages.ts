import { currentLocale, type MessageKey } from '../../../web/ui-kit';

// The types of internal/core/messages/store.go, as the server sends them.

export const MESSAGES = '/app/settings/messages';

export interface MessageText {
  subject: string;
  body: string;
}

export interface MessageField {
  /** Its name in the code, for the key of its explanation. */
  name: string;
  /** Its name between braces, in the language of the text. */
  word: string;
  example: string;
}

export interface MessageTemplate {
  id: string;
  group: 'work' | 'reminders' | 'clients' | 'signing' | 'paying' | 'access';
  /** Nobody can turn it off. */
  fixed: boolean;
  /** A code goes in the place of the button. */
  coded?: boolean;
  /** It has neither a button nor a code. */
  plain?: boolean;
  /** It goes only to who turned it on for themselves. */
  personal: boolean;
  on: boolean;
  /** The languages whose text the agency wrote. */
  changed: string[];
}

export interface MessageVersion {
  locale: string;
  fields: MessageField[];
  original: MessageText;
  own: MessageText | null;
  items: string[];
  /** The button, or an example of the code that goes in its place. A plain one has none of them. */
  action?: string;
  code?: string;
  footnote: string;
}

export interface Refusal {
  key: MessageKey;
  values?: Record<string, string | number>;
}

const CODE = /<\/?[a-z!][^>]*>?|(java|vb)script:|&(#\w+|[a-z]+);/i;
/** As invisible() of internal/core/messages: what shows nothing and may hide or turn around what is beside it. */
const INVISIBLE = /[^\P{Cc}\n\r\t]|[\u200b\u2060\ufeff\u202a-\u202e\u2066-\u2069\u{e0000}-\u{e007f}]/u;
const SHOWN_CODE = 40;

/** What the server would refuse, so that the person sees it while they write: Template.Read. */
export function refusalOf(text: string, words: string[], max: number): Refusal | undefined {
  const written = text.normalize('NFC').trim();
  if (!written) return { key: 'core.messages.empty' };
  if (INVISIBLE.test(written)) return { key: 'core.messages.invisible' };
  const code = CODE.exec(written);
  if (code) return { key: 'core.messages.code', values: { code: [...code[0]].slice(0, SHOWN_CODE).join('') } };
  for (const [field, word] of written.matchAll(/\{([^{}]*)\}/g)) {
    if (!words.includes(word)) return { key: 'core.messages.unknown', values: { field } };
  }
  if (/[{}]/.test(written.replace(/\{[^{}]*\}/g, ''))) {
    return { key: 'core.messages.brace', values: { open: '{', close: '}' } };
  }

  return [...written].length > max ? { key: 'core.messages.long', values: { max } } : undefined;
}

/** A text with the examples in the place of the fields, as the preview shows it. */
export const filled = (text: string, fields: MessageField[]) =>
  text.replace(/\{([^{}]*)\}/g, (all, word: string) => fields.find((one) => one.word === word)?.example ?? all);

/** The paragraphs of a text: an empty line starts another one. */
export const paragraphs = (body: string) =>
  body
    .split(/\n[^\S\n]*\n/)
    .map((one) => one.trim())
    .filter(Boolean);

/** The name of a language, with its region only when the list has another one of it. */
export function nameOf(locale: string, all: string[], inLocale = currentLocale()): string {
  const [base] = locale.split('-');
  const alone = all.filter((one) => one.split('-')[0] === base).length === 1;

  return new Intl.DisplayNames(inLocale, { type: 'language' }).of(alone ? base : locale) ?? locale;
}
