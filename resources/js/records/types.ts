import { moduleText, type ModuleIconName, type TagColor } from '../../../web/ui-kit';
import type { Checklist } from './checklists';

// The types of sdk/resource.go, as the server sends them. A Label or a Hint is the key of a text.

export type Tone = '' | 'positive' | 'warning' | 'danger';

export interface Status {
  value: string;
  label?: string;
  /** The name that the agency gave it, in place of the label. */
  text?: string;
  icon: ModuleIconName;
  tone: Tone;
  final?: boolean;
}

export interface RecordTag {
  id: string;
  name: string;
  color: TagColor;
}

export interface Cell {
  kind: 'none' | 'text' | 'number' | 'person' | 'people' | 'client' | 'status' | 'date' | 'hours' | 'tags' | 'progress';
  text?: string;
  label?: string;
  values?: Record<string, string>;
  image?: string;
  href?: string;
  number?: number;
  days?: number;
  total?: number;
  tags?: RecordTag[];
  people?: string[];
  /** Below the value. */
  mark?: Mark;
}

export interface Option {
  value: string;
  label?: string;
  text?: string;
  detail?: string;
  hint?: string;
  group?: string;
  members?: string[];
  /** How the choice looks in a filter and in a list of choices. */
  icon?: ModuleIconName;
  tone?: Tone;
  as?: 'person' | 'client' | 'tag';
  image?: string;
  color?: TagColor;
}

/** What the server says about a kind of record. */
export interface Kind {
  /** The address of the list. */
  path: string;
  /** The start of the keys of the module's texts, such as "projects.project." */
  texts: string;
  statuses: Status[] | null;
  canWrite: boolean;
  /** The list has a button for a new record. */
  creates: boolean;
  /** A drawer creates it, and its page changes one field at a time. */
  inline: boolean;
  copiesAtOnce: boolean;
  /** "core" for the records whose other pages are not generic. */
  module: string;
  /** The changes to many records that the person may choose. */
  bulk: Bulk[];
  /** The other ways to look at the list. */
  views?: View[];
  /** The page that changes the statuses, for whoever may. */
  statusEditor?: string;
  /** Absent for whoever may not delete. Typed asks for the code of the record first. */
  deletion?: { typed: boolean };
}

/** A change to many records at once: sdk.Bulk. */
export interface Bulk {
  name: string;
  label: string;
  title: string;
  help?: string;
  button: string;
  icon: ModuleIconName;
  danger?: boolean;
  /** Offered only while a chosen record is in this state. */
  only?: string;
}

export interface Mark {
  icon?: ModuleIconName;
  label?: string;
  text?: string;
  tone?: Tone;
}

export interface Row {
  id: string;
  title: string;
  /** The client of the record, or why it has none, and what the record belongs to. */
  for?: Cell;
  within?: string;
  /** The client that the record itself is. */
  picture?: Cell;
  code?: string;
  status?: string;
  tags?: RecordTag[];
  marks?: Mark[];
  cells: Cell[];
  group?: string;
  /** The person may change it without the permission. */
  own?: boolean;
  /** The open items of its checklists. */
  pending?: number;
  state?: string;
  /** Out of use, or finished. */
  muted?: boolean;
  /** Another page in place of that of the record. */
  href?: string;
}

export type View = 'board' | 'calendar' | 'timeline';

/** A record in a view: sdk.Card. */
export interface Card extends Row {
  start?: string;
  due?: string;
  people?: string[];
  priority?: string;
  mark?: Mark;
  done?: number;
  items?: number;
}

export interface BoardGroup {
  name: string;
  title?: string;
  label?: string;
  for?: Cell;
  start?: string;
  due?: string;
}

/** What a view shows: sdk.Board. */
export interface Board {
  today: string;
  cards: Card[];
  counts?: Record<string, number>;
  undated: number;
  more: number;
  groups?: BoardGroup[];
}

/** The month or the week of the calendar that has a day. */
export interface Period {
  at: string;
  by: 'month' | 'week';
}

export interface Filter {
  name: string;
  label: string;
  options: Option[] | null;
  /** A filter of dates, without options. */
  dates?: boolean;
  late?: boolean;
  none?: string;
  value: string[] | null;
  usual?: string[];
}

export interface SavedFilter {
  id: string;
  name: string;
  values: Record<string, string[]>;
}

export interface Tab {
  name: string;
  label: string;
  count?: number;
}

export interface List {
  tabs?: Tab[];
  tab?: string;
  description?: string;
  filters: Filter[] | null;
  columns: { label: string; wide?: boolean; extra?: boolean }[] | null;
  rows: Row[];
  groups?: { name: string; label: string; count: number }[];
  more: boolean;
  total: number;
  empty: string;
  hint?: string;
  hint_values?: Record<string, number>;
}

/** A list of records, alone or in a tab of the record that they belong to. */
export interface Listing extends Kind {
  list?: List;
  search?: string;
  laterPage?: boolean;
  /** The record that the list belongs to. */
  with?: Record<string, string> | null;
  /** The name of the list, for the filters that the person saves. */
  listKey?: string;
  saved?: SavedFilter[];
  /** The open view, or none for the list. */
  view?: View;
  board?: Board;
  period?: Period;
  /** The fields of the drawer that creates a record, when the address asks for them. */
  form?: Field[];
}

export interface Field {
  name: string;
  kind:
    | 'text'
    | 'textarea'
    | 'select'
    | 'date'
    | 'hours'
    | 'tags'
    | 'people'
    | 'check'
    | 'rich'
    | 'checklists'
    | 'rows'
    | 'choices'
    | 'number'
    | 'hidden';
  label: string;
  hint?: string;
  required?: boolean;
  max?: number;
  min?: number;
  options?: Option[];
  value: string[] | null;
  leader?: string;
  within?: string;
  except?: string;
  section?: string;
  group?: string;
  half?: boolean;
  /** The field exists only with one of these values of another one. */
  when?: string;
  is?: string[];
  columns?: Field[];
}

export interface Person {
  id: string;
  name: string;
  /** The role in the agency. */
  role_name?: string;
}

export interface Entry {
  id: string;
  title?: string;
  text?: string;
  person?: string;
  label?: string;
  values?: Record<string, string>;
  from?: Cell;
  to?: Cell;
  at: string;
}

export interface Panel {
  kind: 'text' | 'people' | 'notes' | 'events' | 'numbers' | 'checklists' | 'links';
  label: string;
  hint?: string;
  empty?: string;
  text?: string;
  people?: (Person & { role?: string })[];
  candidates?: Person[];
  entries?: Entry[];
  numbers?: { label: string; value: number; tone?: Tone }[];
  done?: number;
  total?: number;
  checklists?: Checklist[];
  /** Actions of the record, absent for whoever may not run them. */
  add?: string;
  remove?: string;
}

/** The name of a choice or of a status. */
export const optionText = (option: Pick<Option, 'text' | 'label'>) => option.text ?? moduleText(option.label ?? '');
