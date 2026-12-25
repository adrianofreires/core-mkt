import type { TalkCircle } from './TalkField';

/** Takes the place of a person in a call to everyone: sdk.EveryoneID. */
export const EVERYONE = 'all';

export interface Choice {
  id: string;
  name: string;
  role?: string;
  /** The person does not see the record. */
  hidden?: boolean;
}

const plain = (text: string) =>
  text
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase();

/** What the person is typing after an @ just before the caret, or null. A name may have spaces. */
export function calling(before: string): string | null {
  return /(?:^|[\s(])@((?:[\p{L}\p{M}][\p{L}\p{M}' .-]{0,39})?)$/u.exec(before)?.[1] ?? null;
}

/** Who fits what the person typed: the start of any part of the name. Who does not see the record comes last,
 * and only when someone looks for them. */
export function choicesFor(typed: string, circle: TalkCircle, me: string, everyone: string): Choice[] {
  const word = plain(typed.trim());
  const fits = (name: string) => {
    const words = plain(name).split(/\s+/);

    return words.some((_, index) => words.slice(index).join(' ').startsWith(word));
  };

  return [
    ...(circle.all.length > 1 && fits(everyone) ? [{ id: EVERYONE, name: everyone }] : []),
    ...circle.sees.filter(({ id, name }) => id !== me && fits(name)),
    ...(word ? circle.hidden.filter(({ name }) => fits(name)).map((one) => ({ ...one, hidden: true })) : []),
  ];
}
