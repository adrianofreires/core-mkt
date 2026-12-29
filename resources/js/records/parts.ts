import type { Card, Row, Status } from './types';

export const isOpen = (record: Pick<Row, 'status'>, statuses: Status[]): boolean =>
  !statuses.find((one) => one.value === record.status)?.final;

export const openParts = (record: Pick<Row, 'parts'>, statuses: Status[]): Card[] =>
  (record.parts ?? []).filter((part) => isOpen(part, statuses));

/** The statuses that a person may choose, and the one that the record has now. */
export const choicesOf = (statuses: Status[], now?: string): Status[] =>
  statuses.filter((one) => !one.aside || one.value === now);

/** How many of some records are done. Those that someone cancelled do not count. */
export function doneOf(records: Pick<Row, 'status'>[], statuses: Status[]): { done: number; total: number } {
  const looks = records.map((record) => statuses.find((one) => one.value === record.status));

  return { done: looks.filter((one) => one?.final && !one.aside).length, total: looks.filter((one) => !one?.aside).length };
}

/** How many parts of a record are done, or nothing for a record without parts. */
export function shareOf(record: Pick<Row, 'parts'>, statuses: Status[]): { done: number; total: number } | undefined {
  const share = doneOf(record.parts ?? [], statuses);

  return share.total ? share : undefined;
}

/** The parts that a list shows below their whole. The others do not pass its filters, and only count. */
export const listedParts = (record: Pick<Row, 'parts'>): Card[] =>
  (record.parts ?? []).filter((part) => part.cells?.length);

/**
 * Puts each part right after its whole, when both are in the list, in the order that the whole gives to
 * them. Those of a closed one stay out.
 */
export function nest(cards: Card[], closed: string[] = []): Card[] {
  const here = new Map(cards.map((card) => [card.id, card]));
  const isInside = (card: Card) => !!card.part_of?.id && here.has(card.part_of.id);

  return cards
    .filter((card) => !isInside(card))
    .flatMap((card) => [
      card,
      ...(closed.includes(card.id) ? [] : (card.parts ?? []).flatMap((part) => here.get(part.id) ?? [])),
    ]);
}
