import { formatDate, moduleText, t, type MessageKey, type PaperField } from '../../../../web/ui-kit';
import type { Party, PaperSigners, Side } from '../paper/paper';
import type { Option } from '../types';

// Who signs the text of a record, as internal/core/signings/page.go sends it.

/** A step that the person may take: the constants of sdk/signing.go. */
export type Step = 'prepare' | 'sign' | 'void' | 'refuse' | 'wait' | 'reopen' | 'file';

export interface Person {
  side: Side;
  name: string;
  job?: string;
  /** The company or the client for which they sign. */
  for?: string;
  /** The day, or nothing until they sign. */
  on?: string;
  place?: string;
  /** The ID of the signature. */
  event?: string;
  /** The signatures that were a mistake. */
  voided?: Happened[];
  refused?: boolean;
}

export interface Happened {
  kind: 'signed' | 'voided' | 'refused' | 'waiting' | 'reopened';
  name?: string;
  by?: string;
  at: string;
  on?: string;
  place?: string;
  why?: string;
}

/** A text that somebody closed. */
export interface Version {
  number: number;
  sum?: string;
  until?: string;
  late?: boolean;
  by?: string;
  at: string;
  madeOn: string;
  count: number;
  people: Person[];
  refusal?: Happened;
  log: Happened[];
}

export interface Missing {
  text: boolean;
  fields: PaperField[];
  agency: boolean;
  client: boolean;
}

export interface SignedFile {
  id: string;
  name: string;
  by: string;
  at: string;
  state: 'sending' | 'checking' | 'ready' | 'refused';
}

/** Where the browser sends a PDF, before a form keeps it. */
export interface Tray {
  key: string;
  id: string;
  limit: number;
  accepts: string[];
  stored: boolean;
  scanned: boolean;
}

export interface SigningPage {
  /** What a Country Pack does not find in a text that nobody closed. They are keys of texts, and only warn. */
  unsaid?: string[];
  /** The person may read the document. */
  full: boolean;
  state: '' | 'waiting' | 'refused' | 'complete';
  steps: Step[];
  seen: number;
  stamp?: string;
  people: Person[];
  missing?: Missing;
  sides?: { signers: PaperSigners; client: Party | null; manages: boolean };
  now: Version | null;
  old: Version[];
  places: Option[];
  today: string;
  keep: number;
  files: SignedFile[];
  tray?: Tray;
}

const SIDES: Record<Side, MessageKey> = {
  agency: 'core.paper.side_agency',
  client: 'core.paper.side_client',
  witness: 'core.signing.witness',
};

/** What a person is in the document. */
export const roleOf = ({ side, job, for: whom }: Person) => [t(SIDES[side]), job, whom].filter(Boolean).join(', ');

export const lacks = ({ text, fields, agency, client }: Missing) => text || agency || client || fields.length > 0;

export const whereAndWhen = ({ place, on }: { place?: string; on?: string }) =>
  t('core.signing.place_on', { place: place ? moduleText(place) : '', date: on ? formatDate(on) : '' });

const LOG: Record<Happened['kind'], MessageKey> = {
  signed: 'core.signing.log_signed',
  voided: 'core.signing.log_voided',
  refused: 'core.signing.log_refused',
  waiting: 'core.signing.log_waiting',
  reopened: 'core.signing.log_reopened',
};

export const logText = ({ kind, by = '', name = '' }: Happened) => t(LOG[kind], { by, name });
