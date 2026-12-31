import { useState, type ReactNode } from 'react';
import {
  Avatar,
  Button,
  IconButton,
  IconX,
  ModuleIcon,
  Notice,
  Tag,
  TextField,
  formatDate,
  formatList,
  formatMoment,
  formatNumber,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { rowOf } from '../fields';
import { MUTED } from '../look';
import { optionText } from '../types';
import { decimalText } from '../numbers';
import { StatusIcon, periodText } from '../RecordCell';
import { byKind, type ImportField, type Kind, type Wrong } from './convert';
import { Check, Section, TEXT_BUTTON } from './parts';
import type { Ready } from './prepare';
import { plain, type Table } from './read';

/** How many rows of each group are on the screen. */
const SHOWN = 50;
/** How much of a long text a line has. */
const SAMPLE = 80;

interface ReviewStepProps {
  table: Table;
  kind: Kind;
  /** What is about to enter, without the rows with something wrong and those that already exist. */
  going: Ready[];
  broken: { row: Ready; wrong: Wrong[] }[];
  known: Ready[];
  again: boolean;
  onAgain: (on: boolean) => void;
  sum: string;
  notes: ReactNode[];
  fixes: Record<string, string>;
  onFix: (key: string, value: string) => void;
  out: number;
  onOut: (rows: number[]) => void;
  onAllBack: () => void;
  /** The server is looking for what already exists. */
  checking: boolean;
  busy: boolean;
  failed: string;
  onSend: () => void;
}

/** The third step: what is wrong, what exists, and what is about to enter. */
export function ReviewStep(props: ReviewStepProps) {
  const { table, kind, going, broken, known, fixes, onOut } = props;
  const count = (rows: number) => moduleText(`${kind.texts}count`, { count: rows });
  const groups = new Map<string, Ready[]>();
  const tops = going.filter((row) => row.whole < 0);
  for (const row of tops) {
    const key = row.into ? row.into.id || plain(row.into.name) : '';
    groups.set(key, [...(groups.get(key) ?? []), row]);
  }

  return (
    <div className="space-y-5">
      {broken.length > 0 && (
        <Section title={t('core.import.broken', { count: broken.length })} about={t('core.import.broken_help')}>
          <ul className="divide-y divide-[var(--border-subtle)]">
            {broken.slice(0, SHOWN).map(({ row, wrong }) => (
              <li key={row.at} className="space-y-2 px-4 py-3">
                <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
                  <p className="min-w-0 text-sm">
                    <bdi className="font-medium break-words">{row.name || t('core.import.no_name')}</bdi>{' '}
                    <span className={`tabular-nums ${MUTED}`}>{t('core.import.line', { number: row.line })}</span>
                  </p>
                  <button type="button" onClick={() => onOut([row.at])} className={`${TEXT_BUTTON} ${MUTED}`}>
                    {t('core.import.leave_out')}
                  </button>
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  {wrong.map((one, index) =>
                    one.column < 0 ? (
                      <p key={index} className="text-sm text-[var(--status-danger)]">
                        {one.text}
                      </p>
                    ) : (
                      <Fix
                        key={index}
                        label={table.headers[one.column]}
                        error={one.text}
                        value={fixes[`${row.at}:${one.column}`] ?? table.rows[row.at][one.column]}
                        onChange={(value) => props.onFix(`${row.at}:${one.column}`, value)}
                      />
                    ),
                  )}
                </div>
              </li>
            ))}
          </ul>
          {broken.length > 1 && (
            <div className="border-t border-[var(--border-subtle)] px-4 py-3">
              <button
                type="button"
                onClick={() => onOut(broken.map((one) => one.row.at))}
                className={`${TEXT_BUTTON} ${MUTED}`}
              >
                {t('core.import.leave_all_out', { count: broken.length })}
              </button>
            </div>
          )}
        </Section>
      )}

      {known.length > 0 && (
        <Section
          title={t('core.import.known', { count: known.length, records: count(known.length) })}
          about={
            <>
              <bdi>{formatList(known.slice(0, 3).map((row) => row.name))}</bdi>
              {known.length > 3 && `, ${t('core.bulk.and_more', { count: known.length - 3 })}`}
            </>
          }
        >
          <div className="p-3">
            <Check checked={props.again} onChange={props.onAgain}>
              {t('core.import.create_again')}
            </Check>
          </div>
        </Section>
      )}

      <Section title={t('core.import.will_create')} about={props.sum || undefined}>
        {props.notes.length > 0 && (
          <ul className={`list-disc space-y-1 border-b border-[var(--border-subtle)] py-3 ps-8 pe-4 text-sm ${MUTED}`}>
            {props.notes.map((note, at) => (
              <li key={at}>{note}</li>
            ))}
          </ul>
        )}
        {[...groups].map(([key, rows]) => (
          <div key={key}>
            {kind.into && <Group kind={kind} rows={rows} />}
            <ul className="divide-y divide-[var(--border-subtle)]">
              {rows.slice(0, SHOWN).map((row) => (
                <Line
                  key={row.at}
                  row={row}
                  kind={kind}
                  parts={going.filter((one) => one.whole === row.at)}
                  onOut={onOut}
                />
              ))}
            </ul>
            {rows.length > SHOWN && (
              <p className={`px-4 py-3 text-sm ${MUTED}`}>
                {t('core.import.more', { count: formatNumber(rows.length - SHOWN), shown: SHOWN })}
              </p>
            )}
          </div>
        ))}
        {!going.length && <p className={`px-4 py-6 text-sm ${MUTED}`}>{t('core.import.nothing')}</p>}
      </Section>

      {props.out > 0 && (
        <p className={`text-sm ${MUTED}`}>
          {t('core.import.out', { count: props.out })}{' '}
          <button type="button" onClick={props.onAllBack} className={TEXT_BUTTON}>
            {t('core.import.bring_back')}
          </button>
        </p>
      )}
      {props.failed && <Notice tone="danger">{props.failed}</Notice>}
      <div className="flex flex-wrap items-center gap-3">
        <Button
          variant="primary"
          disabled={!going.length || broken.length > 0 || props.busy || props.checking}
          onClick={props.onSend}
        >
          {props.busy
            ? t('core.import.importing')
            : going.length
              ? t('core.import.import_records', { records: count(going.length) })
              : t('core.import.open')}
        </Button>
        <span role="status" className={`text-sm ${MUTED}`}>
          {props.checking
            ? t('core.import.checking')
            : broken.length
              ? t('core.import.left_to_fix', { count: broken.length })
              : going.length
                ? t('core.import.at_once')
                : t('core.import.nothing_new')}
        </span>
      </div>
    </div>
  );
}

/** The record that takes the rows below it. */
function Group({ kind, rows }: { kind: Kind; rows: Ready[] }) {
  const { into } = rows[0];
  const taker = into && kind.takers.find((one) => one.value === into.id);
  const about = taker
    ? [t('core.import.exists'), taker.detail]
    : [t('core.import.is_new'), into?.client || t('core.import.internal')];

  return (
    <div className="flex flex-wrap items-center gap-x-2.5 bg-[var(--surface-subtle)] px-4 py-2 text-sm">
      <ModuleIcon name="folder" className="size-4" />
      <bdi className="font-medium break-words">
        {taker ? optionText(taker) : (into?.name ?? moduleText(`${kind.texts}import_into_none`))}
      </bdi>
      {into && <span className={MUTED}>{about.filter(Boolean).join(', ')}</span>}
      <span className={`ms-auto tabular-nums ${MUTED}`}>{formatNumber(rows.length)}</span>
    </div>
  );
}

/** The value of a custom field, as the person will see it. */
function customText(field: ImportField, values: string[]): string {
  const [value] = values;
  switch (field.kind) {
    case 'select':
    case 'choices':
      return formatList((field.options ?? []).filter((one) => values.includes(one.value)).map(optionText));
    case 'date':
      return formatDate(value);
    case 'moment':
      return formatMoment(value);
    case 'period':
      return periodText(value);
    case 'money': {
      const [number, currency] = value.split(' ');

      return `${currency} ${decimalText(number)}`;
    }
    case 'decimal':
      return `${decimalText(value)}${field.unit === '%' ? '%' : field.unit ? ` ${field.unit}` : ''}`;
    case 'rich':
      return value
        .replace(/<[^>]+>/g, ' ')
        .trim()
        .slice(0, SAMPLE);
    default:
      return value.slice(0, SAMPLE);
  }
}

interface LineProps {
  row: Ready;
  kind: Kind;
  parts: Ready[];
  onOut: (rows: number[]) => void;
}

function Line({ row, kind, parts, onOut }: LineProps) {
  const status = kind.statuses?.find((one) => one.value === row.status) ?? (kind.parts > 0 ? kind.statuses?.[0] : null);
  const items = row.lists.reduce((sum, list) => sum + list.items.length, 0);
  const people = byKind(kind, 'people')?.options?.filter((one) => row.people.includes(one.value)) ?? [];
  const facts = kind.fields.flatMap((field): string[] => {
    const value = row.values[field.name]?.[0];
    if (field === kind.fields[0] || !value) return [];
    if (field.text) return [`${field.text}: ${customText(field, row.values[field.name])}`];
    switch (field.kind) {
      case 'date':
        return [`${moduleText(field.label)} ${formatDate(value)}`];
      case 'hours':
        return [t('core.import.hours', { hours: formatNumber(Number(value)) })];
      case 'select': {
        const option = field.options?.find((one) => one.value === value);

        return option && value !== 'normal' ? [`${moduleText(field.label)} ${optionText(option)}`] : [];
      }
      case 'amounts':
        return (row.values[field.name] ?? []).map((one) => {
          const [option, count] = rowOf(one);
          const found = field.options?.find((other) => other.value === option);

          return `${found ? optionText(found) : ''}: ${formatNumber(Number(count))}`;
        });
      case 'text':
        return [value];
      default:
        return [];
    }
  });
  if (!kind.into && row.client) facts.unshift(row.client);
  if (kind.into && !row.into && row.client) facts.unshift(row.client);
  if (items) facts.push(t('core.import.items', { count: items }));
  if (row.notes.length) facts.push(t('core.import.with_note'));

  return (
    <li className="px-4 py-2.5">
      <div className="flex items-start gap-3">
        {status && (
          <span title={optionText(status)} className="mt-0.5">
            <StatusIcon status={status} />
            <span className="sr-only">{optionText(status)}</span>
          </span>
        )}
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium break-words">
            <bdi>{row.name}</bdi>
          </p>
          <p className={`mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs tabular-nums ${MUTED}`}>
            {facts.length > 0 && <span className="break-words">{facts.join(' · ')}</span>}
            {(row.values.tags ?? []).map((tag) => (
              <Tag key={tag} name={tag} />
            ))}
          </p>
        </div>
        {people.length > 0 && (
          <span title={formatList(people.map(optionText))} className="flex -space-x-1">
            {people.slice(0, 4).map((one) => (
              <Avatar key={one.value} name={optionText(one)} image={one.image} team />
            ))}
            <span className="sr-only">{formatList(people.map(optionText))}</span>
          </span>
        )}
        <IconButton label={t('core.import.leave_one_out', { name: row.name })} onClick={() => onOut([row.at])}>
          <IconX className="size-4" />
        </IconButton>
      </div>
      {parts.length > 0 && (
        <ul className="mt-1 ms-2 border-s border-[var(--border-subtle)]">
          {parts.map((part) => (
            <Line key={part.at} row={part} kind={kind} parts={[]} onOut={onOut} />
          ))}
        </ul>
      )}
    </li>
  );
}

interface FixProps {
  label: string;
  error: string;
  value: string;
  onChange: (value: string) => void;
}

/** Saves when the person leaves the field, so that the row does not go away while they type. */
function Fix({ label, error, value, onChange }: FixProps) {
  const [text, setText] = useState(value);
  const save = () => text !== value && onChange(text);

  return (
    <TextField
      label={label}
      error={error}
      value={text}
      onChange={(event) => setText(event.target.value)}
      onBlur={save}
      onKeyDown={(event) => event.key === 'Enter' && save()}
    />
  );
}
