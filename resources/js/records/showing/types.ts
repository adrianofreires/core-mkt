/** What the client reads of the situation of a record: sdk.PortalState. */
export type PortalState = 'waiting' | 'running' | 'done' | 'ended';

export interface ClientMessage {
  id: string;
  /** Empty for the team, where the agency does not say who works on what. */
  name: string;
  /** A contact of the client wrote it. */
  client: boolean;
  mine: boolean;
  text: string;
  at: string;
  /** Its author erased it for everyone. */
  gone?: boolean;
  /** The name of what the client sent, in place of a text. */
  file?: string;
  /** What it did to the signatures of a document: stopped them until the agency answers, or went on with the same text. */
  mark?: 'asks' | 'keeps';
}

/** Somebody who reads and writes about a document by a link of their own: showing.Writer. */
export interface Writer {
  name: string;
  /** They want another text, so that nobody signs until the team answers. */
  asks: boolean;
  /** The page of the document, their place in it, and what the person saw. */
  path: string;
  person: number;
  seen: number;
}

export interface ClientTalk {
  messages: ClientMessage[];
  /** There are others before these. */
  earlier: boolean;
  writes: boolean;
  max: number;
}

/** What the page of a record says about the portal, for the team: showing.Desk. */
export interface Desk {
  marked: boolean;
  shown: boolean;
  /** What it is inside of, when that is internal. */
  inside?: { id: string; title: string };
  insidePath?: string;
  state?: PortalState;
  parts?: number;
  seen?: number;
  /** The person may show it, hide it, and write to the client. */
  reveals: boolean;
  previews: boolean;
  /** Missing for whoever does not see the client. */
  readers: { contact: string; name: string }[] | null;
  rules: { replies: boolean; uploads: boolean; names: boolean };
  /** The custom fields that the client sees. */
  fields: string[];
  talk: ClientTalk | null;
  /** The client, for whoever sees them. */
  client?: string;
  clientName?: string;
  /** Its address below /portal. */
  path: string;
  /** People talk to the client and send files about it. */
  files: boolean;
  /** It is a document that people sign, and links are who writes about it without the portal. */
  papers: boolean;
  links: Writer[];
  /** The day on which somebody showed it, and the key of what keeps anybody from doing it now. */
  since?: string;
  why?: string;
}

/** The texts of what a kind of record shows and keeps have one item on each line. */
export const itemsOf = (text: string) =>
  text
    .split('\n')
    .map((one) => one.trim())
    .filter(Boolean);
