import { useEffect, useRef, useState } from 'react';
import type { Tone, Cell, Field, Said } from '../types';
import { shown, type Values } from '../fields';

// Changes that need answers first: sdk/ask.go.

/** What some answers would do, before anybody saves them. */
export interface Outlook {
  shifts?: Shift[];
  empty?: string;
  notes?: Note[];
  /** A box to check before the change. */
  confirm?: string;
  /** The answers are not enough yet, or not possible. */
  blocked?: boolean;
}

/** One value now and another after. Without from it is only a value. */
export interface Shift {
  label?: string;
  text?: string;
  about?: string;
  from?: Cell;
  to?: Cell;
  strong?: boolean;
}

export interface Note extends Said {
  tone?: Tone;
}

export interface AskForm {
  about?: Said[];
  fields: Field[] | null;
}

/** A question about the record, or the page of another record. */
export interface Turn {
  ask?: string;
  label: string;
  about?: string;
  href?: string;
  /** Answers that the person does not see. */
  with?: Record<string, string>;
  /** Without asking anything. */
  now?: boolean;
  /** Where a question of another record is. */
  other?: { address: string; texts: string; danger?: boolean; looks?: boolean };
}

export interface Banner extends Note {
  turns?: Turn[];
}

/** What nobody can see beside its field, such as that somebody else changed the record meanwhile. */
export function outOfSight(fields: Field[], values: Values, errors: Partial<Record<string, string>>): string[] {
  const visible = shown(fields, values).filter((field) => field.kind !== 'hidden');

  return Object.entries(errors).flatMap(([name, text]) =>
    text && !visible.some((field) => field.name === name) ? [text] : [],
  );
}

/** Asks the server what the values would do, a moment after the last change to them. */
export function useLook(address: string | undefined, values: Values): { seen?: Outlook; failed: boolean } {
  const [seen, setSeen] = useState<Outlook>();
  const [failed, setFailed] = useState(false);
  const first = useRef(true);
  const sent = JSON.stringify({ values });

  useEffect(() => {
    if (!address) return;
    const gone = new AbortController();
    const timer = setTimeout(
      () => {
        fetch(address, {
          method: 'POST',
          headers: { 'content-type': 'application/json', Accept: 'application/json' },
          body: sent,
          signal: gone.signal,
        })
          .then((answer) => {
            if (!answer.ok) throw new Error(`The question answered ${answer.status}`);

            return answer.json() as Promise<Outlook>;
          })
          .then((now) => {
            setSeen(now);
            setFailed(false);
          })
          .catch(() => !gone.signal.aborted && setFailed(true));
      },
      first.current ? 0 : 250,
    );
    first.current = false;

    return () => {
      clearTimeout(timer);
      gone.abort();
    };
  }, [address, sent]);

  return { seen, failed };
}
