import type { Card, Stage } from '../types';

/** The list after one of its rows went to another place. */
export const moved = <T>(list: T[], from: number, to: number): T[] => {
  const rest = list.filter((_, at) => at !== from);

  return [...rest.slice(0, to), list[from], ...rest.slice(to)];
};

/** The stages in the order that the person has just chosen. What the order does not know stays at the end. */
export const arranged = (list: Stage[], order?: string[]): Stage[] => {
  if (!order) return list;
  const place = ({ id }: Stage) => (order.includes(id) ? order.indexOf(id) : order.length);

  return [...list].sort((a, b) => place(a) - place(b));
};

/** The cards with those inside them, which are in the same stage. */
export const flat = (cards: Card[]): Card[] =>
  cards.flatMap((card) => [card, ...(card.parts ?? []).map((part) => ({ ...part, group: card.group }))]);

/** How many places an arrow of the keyboard moves a stage. */
export const steps = (key: string, rtl: boolean): number => {
  if (key === 'ArrowUp') return -1;
  if (key === 'ArrowDown') return 1;
  const sideways = key === 'ArrowRight' ? 1 : key === 'ArrowLeft' ? -1 : 0;

  return rtl && sideways ? -sideways : sideways;
};
