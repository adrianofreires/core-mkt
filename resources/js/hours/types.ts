import type { Money } from '../../../web/ui-kit';

// The types of internal/core/hours, as the server sends them. Time is in minutes, and money in minor units.

/** What the person may do with the hours of the others. */
export interface HourRights {
  /** The membership of the person. */
  me: string;
  team: boolean;
  manage: boolean;
  values: boolean;
}

export interface Running {
  /** Empty while the person has not said what it is about. */
  key: string;
  id: string;
  /** Empty when the person does not see the record any more. */
  title: string;
  path: string;
  /** For how many seconds it runs, by the clock of the server. */
  for: number;
  since: string;
}

export interface Entry {
  id: string;
  member: string;
  name: string;
  key: string;
  record: string;
  title: string;
  place: string;
  whole?: string;
  day: string;
  minutes: number;
  note: string;
  billable: boolean;
  /** The time may be billable. */
  charged: boolean;
  can: boolean;
}

/** A message after a change in the hours. */
export interface Clocked {
  text: string;
  /** What a timer left, for the person to say what they did. */
  entry?: Entry;
  /** The address that brings back what was deleted. */
  undo?: string;
}

/** A record on which someone spends hours. */
export interface Subject {
  key: string;
  id: string;
  title: string;
  place?: string;
  whole?: string;
}

export interface Rate extends Money {
  from: '' | 'record' | 'group' | 'person';
  billable: boolean;
}

/** Time with the same value. */
export interface Logged {
  minutes: number;
  billable: boolean;
  rate: Money;
  person: Money;
}

export interface Worth {
  /** One total for each currency. */
  worth: Money[];
  blank: number;
  /** Without an amount when there is none. */
  rate: Money;
  above: Money;
  /** The currency of a first value. */
  start: string;
  logged: Logged[];
}

export interface HoursOf {
  key: string;
  id: string;
  spent: number;
  own: number;
  planned: number;
  parts: boolean;
  part: boolean;
  can: boolean;
  client: boolean;
  billable: boolean;
  money?: Worth;
  from?: Rate['from'];
  entries: Entry[];
  hidden: boolean;
}

export interface Total {
  id: string;
  name: string;
  href?: string;
  minutes: number;
  worth?: Money[];
}

export interface GroupHoursOf {
  key: string;
  id: string;
  spent: number;
  planned: number;
  split: number;
  client: boolean;
  money?: Worth;
  over: { title: string; href: string; spent: number; planned: number }[];
  people?: Total[];
  records: Total[];
  hidden: boolean;
}

export interface WeekOf {
  today: string;
  from: string;
  days: number[];
  /** Of the week without its holidays, and of one of its days. */
  goal: number;
  each: number;
  /** The names of those in the week, by day. */
  holidays: Record<string, string>;
}

export interface SummaryOf {
  entries: Record<string, Entry>;
  count: number;
  minutes: number;
  billable: number;
  worth?: Money[];
  blank: number;
  people?: Total[];
  clients?: Total[];
  projects?: Total[];
  week?: WeekOf;
}

export interface LoadCell {
  minutes: number;
  hidden: number;
  items: { title: string; place: string; path: string; due: string; minutes: number }[];
}

export interface LoadOf {
  today: string;
  first: string;
  at: string;
  weeks: boolean;
  /** The days of each one on which the agency works, also those that a holiday takes. */
  columns: string[][];
  /** Their names, by day. */
  holidays: Record<string, string>;
  /** How many days of a week have work. */
  days: number;
  /** The row of the work of nobody has no ID. */
  rows: { id: string; name: string; week: number; cells: LoadCell[] }[];
  out: { title: string; place: string; path: string; why: 'hours' | 'due' | 'both' | 'over'; over: number }[];
  team: boolean;
}

/** Another list that shares the page of the menu. */
export interface Page {
  path: string;
  label: string;
  /** How much is there, for a page that says it. */
  count?: number;
}
