import { currentLocale, moduleText, t, type ModuleIconName } from '../../../web/ui-kit';
import { plain } from '../records/filters';
import type { Status } from '../records/types';

/** A record that the search found: sdk.Hit. */
export interface Hit {
  id: string;
  title: string;
  code?: string;
  within?: string;
  about?: string[];
  logo?: string;
  status?: Status;
  muted?: boolean;
  href?: string;
  /** The key of the place of the text that was found, and that part of it. */
  in?: string;
  excerpt?: string;
}

/** What it found of one kind of record: modules.Found. */
export interface Found {
  key: string;
  title: string;
  path: string;
  icon: ModuleIconName;
  hits: Hit[];
  /** How many the list has, when it has more than these. */
  total: number;
  tab?: string;
  /** The search inside the texts left some out. */
  more?: boolean;
  failed?: boolean;
}

/** Where a record opens. */
export const placeOf = (found: Found, hit: Hit): string => hit.href ?? `${found.path}/${hit.id}`;

/** The server looks for nothing shorter: sdk.Searchable. */
export const searchable = (text: string): boolean => [...text.trim()].length >= 2;

export const wordsOf = (text: string): string[] => plain(text).split(/\s+/).filter(Boolean);

/** Whether a name has every word, in any order. */
export const fits = (name: string, words: string[]): boolean => words.every((word) => plain(name).includes(word));

/** The names of kinds of records in the middle of a sentence, such as "clients, projects, and tasks". */
export function listOf(titles: string[]): string {
  const locale = currentLocale();

  return new Intl.ListFormat(locale).format(titles.map((title) => moduleText(title).toLocaleLowerCase(locale)));
}

export const hintOf = (titles: string[]): string =>
  titles.length > 0 ? t('core.search.hint', { kinds: listOf(titles) }) : t('core.search.title');

/** The list with everything that has the text, whatever its status. */
export function listWith({ path, tab }: Found, text: string): string {
  const query = new URLSearchParams();
  if (tab) query.set('tab', tab);
  query.set('search', text.trim());
  query.set('status', '');

  return `${path}?${query}`;
}

/** A text in parts, of which some match the words. The parts keep the accents that the person did not type. */
export function marked(text: string, words: string[]): { text: string; on: boolean }[] {
  // One letter with its accent is one character, however someone wrote it.
  const letters = [...text.normalize('NFC')];
  // A letter may turn into none or into several, so each one remembers where it is in the plain text.
  const starts: number[] = [];
  let flat = '';
  for (const letter of letters) {
    starts.push(flat.length);
    flat += letter.trim() ? plain(letter) : ' ';
  }
  const on = letters.map(() => false);
  for (const word of words) {
    const from = flat.indexOf(word);
    if (from < 0) continue;
    starts.forEach((start, index) => {
      const end = starts[index + 1] ?? flat.length;
      if (start < from + word.length && end > from) on[index] = true;
    });
  }
  const parts: { text: string; on: boolean }[] = [];
  letters.forEach((letter, index) => {
    const last = parts.at(-1);
    if (last && last.on === on[index]) last.text += letter;
    else parts.push({ text: letter, on: on[index] });
  });

  return parts;
}
