// The types of internal/core/notices/view.go, as the server sends them.

export type NoticeKind =
  | 'assigned'
  | 'repeat'
  | 'status'
  | 'due'
  | 'done'
  | 'deadline'
  | 'stage'
  | 'morning'
  | 'reminder'
  | 'timer'
  | 'automation'
  | 'mention'
  | 'everyone'
  | 'reply'
  | 'comment'
  | 'client_wrote'
  | 'client_sent'
  | 'access_sent'
  | 'access_changed'
  | 'access_erased'
  | 'company_asked'
  | 'channels_changed';

/** What someone did: sdk.Change. */
export interface Said {
  who?: string;
  label: string;
  from?: string;
  to?: string;
  from_label?: string;
  to_label?: string;
  /** From and to are civil dates. */
  dates?: boolean;
  count?: number;
}

/** What waits for the person, of one kind of record. */
export interface Pile {
  texts: string;
  late: number;
  today: number;
  tomorrow: number;
  on: string;
  items: { title: string; due: string; path: string }[];
}

/** What a rule of the agency found: notices.RuleSaid. */
export interface RuleSaid {
  /** The start of the keys of its texts, or empty when its module is gone. */
  texts: string;
  name: string;
  days: number;
  count: number;
  on: string;
  /** The first ones. */
  items: { title: string; due: string; path: string; checks: string[] }[];
}

export interface Told {
  id: string;
  kind: NoticeKind;
  at: string;
  read: boolean;
  /** The start of the keys of the texts of its kind of record. */
  texts?: string;
  /** Empty when the person does not see the record any more. */
  title?: string;
  place?: string;
  path?: string;
  who: string[];
  lines: Said[];
  changes?: number;
  records?: number;
  text?: string;
  /** The start of the comment that it is about. */
  quote?: string;
  days: number;
  due?: string;
  work?: Pile[];
  /** For how long a forgotten timer ran, or nothing in an old notice. */
  hours?: number;
  rule?: RuleSaid;
  mutes: boolean;
}

/** The notices as the server sends them, for the bell and for the page. */
export interface NoticeList {
  notices: Told[];
  more: boolean;
  onlyUnread: boolean;
  /** Not the first page. */
  later: boolean;
  /** When the server read them. */
  until: string;
  unread: number;
  /** The bell offers the notifications of the browser. */
  offer?: boolean;
}
