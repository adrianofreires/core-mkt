import { useState, type ReactNode } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Button, Dialog, IconLock, Notice, SelectField, TextAreaField, TextField, t } from '../../../web/ui-kit';
import { Aside, Problem, Radio, Radios, Shown } from '../clients/pick';
import { passwordDay, type AccessKind, type SecretField, type Way } from '../clients/vault';
import type { useIdentityCheck } from '../components/IdentityCheck';
import type { PortalProps } from '../layouts/PortalLayout';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, MUTED, WEB } from '../records/look';
import { nameOf, type CustomValue, type Field } from '../records/types';
import { PORTAL_ACCESSES } from './look';

type Attempt = ReturnType<typeof useIdentityCheck>['attempt'];

/** An access as its client sees it: accesses.OutAccess. It never has a secret. */
export interface OutAccess {
  id: string;
  name: string;
  kind: AccessKind;
  url: string;
  way: Way;
  /** Only a part of it. */
  username: string;
  /** The agency has it now. */
  kept: boolean;
  since: string | null;
  by: '' | 'you' | 'contact' | 'agency';
  byName: string;
  ask: { what: 'send' | 'change'; note: string; at: string } | null;
  custom: CustomValue[];
}

/** What the forms need: accesses.OutForm. */
export interface OutForm {
  kinds: AccessKind[];
  /** The account that the client invites, or empty. */
  invite: string;
  /** By the ID of what the agency asked for, and that of a new one without any. */
  custom: Record<string, Field[]>;
  secrets: SecretField[];
}

const short = (url: string) => url.replace(/^https?:\/\/(www\.)?/, '').replace(/\/$/, '');

/** Which account it is. */
export function Which({ access }: { access: OutAccess }) {
  const parts = [
    t(`core.access.kind_${access.kind}`),
    ...(access.url ? [<bdi dir="ltr">{short(access.url)}</bdi>] : []),
    ...(access.username ? [<bdi dir="ltr">{access.username}</bdi>] : []),
  ];

  return (
    <p className={`text-[13px] break-words ${MUTED}`}>
      {parts.map((part, at) => (
        <span key={at}>
          {at > 0 && ' · '}
          {part}
        </span>
      ))}
    </p>
  );
}

/** Who sent it, and when. */
export function sentBy(access: OutAccess, timeZone: string): string {
  const by = access.by || 'agency';
  if (access.way === 'invitation') return t('core.access.way_invitation');

  return t(`core.portal_accesses.by_${by}`, {
    name: access.byName,
    date: access.since ? passwordDay(access.since, timeZone) : '',
  });
}

/** What the agency waits for. */
export function Asks({ list, action }: { list: OutAccess[]; action: (access: OutAccess, label: string) => ReactNode }) {
  const { timeZone } = usePage<PortalProps>().props.user;

  return (
    <ul className="space-y-3">
      {list.map((access) => {
        const { what, note, at } = access.ask!;

        return (
          <li key={access.id} className={`${CARD} flex flex-wrap items-center gap-x-6 gap-y-4 p-5`}>
            <div className="min-w-0 basis-72 grow text-start text-sm">
              <h3 className="font-medium break-words">
                {what === 'send' ? (
                  <bdi>{access.name}</bdi>
                ) : (
                  t('core.portal_accesses.change_of', { name: access.name })
                )}
              </h3>
              {note && <p className="mt-1 break-words whitespace-pre-line">{note}</p>}
              <p className={`mt-1.5 text-xs tabular-nums ${MUTED}`}>
                {t('core.portal_accesses.asked_on', { date: passwordDay(at, timeZone) })}
              </p>
            </div>
            {action(access, t(what === 'send' ? 'core.portal_accesses.send_action' : 'core.portal_accesses.change'))}
          </li>
        );
      })}
    </ul>
  );
}

/** Whoever has only a password sets up a second factor first. The server refuses them too. */
export function Protect({ attempt, onClose }: { attempt: Attempt; onClose: () => void }) {
  return (
    <Dialog title={t('core.portal_accesses.protect_title')} onClose={onClose}>
      <div className="space-y-3 text-start text-sm">
        <p>{t('core.portal_accesses.protect_why')}</p>
        <p>{t('core.portal_accesses.protect_how')}</p>
        <div className="flex flex-wrap justify-end gap-2 pt-2">
          <Button onClick={onClose}>{t('core.portal_accesses.protect_later')}</Button>
          <Button
            variant="primary"
            onClick={() => {
              onClose();
              attempt((onError) => router.post(`${PORTAL_ACCESSES}/protect`, {}, { onError }));
            }}
          >
            {t('core.portal_accesses.protect_action')}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

const Forever = () => (
  <p className={`flex gap-2 border-t border-[var(--border-subtle)] pt-4 text-start text-[13px] ${MUTED}`}>
    <IconLock className="mt-0.5 size-4 shrink-0" />
    {t('core.portal_accesses.never_back')}
  </p>
);

interface SecretProps {
  label: string;
  value: string;
  error?: string;
  onChange: (value: string) => void;
}

function Password({ label, value, error, onChange }: SecretProps) {
  const [plain, setPlain] = useState(false);

  return (
    <div className="space-y-2">
      <TextField
        label={label}
        type={plain ? 'text' : 'password'}
        name="secret"
        dir="ltr"
        autoComplete="new-password"
        maxLength={1000}
        value={value}
        error={error}
        onChange={(event) => onChange(event.target.value)}
      />
      <Shown on={plain} onChange={setPlain} />
    </div>
  );
}

interface DrawerProps {
  attempt: Attempt;
  onClose: () => void;
}

/** Another password for an access that the agency has. */
export function ChangeDrawer({ access, attempt, onClose }: DrawerProps & { access: OutAccess }) {
  const form = useForm({ secrets: { password: '' } });
  const errors = form.errors as Record<string, string | undefined>;

  return (
    <FormDrawer
      title={t('core.portal_accesses.change_of', { name: access.name })}
      submitLabel={t('core.portal_accesses.change_action')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() =>
        attempt((onError) =>
          form.put(`${PORTAL_ACCESSES}/${access.id}/password`, { preserveScroll: true, onError, onSuccess: onClose }),
        )
      }
    >
      <Notice tone="warning">{t('core.portal_accesses.change_there')}</Notice>
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      <Which access={access} />
      <Password
        label={t('core.access.new_password')}
        value={form.data.secrets.password}
        error={errors['secrets.password']}
        onChange={(password) => form.setData('secrets', { password })}
      />
      <Forever />
    </FormDrawer>
  );
}

/** Many services of these kinds let the client give access without a password. */
const usual = (kind: AccessKind, invite: string): Way =>
  invite && (kind === 'social' || kind === 'ads') ? 'invitation' : 'password';

/** Gives the agency what it asked for, or another access. */
export function SendDrawer({
  access,
  form: has,
  attempt,
  onClose,
}: DrawerProps & { access?: OutAccess; form: OutForm }) {
  const { kinds, invite, secrets } = has;
  // The team has them in a group of their own, and a short form has none.
  const custom = (has.custom[access?.id ?? ''] ?? []).map((one) => ({
    ...one,
    group: '',
    text: one.required || one.kind === 'check' ? one.text : t('core.portal_accesses.optional', { label: nameOf(one) }),
  }));
  const first = access?.kind ?? kinds[0]!;
  const form = useForm({
    name: '',
    kind: first,
    url: '',
    way: usual(first, invite),
    username: '',
    secondFactor: '',
    secrets: {} as Record<string, string>,
    custom: valuesOf(custom),
  });
  const { data } = form;
  const errors = form.errors as Record<string, string | undefined>;
  const byPassword = data.way === 'password';
  const field = (name: 'name' | 'url' | 'username' | 'secondFactor') => ({
    name,
    autoComplete: 'off',
    value: data[name],
    error: errors[name],
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });
  const write = (slot: string, value: string) =>
    form.setData((now) => ({ ...now, secrets: { ...now.secrets, [slot]: value } }));
  const path = access ? `${PORTAL_ACCESSES}/${access.id}/send` : PORTAL_ACCESSES;

  return (
    <FormDrawer
      title={access ? t('core.portal_accesses.send_of', { name: access.name }) : t('core.portal_accesses.send')}
      submitLabel={t(byPassword ? 'core.portal_accesses.send_submit' : 'core.portal_accesses.invite_submit')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() =>
        attempt((onError) =>
          form.post(path, { preserveScroll: true, preserveState: true, onError, onSuccess: onClose }),
        )
      }
    >
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      {access?.ask?.note && <Aside>{access.ask.note}</Aside>}
      {access ? (
        <Which access={access} />
      ) : (
        <>
          <div className="grid items-start gap-5 sm:grid-cols-2">
            <TextField
              label={t('core.portal_accesses.which')}
              placeholder={t('core.portal_accesses.which_example')}
              maxLength={120}
              {...field('name')}
            />
            <SelectField
              label={t('core.access.kind')}
              value={data.kind}
              error={errors.kind}
              onChange={(event) => {
                const kind = event.target.value as AccessKind;
                form.setData((now) => ({ ...now, kind, way: usual(kind, invite) }));
              }}
            >
              {kinds.map((kind) => (
                <option key={kind} value={kind}>
                  {t(`core.access.kind_${kind}`)}
                </option>
              ))}
            </SelectField>
          </div>
          <TextField
            label={t('core.portal_accesses.optional', { label: t('core.access.url') })}
            type="url"
            dir="ltr"
            placeholder={WEB}
            maxLength={500}
            {...field('url')}
          />
        </>
      )}
      {invite && (
        <Radios label={t('core.portal_accesses.way')}>
          <Radio
            name="way"
            checked={!byPassword}
            label={t('core.access.way_invitation')}
            help={t('core.portal_accesses.way_invitation_help')}
            onPick={() => form.setData('way', 'invitation')}
          />
          <Radio
            name="way"
            checked={byPassword}
            label={t('core.access.way_password')}
            help={t('core.portal_accesses.way_password_help')}
            onPick={() => form.setData('way', 'password')}
          />
        </Radios>
      )}
      <Problem>{errors.way}</Problem>
      {byPassword ? (
        <>
          <TextField label={t('core.portal_accesses.username')} dir="ltr" maxLength={255} {...field('username')} />
          <Password
            label={t('core.access.password')}
            value={data.secrets.password ?? ''}
            error={errors['secrets.password']}
            onChange={(value) => write('password', value)}
          />
          <TextField
            label={t('core.portal_accesses.optional', { label: t('core.portal_accesses.code') })}
            hint={t('core.portal_accesses.code_help')}
            maxLength={300}
            {...field('secondFactor')}
          />
          {custom.length > 0 && (
            <div className="grid gap-5 sm:grid-cols-2">
              <FormFields
                form={custom}
                fields={custom}
                values={data.custom}
                errors={form.errors as Record<string, string>}
                onChange={(name, value) =>
                  form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))
                }
              />
            </div>
          )}
          {secrets.map(({ id, name, help, long, required }) => {
            const Input = long ? TextAreaField : TextField;

            return (
              <Input
                key={id}
                label={required ? name : t('core.portal_accesses.optional', { label: name })}
                hint={[help, t('core.access.secret_help')].filter(Boolean).join(' ')}
                dir="ltr"
                autoComplete="off"
                maxLength={long ? 5000 : 255}
                {...(long ? { rows: 2 } : {})}
                value={data.secrets[id] ?? ''}
                error={errors[`secrets.${id}`]}
                onChange={(event: { target: { value: string } }) => write(id, event.target.value)}
              />
            );
          })}
          <TextAreaField
            label={t('core.portal_accesses.optional', { label: t('core.portal_accesses.note') })}
            hint={t('core.portal_accesses.note_help')}
            rows={2}
            maxLength={5000}
            value={data.secrets.note ?? ''}
            error={errors['secrets.note']}
            onChange={(event) => write('note', event.target.value)}
          />
          <Forever />
        </>
      ) : (
        <div className="space-y-2 rounded-md bg-[var(--surface-subtle)] px-4 py-3 text-start text-sm">
          <p>{t('core.portal_accesses.invite_this')}</p>
          <p className="font-medium break-all">
            <bdi dir="ltr">{invite}</bdi>
          </p>
        </div>
      )}
    </FormDrawer>
  );
}
