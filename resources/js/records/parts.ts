import type { Card, Row, Status } from './types';

export const isOpen = (record: Pick<Row, 'status'>, statuses: Status[]): boolean =>
  !statuses.find((one) => one.value === record.status)?.final;

export const openParts = (record: Pick<Row, 'parts'>, statuses: Status[]): Card[] =>
  (record.parts ?? []).filter((part) => isOpen(part, statuses));

/** How many parts of a record are done, or nothing for a record without parts. */
export function shareOf(record: Pick<Row, 'parts'>, statuses: Status[]): { done: number; total: number } | undefined {
  const total = record.parts?.length ?? 0;

  return total ? { done: total - openParts(record, statuses).length, total } : undefined;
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
