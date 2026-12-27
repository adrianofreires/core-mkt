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
  | 'mention'
  | 'everyone'
  | 'reply'
  | 'comment';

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
}
