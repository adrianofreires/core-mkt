import { useState, type ReactNode } from 'react';
import { useForm } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  Notice,
  PeopleField,
  RichField,
  RichText,
  TextField,
  formatList,
  formatMoment,
  t,
} from '../../../web/ui-kit';
import { Aside, Problem, Radio } from '../clients/pick';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, MUTED } from '../records/look';
import type { Field } from '../records/types';
import { reach, type Choice, type Choices, type For, type Row } from './manage';

export interface Writing {
  announcement: Row | null;
  /** It is only the start of a new one. */
  copy: boolean;
  custom: Field[];
}

interface WriteProps {
  writing: Writing;
  choices: Choices;
  agency: string;
  maxTitle: number;
  onClose: () => void;
}

const ALL = '/app/announcements';
/** The day after, at nine. */
const tomorrow = (now: string) => {
  const day = new Date(`${now.slice(0, 10)}T00:00:00Z`);
  day.setUTCDate(day.getUTCDate() + 1);

  return `${day.toISOString().slice(0, 10)}T09:00`;
};

/** Writes an announcement, over the list of them. */
export function Write({ writing, choices, agency, maxTitle, onClose }: WriteProps) {
  const { custom, copy } = writing;
  const old = writing.announcement;
  const id = copy ? undefined : old?.id;
  const isOut = !!id && old?.state === 'on';
  // One that comes from an old one starts again, but goes to the same people.
  const starts = !copy && old?.from ? old.from : '';
  const form = useForm({
    title: old?.title ?? '',
    html: old?.html ?? '',
    team: old ? old.team : ({ by: 'all', ids: [] } as For | null),
    clients: copy && choices.toClients ? null : (old?.clients ?? null),
    from: starts > choices.now ? starts : '',
    until: old && !copy ? old.until : choices.usual,
    loud: old?.loud ?? false,
    confirms: old?.confirms ?? false,
    byMail: old?.byMail ?? false,
    again: false,
    draft: false,
    revision: old?.revision ?? 0,
    custom: valuesOf(custom),
  });
  const { data } = form;
  const errors = form.errors as Record<string, string | undefined>;
  const [asking, setAsking] = useState(false);
  const to = reach(data, choices);
  const verb = t(
    isOut ? 'core.records.save' : data.from ? 'core.announcements.schedule' : 'core.announcements.publish',
  );
  const send = (draft: boolean) => {
    form.transform((now) => ({ ...now, draft }));
    const options = { preserveScroll: true, preserveState: true, onError: () => setAsking(false) };
    if (id) form.put(`${ALL}/${id}`, options);
    else form.post(ALL, options);
  };
  const names = to.clients.map(({ name }) => name);
  const sizes = [
    to.people > 0 && t('core.announcements.reach_people', { count: to.people }),
    to.contacts > 0 &&
      t('core.announcements.reach_contacts', {
        contacts: t('core.announcements.contacts', { count: to.contacts }),
        clients: t('core.announcements.firms', { count: names.length }),
      }),
  ].filter((text) => typeof text === 'string');
  const off = choices.toClients && !old?.clients;

  return (
    <FormDrawer
      title={t(id ? 'core.announcements.edit' : 'core.announcements.new')}
      submitLabel={verb}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() => (data.clients && !isOut && to.contacts > 0 ? setAsking(true) : send(false))}
      extra={
        !isOut && (
          <Button disabled={form.processing} onClick={() => send(true)}>
            {t('core.announcements.keep_draft')}
          </Button>
        )
      }
    >
      {(errors.conflict ?? errors.form) && <Notice tone="danger">{errors.conflict ?? errors.form}</Notice>}
      <TextField
        label={t('core.announcements.name')}
        required
        maxLength={maxTitle}
        value={data.title}
        error={errors.title}
        onChange={(event) => form.setData('title', event.target.value)}
      />
      <RichField
        label={t('core.announcements.text')}
        value={data.html}
        error={errors.html}
        onChange={(html) => form.setData('html', html)}
      />

      <Group label={t('core.announcements.whom')}>
        <CheckboxField
          label={t('core.announcements.team')}
          checked={!!data.team}
          onChange={(event) => form.setData('team', event.target.checked ? { by: 'all', ids: [] } : null)}
        />
        {data.team && (
          <Whom
            name="team"
            legend={t('core.announcements.team')}
            all={t('core.announcements.everybody')}
            kinds={{ by: 'roles', label: t('core.announcements.some_roles'), list: choices.roles }}
            names={{
              by: 'people',
              label: t('core.announcements.some_people'),
              field: t('core.announcements.people'),
              list: choices.people,
              hint: ({ role }) => choices.roles.find((one) => one.id === role)?.name,
            }}
            value={data.team}
            onChange={(team) => form.setData('team', team)}
          />
        )}
        <CheckboxField
          label={t('core.announcements.clients')}
          disabled={!!off}
          hint={t(
            choices.toClients === 'off'
              ? 'core.announcements.clients_off'
              : choices.toClients === 'scope'
                ? 'core.announcements.clients_scope'
                : 'core.announcements.clients_help',
          )}
          checked={!!data.clients}
          onChange={(event) => form.setData('clients', event.target.checked ? { by: 'all', ids: [] } : null)}
        />
        {data.clients && (
          <Whom
            name="clients"
            legend={t('core.announcements.clients')}
            all={t('core.announcements.everybody')}
            kinds={{ by: 'groups', label: t('core.announcements.some_groups'), list: choices.groups }}
            names={{
              by: 'clients',
              label: t('core.announcements.some_clients'),
              field: t('core.announcements.chosen_clients'),
              list: choices.clients,
              hint: ({ contacts = 0 }) => t('core.announcements.contacts', { count: contacts }),
            }}
            value={data.clients}
            onChange={(clients) => form.setData('clients', clients)}
          />
        )}
        <Problem>{errors.whom}</Problem>
        {!errors.whom && sizes.length > 0 && (
          <Aside>{t('core.announcements.reach', { whom: formatList(sizes) })}</Aside>
        )}
      </Group>

      <Group label={t('core.announcements.when')}>
        {isOut ? (
          <p className="text-sm">{t('core.announcements.on_since', { when: formatMoment(old.from) })}</p>
        ) : (
          <>
            <Radio
              name="from"
              label={t('core.announcements.now')}
              checked={!data.from}
              onPick={() => form.setData('from', '')}
            />
            <Radio
              name="from"
              label={t('core.announcements.later')}
              checked={!!data.from}
              onPick={() => form.setData('from', tomorrow(choices.now))}
            />
            {data.from && (
              <div className="ps-7">
                <TextField
                  type="datetime-local"
                  label={t('core.announcements.from')}
                  hint={t('core.announcements.agency_clock')}
                  value={data.from}
                  error={errors.from}
                  onChange={(event) => event.target.value && form.setData('from', event.target.value)}
                />
              </div>
            )}
          </>
        )}
        <div className="space-y-2 border-t border-[var(--border-subtle)] pt-3">
          <Radio
            name="until"
            label={t('core.announcements.until_day')}
            checked={!!data.until}
            onPick={() => form.setData('until', choices.usual)}
          />
          {data.until && (
            <div className="ps-7">
              <TextField
                type="date"
                label={t('core.announcements.last_day')}
                value={data.until}
                error={errors.until}
                onChange={(event) => event.target.value && form.setData('until', event.target.value)}
              />
            </div>
          )}
          <Radio
            name="until"
            label={t('core.announcements.until_ended')}
            checked={!data.until}
            onPick={() => form.setData('until', '')}
          />
        </div>
      </Group>

      <Group label={t('core.announcements.look')}>
        <CheckboxField
          label={t('core.announcements.loud')}
          hint={t('core.announcements.loud_help')}
          checked={data.loud}
          onChange={(event) => form.setData('loud', event.target.checked)}
        />
        <CheckboxField
          label={t('core.announcements.confirms')}
          hint={t('core.announcements.confirms_help')}
          checked={data.confirms}
          onChange={(event) => form.setData('confirms', event.target.checked)}
        />
        {!isOut && (
          <CheckboxField
            label={t('core.announcements.by_mail')}
            hint={t('core.announcements.by_mail_help')}
            checked={data.byMail}
            onChange={(event) => form.setData('byMail', event.target.checked)}
          />
        )}
      </Group>

      {custom.length > 0 && (
        <div className="grid gap-5 border-t border-[var(--border-subtle)] pt-5 text-start sm:grid-cols-2">
          <FormFields
            form={custom}
            fields={custom}
            values={data.custom}
            errors={form.errors as Record<string, string>}
            onChange={(name, value) => form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))}
          />
          <p className={`text-xs sm:col-span-2 ${MUTED}`}>{t('core.announcements.fields_help')}</p>
        </div>
      )}
      <FieldsLink kind="core.announcement" fields={custom} />

      {isOut && (
        <CheckboxField
          label={t('core.announcements.again')}
          hint={t(old.confirms ? 'core.announcements.again_confirms' : 'core.announcements.again_help')}
          checked={data.again}
          onChange={(event) => form.setData('again', event.target.checked)}
        />
      )}
      {asking && (
        <Dialog title={t('core.announcements.ask', { action: verb })} onClose={() => setAsking(false)}>
          <div className="space-y-4 text-start text-sm">
            <p>
              {t(data.from ? 'core.announcements.ask_later' : 'core.announcements.ask_now', {
                when: data.from && formatMoment(data.from),
                contacts: t('core.announcements.contacts', { count: to.contacts }),
                clients: names.length > 5 ? t('core.announcements.firms', { count: names.length }) : formatList(names),
              })}
            </p>
            <div className={`${CARD} max-h-72 space-y-3 overflow-y-auto bg-[var(--surface-subtle)] p-4`}>
              <div>
                <p className="font-medium break-words">{data.title}</p>
                <p className={`text-xs ${MUTED}`}>{agency}</p>
              </div>
              <RichText html={data.html} />
            </div>
            {data.team && <p>{t('core.announcements.ask_both')}</p>}
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="ghost" onClick={() => setAsking(false)}>
                {t('core.announcements.back_to_text')}
              </Button>
              <Button variant="primary" disabled={form.processing} onClick={() => send(false)}>
                {verb}
              </Button>
            </div>
          </div>
        </Dialog>
      )}
    </FormDrawer>
  );
}

const Group = ({ label, children }: { label: string; children: ReactNode }) => (
  <fieldset className="space-y-3 border-t border-[var(--border-subtle)] pt-5 text-start">
    <legend className="float-start mb-3 w-full text-sm font-medium">{label}</legend>
    <div className="clear-both space-y-3">{children}</div>
  </fieldset>
);

interface WhomProps {
  name: string;
  legend: string;
  all: string;
  /** Some of them by what they are, in a list to mark. */
  kinds: { by: For['by']; label: string; list: Choice[] };
  /** Some of them by name, in a list with a search. */
  names: { by: For['by']; label: string; field: string; list: Choice[]; hint: (one: Choice) => string | undefined };
  value: For;
  onChange: (to: For) => void;
}

function Whom({ name, legend, all, kinds, names, value, onChange }: WhomProps) {
  const ids = value.ids ?? [];

  return (
    <fieldset className="space-y-1 ps-7">
      <legend className="sr-only">{legend}</legend>
      <Radio name={name} label={all} checked={value.by === 'all'} onPick={() => onChange({ by: 'all', ids: [] })} />
      {kinds.list.length > 0 && (
        <Radio
          name={name}
          label={kinds.label}
          checked={value.by === kinds.by}
          onPick={() => onChange({ by: kinds.by, ids: [] })}
        />
      )}
      {value.by === kinds.by && (
        <div className="grid gap-2 ps-7 pb-3 sm:grid-cols-2">
          {kinds.list.map((one) => (
            <CheckboxField
              key={one.id}
              label={one.name}
              checked={ids.includes(one.id)}
              onChange={(event) =>
                onChange({
                  by: kinds.by,
                  ids: event.target.checked ? [...ids, one.id] : ids.filter((id) => id !== one.id),
                })
              }
            />
          ))}
        </div>
      )}
      <Radio
        name={name}
        label={names.label}
        checked={value.by === names.by}
        onPick={() => onChange({ by: names.by, ids: [] })}
      />
      {value.by === names.by && (
        <div className="ps-7 pb-3">
          <PeopleField
            label={names.field}
            choices={names.list.map((one) => ({ value: one.id, label: one.name, hint: names.hint(one) }))}
            value={ids}
            onChange={(chosen) => onChange({ by: names.by, ids: chosen })}
          />
        </div>
      )}
    </fieldset>
  );
}
