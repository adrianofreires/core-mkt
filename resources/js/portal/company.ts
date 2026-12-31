import type { Pack } from '../clients/country';
import type { Address } from '../clients/types';
import type { Cell, Field } from '../records/types';
import { moduleText } from '../../../web/ui-kit';

// The data of a company as its contacts and the team read it: internal/core/corrections.

export interface CompanyField {
  /** The field, or the input of a custom one. */
  name: string;
  /** The key of a text, except in a custom field, which has a title. */
  label?: string;
  title?: string;
  cell: Cell;
  /** What the client asked for, when it is not so yet. */
  wanted?: Cell;
}

export type TextName = 'name' | 'legalName' | 'document' | 'email' | 'phone' | 'website' | keyof Address;

export interface Company {
  fields: CompanyField[];
  form: {
    /** A person has no legal name. */
    values: Partial<Record<TextName, string>>;
    custom: Field[];
    pack: Omit<Pack, 'lookups' | 'identityCard'> | null;
  };
  seen: string;
  asked: { id: string; by: string; yours: boolean; at: string; note: string; count: number } | null;
  answer: { at: string; took: string[]; kept: { name: string; why: string }[] } | null;
  checked: Checked | null;
}

/** Who confirmed the data as it is now. */
export interface Checked {
  by: string;
  at: string;
}

/** A request that waits for the team. */
export interface Correction {
  id: string;
  by: string;
  at: string;
  note: string;
  fields: CompanyField[];
}

export const labelOf = ({ label, title }: Pick<CompanyField, 'label' | 'title'>) => title ?? moduleText(label ?? '');

/** The names of these fields. One that no longer exists has none. */
export const labelsOf = (names: string[], fields: CompanyField[]) =>
  names.flatMap((name) => fields.filter((field) => field.name === name).map(labelOf));

/** What is not as it was. Only that goes to the server, so that nobody asks to undo what the agency changed meanwhile. */
export function changesOf<T>(was: Record<string, T>, now: Record<string, T>): Record<string, T> {
  const plain = (value: T) => (typeof value === 'string' ? value.trim() : JSON.stringify(value));

  return Object.fromEntries(Object.entries(now).filter(([name, value]) => plain(value) !== plain(was[name] as T)));
}
