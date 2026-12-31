import type { ReactNode } from 'react';
import { Avatar, Button, SelectField, TextField, currencyText, moduleText, t } from '../../../../web/ui-kit';
import { INPUT, MUTED } from '../look';
import { StatusIcon } from '../RecordCell';
import { nameOf, optionText } from '../types';
import { byName } from '../Options';
import {
  CURRENCY,
  MAX_NAME,
  byKind,
  byRole,
  currencyOf,
  optionKey,
  statusFor,
  unique,
  type Draft,
  type Kind,
  type Match,
  type Order,
} from './convert';
import { Check, Section, TEXT_BUTTON } from './parts';
import { plain, type Table } from './read';

/** Where the rows go: into the record of the file, a new one, none, or one that exists, by its ID. */
export interface Place {
  mode: string;
  name: string;
  client: string;
}
export const NEW = 'new';
export const NONE = 'none';

interface ColumnsStepProps {
  table: Table;
  kinds: Kind[];
  kind: Kind;
  onKind: (key: string) => void;
  map: string[];
  onMap: (map: string[]) => void;
  /** Shows the columns even when all of them were recognized. */
  open: boolean;
  onOpen: () => void;
  drafts: Draft[];
  dates: { order: Order; sure: boolean; example: string };
  onOrder: (order: Order) => void;
  place: Place;
  onPlace: (place: Place) => void;
  clients: string[];
  /** What the person chose for a name of the file, by "status:" or "person:" and the name. */
  picked: Record<string, string>;
  onPick: (key: string, value: string) => void;
  personFor: (name: string) => Match;
  finished: number;
  archived: number;
  keepFinished: boolean;
  onKeepFinished: (on: boolean) => void;
  keepArchived: boolean;
  onKeepArchived: (on: boolean) => void;
  onNext: () => void;
}

/** The second step: what each column, status, and person of the file is here. */
export function ColumnsStep(props: ColumnsStepProps) {
  const { table, kind, map, drafts, dates, place, picked, onPick, onPlace } = props;
  const filled = table.headers.map((_, at) => table.rows.some((row) => row[at]));
  const known = map.filter(Boolean).length;
  const [first] = kind.fields;
  const named = map.includes(first.name);
  const unread = map.some((name, at) => !name && filled[at]);
  const shown = props.open || unread || !named;
  const into = byRole(kind, 'into');
  const fromFile = !!into && map.includes(into.name) && drafts.some((draft) => draft.into);
  const people = byKind(kind, 'people');
  const names = {
    status: unique(drafts.map((draft) => draft.status)),
    people: unique(drafts.flatMap((draft) => draft.people)),
  };
  const missing = place.mode === NEW && !!into && !fromFile && !place.name.trim();
  const customs = kind.fields.filter((field) => field.text);
  const money = customs.find((field) => field.kind === 'money' && map.includes(field.name));
  const odd = customs
    .map((field) => ({
      field,
      names: unique(
        drafts.flatMap((draft) => draft.odd.filter((one) => one.field === field.name).map((one) => one.text)),
      ),
    }))
    .filter(({ names }) => names.length > 0);
  const text = (name: string) => moduleText(`${kind.texts}${name}`);

  const choose = (column: number, name: string) => {
    const many = kind.fields.find((field) => field.name === name)?.many;
    props.onOpen();
    props.onMap(map.map((old, at) => (at === column ? name : name && !many && old === name ? '' : old)));
  };

  return (
    <div className="space-y-5">
      <div className="sm:max-w-md">
        <SelectField
          label={t('core.import.brings')}
          value={kind.key}
          onChange={(event) => props.onKind(event.target.value)}
        >
          {props.kinds.map((one) => (
            <option key={one.key} value={one.key}>
              {moduleText(`${one.texts}title`)}
            </option>
          ))}
        </SelectField>
      </div>

      <Section
        title={t('core.import.columns')}
        about={
          <>
            {t('core.import.recognized', { known, total: table.headers.length })}{' '}
            {unread && t('core.import.columns_out')}
            {!shown && (
              <button type="button" onClick={props.onOpen} className={TEXT_BUTTON}>
                {t('core.import.columns_open')}
              </button>
            )}
          </>
        }
      >
        {shown && (
          <>
            <div
              className={`hidden grid-cols-[minmax(0,12rem)_minmax(0,1fr)_14rem] gap-4 border-b border-[var(--border-subtle)] px-4 py-2 text-xs md:grid ${MUTED}`}
            >
              <span>{t('core.import.in_file')}</span>
              <span>{t('core.import.example')}</span>
              <span>{t('core.import.in_system')}</span>
            </div>
            <ul className="divide-y divide-[var(--border-subtle)]">
              {table.headers.map((name, at) => {
                const example = table.rows
                  .find((row) => row[at])
                  ?.[at].replace(/\n/g, ', ')
                  .slice(0, 200);

                return (
                  <li
                    key={at}
                    className="grid items-center gap-x-4 gap-y-1.5 px-4 py-2 md:grid-cols-[minmax(0,12rem)_minmax(0,1fr)_14rem]"
                  >
                    <bdi className="truncate text-sm font-medium" title={name}>
                      {name}
                    </bdi>
                    <span className={`truncate text-sm ${MUTED}`} title={example}>
                      {example ? <bdi>{example}</bdi> : t('core.import.empty_column')}
                    </span>
                    <select
                      aria-label={t('core.import.column_is', { name })}
                      value={map[at]}
                      onChange={(event) => choose(at, event.target.value)}
                      className={`${INPUT} w-full ${map[at] ? '' : MUTED}`}
                    >
                      <option value="">{t('core.import.skip_column')}</option>
                      {kind.fields
                        .filter((field) => !field.text)
                        .map((field) => (
                          <option key={field.name} value={field.name}>
                            {moduleText(field.label)}
                          </option>
                        ))}
                      {customs.length > 0 && (
                        <optgroup label={t('core.fields.title')}>
                          {customs.map((field) => (
                            <option key={field.name} value={field.name}>
                              {nameOf(field)}
                            </option>
                          ))}
                        </optgroup>
                      )}
                    </select>
                  </li>
                );
              })}
            </ul>
          </>
        )}
      </Section>
      {!named && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {t('core.import.name_missing', { field: moduleText(first.label) })}
        </p>
      )}

      {!dates.sure && (
        <Section title={t('core.import.dates')}>
          <div className="p-4 sm:max-w-md">
            <SelectField
              label={t('core.import.date_read', { example: dates.example })}
              hint={t('core.import.date_help')}
              value={dates.order}
              onChange={(event) => props.onOrder(event.target.value as Order)}
            >
              <option value="dmy">{t('core.import.day_first')}</option>
              <option value="mdy">{t('core.import.month_first')}</option>
            </SelectField>
          </div>
        </Section>
      )}

      {money && (money.currencies?.length ?? 0) > 1 && (
        <Section title={t('core.import.currency')}>
          <div className="p-4 sm:max-w-md">
            <SelectField
              label={t('core.money.currency')}
              hint={t('core.import.currency_help')}
              value={currencyOf(money, picked)}
              onChange={(event) => onPick(CURRENCY, event.target.value)}
            >
              {money.currencies?.map((one) => (
                <option key={one} value={one}>
                  {currencyText(one)}
                </option>
              ))}
            </SelectField>
          </div>
        </Section>
      )}

      {into && (
        <Section
          title={t('core.import.where')}
          about={fromFile && place.mode === NEW ? text('import_into_help') : undefined}
        >
          <div className="grid gap-4 p-4 sm:grid-cols-2">
            <SelectField
              label={moduleText(into.label)}
              value={place.mode}
              onChange={(event) => onPlace({ ...place, mode: event.target.value })}
            >
              <option value={NEW}>{fromFile ? text('import_into_file') : text('import_into_new')}</option>
              <option value={NONE}>{text('import_into_none')}</option>
              {kind.takers.length > 0 && (
                <optgroup label={text('import_into_existing')}>
                  {kind.takers.map((one) => (
                    <option key={one.value} value={one.value}>
                      {[optionText(one), one.detail].filter(Boolean).join(' · ')}
                    </option>
                  ))}
                </optgroup>
              )}
            </SelectField>
            {place.mode === NEW && !fromFile && (
              <TextField
                label={text('import_into_name')}
                value={place.name}
                maxLength={MAX_NAME}
                error={missing ? t('core.form.required') : undefined}
                onChange={(event) => onPlace({ ...place, name: event.target.value })}
              />
            )}
            {(place.mode === NEW || place.mode === NONE) && !drafts.some((draft) => draft.client) && (
              <SelectField
                label={
                  place.mode === NEW && fromFile
                    ? text('import_into_client')
                    : moduleText(byRole(kind, 'client')?.label ?? 'core.client.title')
                }
                value={place.client}
                onChange={(event) => onPlace({ ...place, client: event.target.value })}
              >
                <option value="">{t('core.import.no_client')}</option>
                {props.clients.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </SelectField>
            )}
          </div>
        </Section>
      )}

      {names.status.length > 0 && !!kind.statuses?.length && (
        <Section title={t('core.import.statuses')} about={t('core.import.statuses_help')}>
          <Pairs
            names={names.status}
            about={(name) =>
              moduleText(`${kind.texts}count`, { count: drafts.filter((draft) => draft.status === name).length })
            }
            value={(name) => picked[`status:${name}`] ?? statusFor(name, kind)}
            onChange={(name, value) => onPick(`status:${name}`, value)}
            options={kind.statuses.map((one) => [one.value, optionText(one)])}
            mark={(value) => {
              const status = kind.statuses?.find((one) => one.value === value);

              return status && <StatusIcon status={status} />;
            }}
          />
        </Section>
      )}

      {people && names.people.length > 0 && (
        <Section title={moduleText(people.label)} about={`${t('core.import.people_help')} ${text('import_people')}`}>
          <Pairs
            names={names.people}
            about={(name) => {
              const match = props.personFor(name);
              if (picked[`person:${name}`] !== undefined || match.sure) return '';

              return match.id ? t('core.import.person_maybe') : t('core.import.person_unknown');
            }}
            value={(name) => picked[`person:${name}`] ?? props.personFor(name).id}
            onChange={(name, value) => onPick(`person:${name}`, value)}
            options={[
              ['', t('core.import.nobody')],
              ...(people.options ?? []).map((one): [string, string] => [one.value, optionText(one)]),
            ]}
            mark={(value) => {
              const person = people.options?.find((one) => one.value === value);

              return person && <Avatar name={optionText(person)} image={person.image} team />;
            }}
          />
        </Section>
      )}

      {odd.map(({ field, names }) => (
        <Section
          key={field.name}
          title={t('core.fields.odd_options', { field: nameOf(field) })}
          about={t('core.fields.odd_options_help')}
        >
          <Pairs
            names={names}
            about={(name) =>
              moduleText(`${kind.texts}count`, {
                count: drafts.filter((draft) =>
                  draft.odd.some((one) => one.field === field.name && plain(one.text) === plain(name)),
                ).length,
              })
            }
            value={(name) => picked[optionKey(field.name, name)] ?? ''}
            onChange={(name, value) => onPick(optionKey(field.name, name), value)}
            options={[
              ['', t('core.fields.leave_empty')],
              ...byName(field.options ?? [])
                .filter((one) => one.value)
                .map((one): [string, string] => [one.value, optionText(one)]),
            ]}
          />
        </Section>
      ))}

      {(props.finished > 0 || props.archived > 0) && (
        <Section title={t('core.import.keep')}>
          <div className="space-y-1 p-3">
            {props.finished > 0 && (
              <Check checked={props.keepFinished} onChange={props.onKeepFinished}>
                {t('core.import.keep_finished', { count: props.finished })}
              </Check>
            )}
            {props.archived > 0 && (
              <Check checked={props.keepArchived} onChange={props.onKeepArchived}>
                {t('core.import.keep_archived', { count: props.archived })}
              </Check>
            )}
          </div>
        </Section>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <Button variant="primary" disabled={!named || missing} onClick={props.onNext}>
          {t('core.import.review')}
        </Button>
        <span className={`text-sm ${MUTED}`}>{t('core.import.nothing_yet')}</span>
      </div>
    </div>
  );
}

interface PairsProps {
  names: string[];
  about: (name: string) => string;
  value: (name: string) => string;
  onChange: (name: string, value: string) => void;
  options: [string, string][];
  /** Draws the choice before its name. */
  mark?: (value: string) => ReactNode;
}

/** The names of the file, each one with what it is here. */
function Pairs({ names, about, value, onChange, options, mark }: PairsProps) {
  return (
    <ul className="divide-y divide-[var(--border-subtle)]">
      {names.map((name) => (
        <li key={name} className="grid items-center gap-x-4 gap-y-1.5 px-4 py-2 md:grid-cols-[minmax(0,1fr)_17rem]">
          <span className="flex min-w-0 flex-wrap items-baseline gap-x-3 text-sm">
            <bdi className="font-medium break-words">{name}</bdi>
            <span className={MUTED}>{about(name)}</span>
          </span>
          <span className="flex items-center gap-2.5">
            {mark && <span className="flex w-7 shrink-0 justify-center">{mark(value(name))}</span>}
            <select
              aria-label={t('core.import.name_is', { name })}
              value={value(name)}
              onChange={(event) => onChange(name, event.target.value)}
              className={`${INPUT} w-full`}
            >
              {options.map(([id, text]) => (
                <option key={id} value={id}>
                  {text}
                </option>
              ))}
            </select>
          </span>
        </li>
      ))}
    </ul>
  );
}
