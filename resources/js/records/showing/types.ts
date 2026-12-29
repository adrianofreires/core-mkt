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
  /** Its address below /portal. */
  path: string;
  /** People talk to the client and send files about it. */
  files: boolean;
}

/** The texts of what a kind of record shows and keeps have one item on each line. */
export const itemsOf = (text: string) =>
  text
    .split('\n')
    .map((one) => one.trim())
    .filter(Boolean);
