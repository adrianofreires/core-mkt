import type { Left } from '../BulkDialog';
import { post, type Refused } from '../import/server';
import type { TONES } from '../RecordCell';
import type { Option, Said } from '../types';
import type { BankFile } from './bank';

/** The answer that leaves a line out. */
export const SKIP = 'skip';

/** What the server says about a line: sdk.StatementMatch. */
export interface Match {
  state: 'new' | 'there' | 'left' | 'known' | 'out';
  options?: Option[];
  answer?: string;
  why?: Said;
  /** The answers whose money is already in the balance. */
  counted?: string[];
  /** The answers that another line may have too. */
  again?: string[];
  /** The records of "answer", when it is many. */
  parts?: Part[];
  alike?: string;
}

/** A record that a line may be together with others: sdk.StatementPart. */
export interface Part {
  value: string;
  text: string;
  detail?: string;
  group?: string;
  amount: number;
  counted?: boolean;
  /** The reasons for less money that it may have, with the amount when it is only for that one. */
  gaps?: Record<string, number>;
}

/** A reason for less money than what the parts are worth: sdk.StatementGap. */
export interface Gap {
  value: string;
  label: string;
  hint: string;
  which?: boolean;
}

/** What a line may be: sdk.StatementPool. */
export interface Pool {
  parts: Part[];
  gaps: Gap[];
  more: Option[];
}

/** What the server says about a file: sdk.StatementReading. */
export interface Reading {
  lines: Match[];
  in: Option[];
  out: Option[];
  notes: (Said & { tone?: keyof typeof TONES })[];
  until: string;
  balance: number;
  currency: string;
}

export interface PastStatement {
  id: string;
  file: string;
  account: string;
  at: string;
  lines: number;
  undone: boolean;
}

export interface Sent extends Pick<BankFile, 'currency' | 'source' | 'balance' | 'balance_on' | 'lines'> {
  account: string;
  name: string;
}

// The file goes as one text: the framework limits how many fields a request has.
const text = (statement: object) => ({ statement: JSON.stringify(statement) });

export const readStatement = (path: string, file: Sent) =>
  post<{ reading?: Reading; refused?: Refused }>(`${path}/statement/read`, text({ file }));

/** What the only line of a file may be together with others. */
export const findPool = (path: string, file: Sent) =>
  post<{ pool?: Pool; refused?: Refused }>(`${path}/statement/pool`, text({ file }));

export const saveStatement = (path: string, id: string, file: Sent, answers: Record<number, string>) =>
  post<{ id?: string; said?: Said[]; refused?: Refused }>(`${path}/statement`, text({ id, file, answers }));

export const undoStatement = (path: string, id: string) => post<{ left: Left[] }>(`${path}/statement/undo`, { id });
