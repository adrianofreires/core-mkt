import type { Card, Status, Step } from '../types';

/** Whether a step is done, waits for the one before it, or is open. */
export function stateOf(card: Pick<Card, 'status' | 'waits'> & { step?: Step }, statuses: Status[]) {
  if (statuses.find((one) => one.value === card.status)?.final) return 'done';

  return card.waits ? 'wait' : 'open';
}

/** The height of a line of the timeline, and where its bar is. */
const LINE = 41;
const TOP = 8;
const BAR = 24;

/**
 * The arrow from the end of one bar down to the start of the next one, some lines below it. It is drawn in the line of
 * the second, from whose top it counts.
 */
export function arrow(end: number, start: number, lines: number): string {
  return `M${end - 5} ${TOP + BAR - lines * LINE}V3H${start + 6}V${TOP - 1}m-3 -3l3 3l3 -3`;
}
