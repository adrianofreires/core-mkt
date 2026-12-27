import type { Field, Option } from './types';

export type Values = Record<string, string[]>;

export const valuesOf = (fields: Field[]): Values =>
  Object.fromEntries(fields.map((field) => [field.name, field.value ?? []]));

/** The options that the other values of the form leave to a field: see Within and Except in sdk.Field. */
export function choicesOf(fields: Field[], values: Values, field: Field): Option[] {
  const options = field.options ?? [];
  const members = membersOf(fields, values, field.within);
  const taken = (field.except && values[field.except]) || [];

  return options.filter(
    ({ value }) => value === '' || ((!members || members.includes(value)) && !taken.includes(value)),
  );
}

/** Those that exist with the other values: see When in sdk.Field. */
export const shown = (fields: Field[], values: Values): Field[] =>
  fields.filter((field) => !field.when || !!field.is?.includes(values[field.when]?.[0] ?? ''));

function membersOf(fields: Field[], values: Values, name?: string): string[] | undefined {
  const other = fields.find((field) => field.name === name);
  if (!other) return undefined;
  const chosen = values[other.name] ?? [];
  if (other.kind === 'select') return other.options?.find(({ value }) => value === (chosen[0] ?? ''))?.members;

  return [...chosen, ...((other.leader && values[other.leader]) || [])];
}

/** Drops the choices that a field no longer offers, such as a person who is not in the project. */
export function settle(fields: Field[], values: Values): Values {
  const settled = { ...values };
  const offers = (field: Field, value: string) => choicesOf(fields, settled, field).some((one) => one.value === value);
  for (const field of fields) {
    if (field.kind === 'people' && (field.within || field.except)) {
      settled[field.name] = (settled[field.name] ?? []).filter((value) => offers(field, value));
    }
    // Without one that it offers, a choice goes back to none, such as the stage of another project.
    if (field.kind === 'select' && field.within && !offers(field, settled[field.name]?.[0] ?? '')) {
      settled[field.name] = [];
    }
    if (field.kind === 'rows' && field.columns?.some((column) => column.within)) {
      settled[field.name] = (settled[field.name] ?? []).map((row) =>
        encodeRow(
          rowOf(row).map((cell, at) => {
            const column = field.columns![at];

            return column.kind === 'select' && !offers(column, cell) ? '' : cell;
          }),
        ),
      );
    }
  }

  return settled;
}

// A row of a field of rows is a list of texts, as sdk.EncodeRow makes it.
export const rowOf = (value: string): string[] => JSON.parse(value) as string[];
export const encodeRow = (cells: string[]): string => JSON.stringify(cells);

export interface Section {
  name: string;
  fields: Field[];
}

/** Splits fields that are next to each other by their section or by their group. */
export function split(fields: Field[], by: 'section' | 'group'): Section[] {
  const parts: Section[] = [];
  for (const field of fields) {
    const name = field[by] ?? '';
    if (parts.at(-1)?.name === name) parts.at(-1)!.fields.push(field);
    else parts.push({ name, fields: [field] });
  }

  return parts;
}
