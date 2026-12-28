import { formatDate } from '../../../web/ui-kit';
import type { CustomValue, Field } from '../records/types';

export type AccessKind = 'social' | 'ads' | 'site' | 'hosting' | 'domain' | 'email' | 'server' | 'other';
export type Way = 'password' | 'invitation';

export interface Viewer {
  id: string;
  name: string;
}

/** How the agency enters an account of a client. It never has a secret: accesses.Access. */
export interface Access {
  id: string;
  name: string;
  kind: AccessKind;
  way: Way;
  url: string;
  host: string;
  /** 0 without one. */
  port: number;
  username: string;
  holder: string;
  secondFactor: string;
  onlySome: boolean;
  people: Viewer[];
  /** When the password came. */
  since: string | null;
  /** The secrets that it has: "password", "note", and the IDs of custom fields. */
  kept: string[];
  /** Who knows the password and may no longer see it. */
  exposed: string[];
  custom: CustomValue[];
}

/** An encrypted custom field. */
export interface SecretField {
  id: string;
  name: string;
  help: string;
  long: boolean;
  required: boolean;
  width: number;
}

export interface EditingAccess {
  /** Null for a new one. */
  access: Access | null;
  custom: Field[];
  secrets: SecretField[];
  viewers: Viewer[];
  kinds: AccessKind[];
  /** The membership of the person. */
  me: string;
}

export interface Revealed {
  password: string;
  note: string;
  fields: { name: string; value: string }[];
}

/** A line of the record: accesses.Line. */
export interface Line {
  id: string;
  at: string;
  person: string;
  deed: 'stored' | 'changed' | 'password_changed' | 'audience_changed' | 'seen' | 'copied' | 'deleted';
  access: string;
  client: string;
  clientName: string;
  gone: boolean;
}

/** The day when a password came, where the person is. */
export const passwordDay = (since: string, timeZone: string) =>
  formatDate(new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date(since)));

/** What the server refused, by the names of its errors, such as "identity". */
export class Refused extends Error {
  constructor(public errors: Record<string, unknown>) {
    super(Object.keys(errors).join());
  }
}

/** Asks for the password of an access. The server records it before it answers. */
export async function reveal(address: string, copy: boolean): Promise<Revealed> {
  const response = await fetch(`${address}/reveal`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ copy }),
  });
  if (response.status === 422)
    throw new Refused(((await response.json()) as { errors: Record<string, unknown> }).errors);
  if (!response.ok) throw new Error(`The vault answered ${response.status}`);

  return (await response.json()) as Revealed;
}

/**
 * Puts on the clipboard a text that is still on its way. Safari only lets a page copy within the click, so the clipboard
 * receives the promise. It answers false when the browser refuses, and throws when the text does not come.
 */
export async function copyWhenReady(coming: Promise<string>): Promise<boolean> {
  let written: Promise<void> | undefined;
  if (typeof ClipboardItem !== 'undefined' && typeof navigator.clipboard?.write === 'function') {
    try {
      const blob = coming.then((text) => new Blob([text], { type: 'text/plain' }));
      blob.catch(() => {}); // It fails below too.
      written = navigator.clipboard.write([new ClipboardItem({ 'text/plain': blob })]);
      written.catch(() => {});
    } catch {
      written = undefined; // An older browser wants the text itself.
    }
  }
  const text = await coming;
  try {
    await (written ?? navigator.clipboard.writeText(text));

    return true;
  } catch {
    return navigator.clipboard
      ? navigator.clipboard.writeText(text).then(
          () => true,
          () => false,
        )
      : false;
  }
}

// Without the letters and digits that look alike.
const LETTERS = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789-_!';
const LENGTH = 20;

// What many services ask for.
const KINDS = [/[a-z]/, /[A-Z]/, /[0-9]/, /[-_!]/];

/** A password that nobody guesses, and that services accept. */
export function strongPassword(): string {
  // A remainder would make the first letters more common than the last ones.
  const even = 256 - (256 % LETTERS.length);
  let password = '';
  while (password.length < LENGTH) {
    for (const byte of crypto.getRandomValues(new Uint8Array(LENGTH))) {
      if (byte < even && password.length < LENGTH) password += LETTERS[byte % LETTERS.length];
    }
  }

  return KINDS.every((kind) => kind.test(password)) ? password : strongPassword();
}
