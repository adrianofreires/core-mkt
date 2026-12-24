import { moduleText, type ModuleIconName, type TagColor } from '../../../web/ui-kit';
import type { Checklist } from './checklists';

// The types of sdk/resource.go, as the server sends them. A Label or a Hint is the key of a text.

export type Tone = '' | 'positive' | 'warning' | 'danger';

export interface Status {
  value: string;
  label: string;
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
  kind: 'none' | 'text' | 'person' | 'people' | 'client' | 'status' | 'date' | 'hours' | 'tags' | 'progress';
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
}

export interface Option {
  value: string;
  label?: string;
  text?: string;
  detail?: string;
  hint?: string;
  group?: string;
  members?: string[];
}

/** What the server says about a kind of record. */
export interface Kind {
  /** The address of the list. */
  path: string;
  /** The start of the keys of the module's texts, such as "projects.project." */
  texts: string;
  statuses: Status[] | null;
  canWrite: boolean;
  /** A drawer creates it, and its page changes one field at a time. */
  inline: boolean;
  copiesAtOnce: boolean;
  /** Absent for whoever may not delete. Typed asks for the code of the record first. */
  deletion?: { typed: boolean };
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
  filters: { name: string; label: string; options?: Option[]; value: string }[] | null;
  columns: { label: string; wide?: boolean; extra?: boolean }[] | null;
  rows: Row[];
  groups?: { name: string; label: string; count: number }[];
  more: boolean;
  empty: string;
  hint?: string;
  hint_values?: Record<string, number>;
}

/** A list of records, alone or in a tab of the record that they belong to. */
export interface Listing extends Kind {
  list?: List;
  search?: string;
  laterPage?: boolean;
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
    | 'hidden';
  label: string;
  hint?: string;
  required?: boolean;
  max?: number;
  options?: Option[];
  value: string[] | null;
  leader?: string;
  within?: string;
  except?: string;
  section?: string;
  group?: string;
  half?: boolean;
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

export const optionText = (option: Option) => option.text ?? moduleText(option.label ?? '');
