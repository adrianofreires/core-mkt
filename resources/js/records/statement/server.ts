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
  alike?: string;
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

export const saveStatement = (path: string, id: string, file: Sent, answers: Record<number, string>) =>
  post<{ id?: string; said?: Said[]; refused?: Refused }>(`${path}/statement`, text({ id, file, answers }));

export const undoStatement = (path: string, id: string) => post<{ left: Left[] }>(`${path}/statement/undo`, { id });
