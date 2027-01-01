import type { Field, Flow, Option } from './types';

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
export const shown = (fields: Field[], values: Values): Field[] => {
  const exists = (field: Field): boolean => {
    if (!field.when) return true;
    const parent = fields.find(({ name }) => name === field.when);
    // The choice about a difference that is gone stays in the form.
    if ((parent?.over || parent?.under) && !exists(parent)) return false;
    const value = values[field.when]?.[0] ?? '';
    if (field.over || field.under) {
      const number = value === '' ? NaN : Number(value);

      return field.over ? number > Number(field.over) : number < Number(field.under);
    }
    if (!field.is) return value !== '';
    const flow = value && parent?.kind === 'flow';

    return !!field.is?.includes(flow ? ((JSON.parse(value) as Flow).from ?? '') : value);
  };

  return fields.filter((field) => exists(field));
};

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

/**
 * The values after one field changed the others, such as a template: what the person has not touched follows the
 * new form, and what they wrote stays. A row is the same one while its last cell is, as in the first tasks of a
 * project. changed is the field that did it: another one that follows it starts again.
 */
export function refill(before: Field[], after: Field[], values: Values, chosen: string[], changed?: string): Values {
  const old = valuesOf(before);
  const next = { ...values };
  for (const { name, kind, value, follows } of after) {
    const fresh = value ?? [];
    if (follows && follows === changed) {
      next[name] = fresh;
      continue;
    }
    if (chosen.includes(name)) continue;
    if (!(name in values) || same(values[name], old[name])) next[name] = fresh;
    else if (kind === 'rows') next[name] = refillRows(old[name] ?? [], fresh, values[name]);
  }

  return next;
}

/** A field without a value may have an empty one. */
const same = (a: string[] = [], b: string[] = []) =>
  JSON.stringify(a.filter(Boolean)) === JSON.stringify(b.filter(Boolean));

function refillRows(before: string[], after: string[], now: string[]): string[] {
  const idOf = (row: string[]) => row.at(-1) ?? '';
  const find = (rows: string[], id: string) => rows.map(rowOf).find((row) => id && idOf(row) === id);
  const kept = now.map(rowOf).flatMap((row) => {
    const old = find(before, idOf(row));
    const fresh = find(after, idOf(row));
    if (!old) return [row];

    return fresh ? [row.map((cell, at) => (cell === old[at] ? fresh[at] : cell))] : [];
  });
  // Those that the person took away do not come back.
  const added = after.map(rowOf).filter((row) => !find(before, idOf(row)) && !find(now, idOf(row)));

  return [...kept, ...added].map(encodeRow);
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
