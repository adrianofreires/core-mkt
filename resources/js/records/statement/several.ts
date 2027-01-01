import type { Answers } from './answers';
import type { Gap, Part, Pool, Reading } from './server';

/** What starts an answer that is many records: sdk.StatementMany. */
export const MANY = 'many:';

/** An answer with many records, as sdk.StatementSeveral. */
export interface Several {
  parts: string[];
  less?: string;
  /** The part that the reason is about. */
  which?: string;
  more?: string;
}

/** What the person chose, so that the page shows it, by its answer. */
export type Picked = Record<string, { parts: Part[]; why?: string }>;

/** Writes the answer as sdk.StatementSeveral.Answer does. */
export function severalAnswer({ parts, less, which, more }: Several): string {
  const text = MANY + parts.join(',');
  if (more) return `${text}|more=${more}`;
  if (!less) return text;

  return `${text}|less=${less}${which ? `=${which}` : ''}`;
}

export function readSeveral(answer: string): Several {
  const [parts, why = ''] = answer.slice(MANY.length).split('|');
  const [kind, value, which] = why.split('=');
  const several: Several = { parts: parts.split(',') };
  if (kind === 'more') several.more = value;
  if (kind === 'less') {
    several.less = value;
    if (which) several.which = which;
  }

  return several;
}

/** The record that an answer names, without what the person read about it. */
const record = (value: string) => value.slice(value.indexOf(':') + 1).split('@')[0];

/** The lines that each record is the answer of. */
export function uses(answers: Answers): Map<string, number[]> {
  const all = new Map<string, number[]>();
  for (const [at, answer] of Object.entries(answers))
    for (const one of answer.startsWith(MANY) ? readSeveral(answer).parts : [answer])
      all.set(record(one), [...(all.get(record(one)) ?? []), +at]);

  return all;
}

/** Whether a record may still be the answer of a line. Only an invoice paid in many times is the answer of two. */
export const free = (
  reading: Reading,
  answers: Answers,
  used: Map<string, number[]>,
  at: number,
  value: string,
): boolean =>
  (used.get(record(value)) ?? []).every(
    (other) =>
      other === at ||
      (!!reading.lines[at].again?.includes(value) && !!reading.lines[other].again?.includes(answers[other])),
  );

const sum = (amounts: number[]) => amounts.reduce((all, one) => all + one, 0);

/** What the parts are worth besides the movement: above zero when less money moved. */
export const missing = (parts: Part[], amount: number) => sum(parts.map((one) => one.amount)) - Math.abs(amount);

/** The parts that a reason may be about. */
export const about = (gap: Gap, parts: Part[], less: number) =>
  parts.filter((one) => one.gaps?.[gap.value] !== undefined && (!gap.which || one.amount > less));

/** The reasons that explain why less money moved. */
export const reasons = (pool: Pool, parts: Part[], less: number): Gap[] =>
  pool.gaps.filter((gap) => {
    const some = about(gap, parts, less);
    const exactly = sum(some.map((one) => one.gaps?.[gap.value] ?? 0));
    if (gap.which) return some.length > 0;

    return exactly > 0 ? exactly === less : sum(some.map((one) => one.amount)) > less;
  });
