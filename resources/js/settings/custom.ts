import { moduleText, t } from '../../../web/ui-kit';
import type { Field, Option } from '../records/types';

export const FIELDS = '/app/settings/fields';

// The kinds of a custom field, as custom.Kinds has them, in the groups of the form.
export const GROUPS = [
  { name: 'texts', kinds: ['text', 'long', 'rich', 'email', 'phone', 'link'] },
  { name: 'numbers', kinds: ['number', 'money', 'percent', 'duration', 'rating'] },
  { name: 'dates', kinds: ['date', 'time', 'moment', 'period'] },
  { name: 'picks', kinds: ['check', 'choice', 'choices', 'color', 'country'] },
  { name: 'links', kinds: ['person', 'people', 'record'] },
] as const;

/** A number of a country, such as brazil.cnpj: the module and its format. */
type Local = `${string}.${string}`;
type Own = (typeof GROUPS)[number]['kinds'][number];
export type CustomKind = Own | Local;

/** A kind that a Country Pack brings, and the key of the name of the pack: modules.LocalKind. */
export interface LocalKind {
  kind: Local;
  group: string;
}

const isLocal = (kind: CustomKind): kind is Local => kind.includes('.');
const labelOf = (kind: Local) => kind.replace('.', '.format.');

export const kindName = (kind: CustomKind) =>
  isLocal(kind) ? moduleText(labelOf(kind)) : t(`core.fields.kind_${kind}`);
export const kindAbout = (kind: CustomKind) =>
  isLocal(kind) ? moduleText(`${labelOf(kind)}_about`) : t(`core.fields.kind_${kind}_about`);

/** The kinds for a field, in groups. One whose module is off still has its own. */
export function kindGroups(locals: LocalKind[], now: CustomKind): { name: string; kinds: CustomKind[] }[] {
  const all: LocalKind[] =
    isLocal(now) && !locals.some(({ kind }) => kind === now)
      ? [...locals, { kind: now, group: `${now.split('.')[0]}.module.name` }]
      : locals;

  return [
    ...GROUPS.map(({ name, kinds }) => ({ name: t(`core.fields.group_${name}`), kinds: [...kinds] })),
    ...[...new Set(all.map(({ group }) => group))].map((group) => ({
      name: moduleText(group),
      kinds: all.filter((one) => one.group === group).map(({ kind }) => kind),
    })),
  ];
}

/** How many of the 12 columns of the form a field may take: custom.Widths. */
export const WIDTHS = [12, 9, 8, 6, 4, 3] as const;

export interface CustomOption {
  id: string;
  name: string;
  off?: boolean;
}

/** A custom field, with how many records have a value in it and in each option: modules.FieldUse. */
export interface CustomField {
  id: string;
  key: string;
  name: string;
  kind: CustomKind;
  options: CustomOption[];
  target: string;
  currency: string;
  help: string;
  default: string[] | null;
  width: number;
  required: boolean;
  restricted: boolean;
  inList: boolean;
  /** Encrypted. Only the accesses of clients have such a field. */
  secret?: boolean;
  off: boolean;
  used: number;
  uses: Record<string, number>;
}

/** A kind of record that has custom fields. */
export interface Register {
  key: string;
  label: string;
  count: number;
  parts: boolean;
  target: boolean;
  /** It has no list, so no field is a column. */
  unlisted: boolean;
  /** Its fields may be secret. */
  secrets: boolean;
  example?: string;
}

export interface Limits {
  name: number;
  help: number;
  columns: number;
  options: number;
  fields: number;
}

/** What the server has for the default value of each kind. */
export type Samples = Partial<Record<CustomKind, Field>>;

const WIDE: CustomKind[] = ['long', 'rich', 'choices', 'people'];

export const hasOptions = (kind: CustomKind) => kind === 'choice' || kind === 'choices';
/** A long text does not fit in a column. */
export const fitsInList = (kind: CustomKind) => kind !== 'long' && kind !== 'rich';
export const widthOf = (kind: CustomKind) => (WIDE.includes(kind) ? 12 : 6);

/** Only what people write can be encrypted. */
export const canBeSecret = (kind: CustomKind) => kind === 'text' || kind === 'long';

/** What a new field of this kind starts with, in place of what does not go with it. */
export const asKind = (field: CustomField, kind: CustomKind, target: string): CustomField => ({
  ...field,
  kind,
  target: kind === 'record' ? target : '',
  default: [],
  width: widthOf(kind),
  inList: field.inList && fitsInList(kind),
  secret: field.secret && canBeSecret(kind),
});

/** Takes an option away. One that some record has goes out of use instead, and stays there. */
export const withoutOption = (field: CustomField, id: string): CustomField => ({
  ...field,
  default: (field.default ?? []).filter((one) => one !== id),
  options: field.uses[id]
    ? field.options.map((one) => (one.id === id ? { ...one, off: true } : one))
    : field.options.filter((one) => one.id !== id),
});

/** The input of the default value, or nothing for a kind that has none. */
export function defaultInput(field: CustomField, samples: Samples, text: string, about: string): Field | undefined {
  const sample = samples[field.kind];
  if (!sample) return undefined;
  const live: Option[] = field.options
    .filter((one) => !one.off && one.name.trim())
    .map((one) => ({ value: one.id, text: one.name }));

  return {
    ...sample,
    text,
    about,
    unit: field.kind === 'money' && field.currency ? field.currency : sample.unit,
    options: hasOptions(field.kind) ? [...(sample.options ?? []), ...live] : sample.options,
    value: field.default,
  };
}
