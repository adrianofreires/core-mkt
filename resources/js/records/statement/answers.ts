import { SKIP, type Match, type Reading, type Sent } from './server';
import { MANY, type Picked } from './several';

export type Answers = Record<number, string>;

/** What the module suggests, and what the person had already chosen when it is still possible. */
export function suggested(reading: Reading, file: Sent, chosen: Answers = {}): Answers {
  const answers: Answers = {};
  reading.lines.forEach((line, at) => {
    if (line.answer) answers[at] = line.answer;
  });
  for (const [at, answer] of Object.entries(chosen)) if (offers(reading, file, +at, answer)) answers[+at] = answer;

  return answers;
}

const waits = (line: Match) => line.state === 'new' || line.state === 'there' || line.state === 'left';

/** The choices that every line has, by the way the money went. */
export const common = (reading: Reading, amount: number) => (amount > 0 ? reading.in : reading.out);

const offers = (reading: Reading, file: Sent, at: number, answer: string) =>
  waits(reading.lines[at]) &&
  (answer === SKIP ||
    answer.startsWith(MANY) ||
    [...(reading.lines[at].options ?? []), ...common(reading, file.lines[at].amount)].some(
      (option) => option.value === answer,
    ));

/**
 * Answers a line, and those like it that have no answer yet. An answer of this line alone goes to no other, and a line with
 * something to explain waits for its own.
 */
export function answer(
  reading: Reading,
  answers: Answers,
  at: number,
  value: string,
): { answers: Answers; also: number } {
  const next = { ...answers, [at]: value };
  const own = value.startsWith(MANY) || reading.lines[at].options?.some((option) => option.value === value);
  const { alike } = reading.lines[at];
  let also = 0;
  if (value && alike && !own)
    reading.lines.forEach((line, other) => {
      if (other === at || line.state !== 'new' || line.why || line.alike !== alike || next[other]) return;
      next[other] = value;
      also++;
    });

  return { answers: next, also };
}

/** The balance of the account once the person confirms, on the last day of the comparison. */
export const balanceAfter = (reading: Reading, file: Sent, answers: Answers, picked: Picked = {}) =>
  file.lines.reduce((sum, line, at) => {
    const chosen = answers[at];
    if (!chosen || chosen === SKIP || line.day > reading.until || reading.lines[at].counted?.includes(chosen))
      return sum;

    // Of many records, some may be in the balance already.
    const counted = (picked[chosen]?.parts ?? []).reduce((all, one) => all + (one.counted ? one.amount : 0), 0);

    return sum + line.amount - Math.sign(line.amount) * counted;
  }, reading.balance);
