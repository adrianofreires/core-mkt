import { IntlMessageFormat } from 'intl-messageformat';
import type source from '../../lang/core/en.json';

/** A key of the source catalog, so that the type check rejects a text that does not exist. */
export type MessageKey = keyof typeof source;
export type MessageValues = Record<string, string | number>;

let catalog: Partial<Record<string, string>> = {};
const compiled = new Map<string, IntlMessageFormat>();

/** The language of the page, chosen by the server (ADR-04). */
export function currentLocale(): string {
  return document.documentElement.lang || 'en';
}

export function setCatalog(texts: Record<string, string>): void {
  catalog = texts;
  compiled.clear();
}

/** Loads the texts of the page's language. Call it once, before React renders. */
export async function loadCatalog(url: string): Promise<void> {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`The translations answered ${response.status}`);
  setCatalog((await response.json()) as Record<string, string>);
}

/**
 * Writes a text in the language of the page. Call it while rendering, never at the top of a
 * module: the texts arrive after the code. A mistake shows the key instead of breaking the page.
 */
export function t(key: MessageKey, values?: MessageValues): string {
  const text = catalog[key];
  if (text === undefined) {
    console.error(`No translation of ${key}`);
    return key;
  }
  try {
    return formatMessage(currentLocale(), text, values);
  } catch (error) {
    console.error(`Translation of ${key} failed`, error);
    return key;
  }
}

/**
 * Writes a text whose key the server sent, such as one of a module. The Go tests check that these
 * exist, because the type check cannot.
 */
export function moduleText(key: string, values?: MessageValues): string {
  return t(key as MessageKey, values);
}

/** Same result as internal/core/i18n on the server, for the ICU subset that it accepts. */
export function formatMessage(locale: string, text: string, values?: MessageValues): string {
  const id = `${locale}\n${text}`;
  let message = compiled.get(id);
  if (!message) {
    message = new IntlMessageFormat(text, locale, undefined, { ignoreTag: true });
    compiled.set(id, message);
  }
  return String(message.format(values));
}
