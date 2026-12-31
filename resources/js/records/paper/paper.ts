import { isEmptyField, type Format, type PaperField, type PaperLook } from '../../../../web/ui-kit';
import type { Address } from '../../clients/types';

// The text of a record that becomes a document, as internal/core/modules/papers.go sends it.

export type Side = 'agency' | 'client' | 'witness';

/** Who signs a text: papers.Signer. */
export interface Signer {
  side: Side;
  /** The ID of who signs for a company of the agency. */
  signer: string;
  /** The ID of a contact of the client, or empty for somebody else. */
  contact: string;
  name: string;
  job: string;
  email: string;
  document: string;
}

export interface PaperSigners {
  agency: Signer[];
  client: Signer[];
  witness: Signer[];
  /** The agency has witnesses, and nobody chose who signs this one. */
  wants: boolean;
  /** Somebody of the agency signs too, whoever it is. */
  agencySigns: boolean;
  /** The company of the agency, or empty. */
  company: string;
  colleagues: { id: string; name: string; position: string; expired: boolean }[];
  contacts: { id: string; name: string; job: string; email: string; document: string; main: boolean }[];
  /** The key of the name of the document of a person, and how it is written. */
  document: string;
  format: Format | null;
}

/** The client of a text, or who is not a client yet. */
export interface Party {
  id: string;
  lead: boolean;
  kind: 'person' | 'organization';
  name: string;
  legalName: string;
  country: string;
  document: string;
  email: string;
  phone: string;
  address: Address;
  edits: boolean;
  label: string;
  format: Format | null;
}

/** What draws a text: the values, and how the documents of the agency look. */
export interface Letter {
  body: string;
  fields: PaperField[];
  look: PaperLook;
  agency: string;
  clause: string;
  /** The language of the text, which is that of the agency. */
  locale: string;
}

export interface PaperPage extends Letter {
  revision: number;
  title: string;
  code: string;
  /** The key of what the record is now. */
  state: string;
  /** Why nobody changes the text anymore. */
  locked?: string;
  signers: PaperSigners;
  client: Party | null;
  edits: boolean;
  /** The person changes the companies of the agency. */
  manages: boolean;
}

export interface Model {
  id: string;
  name: string;
  text: string;
}

export interface PaperVersion {
  revision: number;
  at: string;
  author: string;
  body: string;
}

/** What a text uses and has no value: what somebody may complete, and what the record does not have. */
export function lacking(fields: PaperField[], used: string[]) {
  const empty = fields.filter((field) => used.includes(field.name) && isEmptyField(field));

  return { missing: empty.filter(({ unused }) => !unused), unused: empty.filter(({ unused }) => unused) };
}

export async function load<T>(address: string): Promise<T> {
  const response = await fetch(address, { headers: { Accept: 'application/json' } });
  if (!response.ok) throw new Error(`The text answered ${response.status}`);

  return (await response.json()) as T;
}
