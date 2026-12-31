import { formatDate, moduleText, t, type MessageKey, type PaperField } from '../../../../web/ui-kit';
import type { Side } from '../paper/paper';
import type { Option } from '../types';

// Who signs the text of a record, as internal/core/signings/page.go sends it.

/** A step that the person may take: the constants of sdk/signing.go. */
export type Step =
  | 'prepare'
  | 'sign'
  | 'void'
  | 'refuse'
  | 'wait'
  | 'reopen'
  | 'file'
  | 'send'
  | 'move'
  | 'remind'
  | 'answer';

/** How the system knows a signature that happened in it: papers.Proof. */
export interface Proof {
  name: string;
  document?: string;
  email: string;
  code: boolean;
  secondFactor?: boolean;
  /** They were signed in to the portal, with this e-mail. */
  portal?: boolean;
  /** Somebody of the agency copied the link that they used. */
  copied?: boolean;
  phrase: string;
  sum: string;
  ip?: string;
  browser?: string;
  at: string;
}

/** What is known of somebody who signs by a link. */
export interface Track {
  email: string;
  mails: Mail[];
  count: number;
  seconds: number;
  percent: number;
  first?: string;
  last?: string;
  now?: boolean;
  /** Some days went by, and nobody opened the link. */
  quiet?: boolean;
}

export interface Mail {
  kind: 'invite' | 'reminder' | 'answer' | 'copy';
  /** Sent only means that the mail server took it. */
  state: 'waiting' | 'sent' | 'refused' | 'failed';
  at: string;
  /** When its image loaded, which is only a sign. */
  seen?: string;
}

/** How a version is on its way by links. */
export interface Links {
  at: string;
  until: string;
  order: Order;
  code: boolean;
  open: boolean;
  late?: boolean;
  visits: boolean;
  opens: boolean;
  /** A change that somebody asked for, and that waits for an answer. */
  ask?: Happened;
  askOf: number;
}

/** When the agency signs, if it does. */
export type Order = 'last' | 'all' | 'first';

/** What the form that sends a version starts with. */
export interface Send {
  /** Of each person of the version. */
  emails: string[];
  /** Who signs in the system, with their own account. */
  here: boolean[];
  until: string;
  last: string;
  code: boolean;
  max: number;
  mail: { subject: string; body: string; action: string; footnote: string };
}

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
  proof?: Proof;
  track?: Track;
  /** It is their time to sign. */
  turn?: boolean;
  here?: boolean;
  /** It is the person who looks. */
  mine?: boolean;
}

export interface Happened {
  kind: 'signed' | 'voided' | 'refused' | 'waiting' | 'reopened' | 'sent' | 'moved' | 'asked' | 'answered';
  name?: string;
  by?: string;
  /** The person did it here, by their link or signed in, and nobody told it for them. */
  link?: boolean;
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
  /** There is a PDF with the page of the signatures. */
  copy?: boolean;
  /** Nobody took it back. */
  current?: boolean;
}

export interface Missing {
  text: boolean;
  fields: PaperField[];
  agency: boolean;
  client: boolean;
  witness: boolean;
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
  state: '' | 'waiting' | 'refused' | 'complete';
  steps: Step[];
  seen: number;
  stamp?: string;
  people: Person[];
  missing?: Missing;
  now: Version | null;
  /** Every version, for a kind of record without a tab that has them. */
  past?: Version[];
  places: Option[];
  today: string;
  keep: number;
  files: SignedFile[];
  /** The key of the name of the document of a person. */
  document?: string;
  links?: Links;
  send?: Send;
  tray?: Tray;
}

const SIDES: Record<Side, MessageKey> = {
  agency: 'core.paper.side_agency',
  client: 'core.paper.side_client',
  witness: 'core.signing.witness',
};

/** What a person is in the document. */
export const roleOf = ({ side, job, for: whom }: Person) => [t(SIDES[side]), job, whom].filter(Boolean).join(', ');

export const lacks = ({ text, fields, agency, client, witness }: Missing) =>
  text || agency || client || witness || fields.length > 0;

export const whereAndWhen = ({ place, on }: { place?: string; on?: string }) =>
  t('core.signing.place_on', { place: place ? moduleText(place) : '', date: on ? formatDate(on) : '' });

const LOG: Record<Happened['kind'], MessageKey> = {
  signed: 'core.signing.log_signed',
  voided: 'core.signing.log_voided',
  refused: 'core.signing.log_refused',
  waiting: 'core.signing.log_waiting',
  reopened: 'core.signing.log_reopened',
  sent: 'core.sign.log_sent',
  moved: 'core.sign.log_moved',
  asked: 'core.sign.log_asked',
  answered: 'core.sign.log_answered',
};

/** What people did by themselves. */
const OWN: Partial<Record<Happened['kind'], MessageKey>> = {
  signed: 'core.sign.log_signed',
  refused: 'core.sign.log_refused',
};

export const logText = ({ kind, link, by = '', name = '' }: Happened) =>
  t((link && OWN[kind]) || LOG[kind], { by, name });

export const TO_SIGN = '/app/to-sign';
