import {
  countryName,
  currencyText,
  moduleText,
  type Format,
  type ModuleIconName,
  type MessageValues,
  type Money,
} from '../../../web/ui-kit';
import type { Checklist } from './checklists';
import type { AskOf } from './asks/AskDrawer';
import type { AskForm, Banner, Note, Outlook, Shift, Turn } from './asks/asks';
import type { DealForm } from '../deal/deal';
import type { Following } from './extras/NoticesBox';
import type { PayOffer } from './paying/ways';
import type { PaperForm } from './paper/PaperInput';
import type { Repeating } from './repeat';
import type { Tray } from './reviews/review';

// The types of sdk/resource.go, as the server sends them. A Label or a Hint is the key of a text.

export type Tone = '' | 'positive' | 'warning' | 'danger' | 'portal';

export interface Status {
  value: string;
  label?: string;
  /** The name that the agency gave it, in place of the label. */
  text?: string;
  icon: ModuleIconName;
  tone: Tone;
  final?: boolean;
  /** It closes what was not finished. Nobody chooses it, and nothing counts it as done. */
  aside?: boolean;
}

export interface RecordTag {
  id: string;
  name: string;
  color: string;
}

/** How many of something there are, such as pieces for a channel. */
export interface Amount {
  label?: string;
  text?: string;
  icon?: ModuleIconName;
  count: number;
}

/** One part of what somebody pays: sdk.Worth. */
export interface Worth {
  label: string;
  amount: number;
  currency: string;
  /** In hundredths. */
  percent?: number;
}

export interface Cell {
  kind:
    | 'none'
    | 'text'
    | 'number'
    | 'person'
    /** Someone of a client, who is not of the team. */
    | 'contact'
    | 'people'
    | 'client'
    | 'status'
    | 'date'
    | 'moment'
    | 'amounts'
    | 'hours'
    | 'tags'
    | 'progress'
    | 'clock'
    | 'spent'
    | 'money'
    | 'rich'
    | 'link'
    | 'decimal'
    | 'period'
    | 'color'
    | 'country'
    | 'worth';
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
  amounts?: Amount[];
  worth?: Worth[];
  /** Before a text. */
  icon?: ModuleIconName;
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
  as?: 'person' | 'client' | 'tag' | 'country' | 'currency';
  image?: string;
  color?: string;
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
  /** A new record may start as a copy of another one. */
  copies: boolean;
  /** The server says what its form would do, while somebody writes. */
  looks?: boolean;
  /** The changes that need answers first, and that the person may make. */
  asks?: AskOf[];
  /** The person may close one that nobody will finish: sdk.Cancel. */
  cancels?: boolean;
  /** "core" for the records whose other pages are not generic. */
  module: string;
  /** The changes to many records that the person may choose. */
  bulk: Bulk[];
  /** The other ways to look at the list. */
  views?: View[];
  /** Its records have versions, which the team approves: sdk.Review. */
  reviews?: boolean;
  /** The page that brings records from a file, for whoever may. */
  imports?: string;
  /** Absent for whoever may not delete. Typed asks for the code of the record first. */
  deletion?: { typed: boolean };
  /** The fields of a new record that change the others: sdk.Resource. */
  refills?: string[] | null;
}

/** What someone may start with: sdk.Template. */
export interface Template {
  id: string;
  name: string;
  details?: Said[];
  colors?: string[];
  users?: string[];
}

/** A text of a module: sdk.Notice. */
export interface Said {
  key: string;
  values?: MessageValues;
}

/** Stages and tasks with days in place of dates: sdk.Plan. */
export interface Plan {
  stages: PlanStage[];
  tasks: PlanTask[];
}

export interface PlanStage {
  id: string;
  name: string;
  about: string;
  color: string;
  from: number;
  to: number;
}

export interface PlanTask {
  id: string;
  title: string;
  stage: string;
  person: string;
  minutes: number;
  due: number;
  template: string;
  details?: Said[];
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
  /** What {count} and {at} are in the label. */
  count?: number;
  at?: string;
}

/** How much of its estimate a record took. Can says that the person may spend hours on it. */
export interface TimeMark {
  spent: number;
  planned: number;
  can: boolean;
}

/** The record that a part belongs to, without an ID for whoever does not see it. */
export interface Whole {
  id?: string;
  title: string;
}

export interface Row {
  id: string;
  title: string;
  /** The client of the record, or why it has none, and what the record belongs to. */
  for?: Cell;
  within?: string;
  within_icon?: ModuleIconName;
  /** In place of within, for a part of another record of the same kind. */
  part_of?: Whole;
  parts?: Card[];
  /** The step before it in a workflow, which is still open. */
  waits?: Waits;
  /** The step that it is in: sdk.Stages. */
  stage?: RecordTag;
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
  /** Another one comes after it. */
  repeats?: boolean;
  /** The open items of its checklists. */
  pending?: number;
  comments?: number;
  /** The time that it took, in minutes, for a kind of record on which people spend hours. */
  time?: TimeMark;
  state?: string;
  /** A small image of it, for a kind with reviews. */
  cover?: string;
  /** Out of use, or finished. */
  muted?: boolean;
  /** Its client sees it, or would if what it is inside of were not internal. */
  portal?: 'shown' | 'held';
  /** Another page in place of that of the record. */
  href?: string;
  /** Nobody deletes it. */
  stays?: boolean;
  /** A question that the person may answer without opening the record. */
  turn?: Turn;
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
  /** The ID of the step before it in a workflow. */
  after?: string;
}

export interface BoardGroup {
  name: string;
  title?: string;
  label?: string;
  for?: Cell;
  start?: string;
  due?: string;
  /** That of a stage. */
  color?: string;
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
  /** The name of a custom field, in place of the label. */
  text?: string;
  /** How one without options and without dates looks. */
  kind?: 'number' | 'time' | 'text';
  /** Those of a filter of amounts, whose range ends with one, such as 100..500 EUR. */
  currencies?: string[];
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
  columns: { label: string; text?: string; wide?: boolean; extra?: boolean }[] | null;
  rows: Row[];
  groups?: { name: string; label: string; count: number }[];
  more: boolean;
  total: number;
  /** How many of them are parts of another record. */
  parts?: number;
  /** A part is inside its whole, when both pass the filters. */
  nested?: boolean;
  empty: string;
  hint?: string;
  hint_values?: Record<string, number>;
  /** What the whole list adds up to, whatever the filters are. */
  sums?: { label: string; amounts: Money[] | null; about: Said; tone?: Tone }[];
  notes?: Note[];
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
  /** Where the files of a new record wait, for a kind with reviews. */
  tray?: Tray;
}

/** The months of a price index for one record: sdk.IndexSpan. */
export interface IndexSpan {
  name: string;
  publisher: string;
  /** The start of the keys of the texts of who answers. */
  texts: string;
  from: string;
  to: string;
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
    | 'amounts'
    | 'moment'
    | 'time'
    | 'plan'
    | 'flow'
    | 'email'
    | 'phone'
    | 'link'
    | 'decimal'
    | 'period'
    | 'color'
    | 'record'
    | 'format'
    | 'money'
    | 'deal'
    | 'paper'
    | 'index'
    | 'pay_ways'
    | 'hidden'
    | 'shown';
  label: string;
  hint?: string;
  /** In a custom field, in place of the label and before the hint. */
  text?: string;
  about?: string;
  /** How many of the 12 columns of the form a custom field takes. */
  width?: number;
  /** How a number of a country is written. */
  format?: Format;
  decimals?: number;
  /** Those of an amount, with the main one first. */
  currencies?: string[];
  /** "%", "h", or the currency that the record already has. */
  unit?: string;
  /** Where the records are that the field offers. */
  source?: string;
  required?: boolean;
  max?: number;
  min?: number;
  options?: Option[];
  value: string[] | null;
  /** The ways to pay that the services of the agency offer. */
  pays?: PayOffer[];
  /** The price indices that a button searches. */
  spans?: IndexSpan[];
  leader?: string;
  within?: string;
  except?: string;
  section?: string;
  group?: string;
  half?: boolean;
  /** The field exists only with one of these values of another one. */
  when?: string;
  is?: string[];
  /** Or only while the number of that field is greater, or less, than this. */
  over?: string;
  under?: string;
  columns?: Field[];
  /** What the services of a deal need. */
  deal?: DealForm;
  /** What the text of a document needs. */
  paper?: PaperForm;
  /** The tasks that a plan offers. */
  templates?: PlanTask[];
  /** The workflows that a field offers, and the steps that show below one. */
  flows?: FlowOption[];
  steps?: FlowStep[];
  /** A change to that field starts this one again. */
  follows?: string;
  /** Stages that show below the field, with their dates. */
  stages?: Stage[];
  /** What a field without an input shows, and an action of the record that it offers. */
  shown?: Cell;
  below?: { key: string; values?: MessageValues };
  /** That of below. */
  tone?: Tone;
  button?: { label: string; action: string };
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
  /** The person did it. */
  mine?: boolean;
  label?: string;
  values?: Record<string, string>;
  from?: Cell;
  to?: Cell;
  at: string;
}

/** A record on the page of the one that it belongs to: sdk.Part. */
export interface Part extends Card {
  members: string[];
  minutes: number;
  step?: Step;
}

export interface Parts {
  list: Part[];
  minutes: number;
  /** Those that end after the whole. */
  late: number;
  due?: string;
  max: number;
  /** Absent for whoever does not choose who does a part. */
  people?: Option[];
  people_hint?: string;
  flow?: { name: string; dated: boolean; moves?: Moves };
  /** Those that the person may use, while there are no parts. */
  flows?: FlowOption[];
}

// Workflows: sdk/flow.go.

export interface Waits {
  title: string;
  people: string[];
}

export interface Step {
  waits?: Waits;
  freed?: boolean;
  back?: { person: string; why: string };
  dated?: boolean;
  /** Those that it may go back to. */
  before?: Option[];
  frees?: boolean;
}

export interface FlowStep {
  title: string;
  person: string;
  minutes: number;
  /** Working days. */
  days: number;
  who?: string;
  start?: string;
  due?: string;
}

export interface Flow {
  /** The one that it follows. Then it has steps only when they are others. */
  from?: string;
  dated: boolean;
  steps: FlowStep[];
}

export interface FlowOption {
  id: string;
  name: string;
  dated: boolean;
  steps: FlowStep[];
  ends?: string;
}

export interface Moves {
  step: string;
  day: string;
  done: boolean;
  list: { title: string; from: string; to: string }[];
  due?: string;
  ends?: string;
  /** Goes back with the decision. */
  seen: string;
}

/** A table that nobody changes: sdk.Grid. */
export interface Grid {
  columns: { label: string; wide?: boolean }[];
  rows: { cells: Cell[]; details?: { label: string; cell: Cell }[]; shifts?: Shift[]; turns?: Turn[] }[];
  foot?: { label: string; cell: Cell }[];
  open?: boolean;
}

export interface Panel {
  kind:
    | 'text'
    | 'people'
    | 'notes'
    | 'events'
    | 'numbers'
    | 'checklists'
    | 'links'
    | 'parts'
    | 'table'
    | 'ask'
    | 'outlook'
    | 'copy';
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
  parts?: Parts;
  table?: Grid;
  /** The changes that start below it, the fields of a question, and what something changes. */
  turns?: Turn[];
  ask?: AskForm;
  outlook?: Outlook;
  /** An item of a checklist may become a part. */
  splits?: boolean;
  /** The checklists that the person may add from a template. */
  templates?: Template[];
  /** The person may save a checklist as a template. */
  keeps?: boolean;
  /** Actions of the record, absent for whoever may not run them. */
  add?: string;
  remove?: string;
}

/** One step of a record: sdk.Stage. */
export interface Stage {
  id: string;
  name: string;
  about?: string;
  color: string;
  start?: string;
  due?: string;
  done: number;
  total: number;
  /** For how many days it has been over, with something open in it. */
  late?: number;
  /** What is due after it. */
  over?: number;
  /** In minutes. */
  planned: number;
  spent?: number;
}

/** The records inside another one, by stage: sdk.Stages. */
export interface Stages {
  list: Stage[];
  cards: Card[];
  more: number;
  today: string;
  start?: string;
  due?: string;
  max: number;
  can: boolean;
  quick?: string;
}

/** The name of a choice or of a status. */
export const optionText = (option: Pick<Option, 'text' | 'label' | 'as'>) =>
  option.as === 'country'
    ? countryName(option.text ?? '')
    : option.as === 'currency'
      ? currencyText(option.text ?? '')
      : (option.text ?? moduleText(option.label ?? ''));

/** The name of a field, a filter, or a column. That of a custom one is data. */
export const nameOf = ({ text, label }: { text?: string; label: string }) => text ?? moduleText(label);

/** What a custom field has on the page of a record. */
export interface CustomValue {
  name: string;
  cell: Cell;
  wide?: boolean;
}

/** What the page of a record says of its repetition and of who receives its notices. */
export interface Around {
  repeating?: Repeating;
  following?: Following;
  /** Nobody changes it anymore, or nobody deletes it. */
  locked?: boolean;
  stays?: boolean;
  /** The larger changes that the person may start. */
  turns?: Turn[];
  banners?: Banner[];
}
