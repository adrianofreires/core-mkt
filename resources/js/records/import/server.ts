import type { Left } from '../BulkDialog';
import type { Batch } from './prepare';

export interface Refused {
  /** The position in the batch, or -1 for the whole file. */
  row: number;
  field: string;
  message: string;
}

/** How many records of a kind an import brought. Texts is the start of the keys of the kind. */
export interface Count {
  texts: string;
  path: string;
  count: number;
}

export interface Past {
  id: string;
  path: string;
  file: string;
  at: string;
  undone: boolean;
  counts: Count[];
}

export async function post<Answer>(address: string, body: unknown): Promise<Answer> {
  const response = await fetch(address, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`The import answered ${response.status}`);

  return (await response.json()) as Answer;
}

// The rows go as one text: the framework limits how many fields a request has.

/** Creates every record, or none. */
export const send = (path: string, batch: Batch) =>
  post<{ counts: Count[]; errors: Refused[] }>(`${path}/import`, { batch: JSON.stringify(batch) });

/** The positions of the rows that are already in the system. */
export const findKnown = (path: string, batch: Batch) =>
  post<{ known: number[] }>(`${path}/import/known`, { batch: JSON.stringify(batch) });

/** Who of the team has each address. */
export const findPeople = (path: string, emails: string[]) =>
  post<{ people: Record<string, string> }>(`${path}/import/people`, { emails });

/** Takes an import back. The answer has what stays, because someone changed it. */
export const undo = (path: string, id: string) => post<{ left: Left[] }>(`${path}/import/undo`, { id });
