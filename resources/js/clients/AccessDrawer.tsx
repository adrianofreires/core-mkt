import { useState, type ReactNode } from 'react';
import { useForm } from '@inertiajs/react';
import { Button, CheckboxField, SelectField, TextAreaField, TextField, t } from '../../../web/ui-kit';
import type { useIdentityCheck } from '../components/IdentityCheck';
import { Choices } from '../records/Choices';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import { H2, MUTED, WEB } from '../records/look';
import { strongPassword, type AccessKind, type EditingAccess, type Way } from './vault';

interface AccessDrawerProps {
  editing: EditingAccess;
  path: string;
  attempt: ReturnType<typeof useIdentityCheck>['attempt'];
  onSaved: () => void;
  onClose: () => void;
}

/** Keeps or changes how the agency enters an account, over the list of them. */
export function AccessDrawer({ editing, path, attempt, onSaved, onClose }: AccessDrawerProps) {
  const { access, custom, secrets, viewers, kinds, me } = editing;
  const stays = viewers.some(({ id }) => id === me);
  const [plain, setPlain] = useState(false);
  const form = useForm({
    name: access?.name ?? '',
    kind: access?.kind ?? kinds[0]!,
    way: access?.way ?? ('password' as Way),
    url: access?.url ?? '',
    host: access?.host ?? '',
    port: access?.port ? String(access.port) : '',
    username: access?.username ?? '',
    holder: access?.holder ?? '',
    secondFactor: access?.secondFactor ?? '',
    onlySome: access?.onlySome ?? false,
    people: access?.onlySome ? access.people.map(({ id }) => id) : stays ? [me] : [],
    secrets: {} as Record<string, string>,
    erase: [] as string[],
    custom: valuesOf(custom),
  });
  const { data } = form;
  const errors = form.errors as Record<string, string | undefined>;
  const kept = access?.kept ?? [];
  const byPassword = data.way === 'password';
  const field = (name: 'name' | 'url' | 'host' | 'port' | 'username' | 'holder' | 'secondFactor') => ({
    name,
    autoComplete: 'off',
    value: data[name],
    error: errors[name],
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });
  const write = (slot: string, value: string) =>
    form.setData((now) => ({
      ...now,
      secrets: { ...now.secrets, [slot]: value },
      erase: value ? now.erase.filter((one) => one !== slot) : now.erase,
    }));
  const erase = (slot: string, on: boolean) =>
    form.setData((now) => ({
      ...now,
      secrets: on ? { ...now.secrets, [slot]: '' } : now.secrets,
      erase: on ? [...now.erase, slot] : now.erase.filter((one) => one !== slot),
    }));
  const eraser = (slot: string, label: string) =>
    kept.includes(slot) && (
      <CheckboxField
        label={label}
        checked={data.erase.includes(slot)}
        onChange={(event) => erase(slot, event.target.checked)}
      />
    );

  return (
    <FormDrawer
      title={access ? t('core.access.edit') : t('core.access.create')}
      submitLabel={access ? t('core.records.save') : t('core.access.create_action')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() =>
        attempt((onError) => {
          const options = { preserveScroll: true, preserveState: true, onError, onSuccess: onSaved };
          if (access) form.put(`${path}/${access.id}`, options);
          else form.post(path, options);
        })
      }
    >
      <div className="grid items-start gap-5 sm:grid-cols-2">
        <TextField label={t('core.access.name')} required maxLength={120} {...field('name')} />
        <SelectField
          label={t('core.access.kind')}
          value={data.kind}
          error={errors.kind}
          onChange={(event) => form.setData('kind', event.target.value as AccessKind)}
        >
          {kinds.map((kind) => (
            <option key={kind} value={kind}>
              {t(`core.access.kind_${kind}`)}
            </option>
          ))}
        </SelectField>
      </div>
      <TextField
        label={t('core.access.url')}
        type="url"
        dir="ltr"
        placeholder={WEB}
        maxLength={500}
        {...field('url')}
      />
      <Radios label={t('core.access.way')}>
        <Radio
          name="way"
          checked={byPassword}
          label={t('core.access.way_password')}
          help={t('core.access.way_password_help')}
          onPick={() => form.setData('way', 'password')}
        />
        <Radio
          name="way"
          checked={!byPassword}
          label={t('core.access.way_invitation')}
          help={t('core.access.way_invitation_help')}
          onPick={() => form.setData('way', 'invitation')}
        />
      </Radios>
      {byPassword && (data.kind === 'social' || data.kind === 'ads') && (
        <Aside>{t('core.access.prefer_invitation')}</Aside>
      )}
      {!byPassword && access?.way === 'password' && <Aside>{t('core.access.secrets_go')}</Aside>}
      {byPassword ? (
        <>
          <div className="grid items-start gap-5 sm:grid-cols-[minmax(0,1fr)_8rem]">
            <TextField
              label={t('core.access.host')}
              hint={t('core.access.host_help')}
              dir="ltr"
              maxLength={255}
              {...field('host')}
            />
            <TextField label={t('core.access.port')} dir="ltr" inputMode="numeric" maxLength={5} {...field('port')} />
          </div>
          <TextField label={t('core.access.username')} dir="ltr" maxLength={255} {...field('username')} />
          <div className="space-y-2">
            <TextField
              label={kept.includes('password') ? t('core.access.new_password') : t('core.access.password')}
              hint={kept.includes('password') ? t('core.access.password_kept') : undefined}
              type={plain ? 'text' : 'password'}
              name="secret"
              dir="ltr"
              autoComplete="new-password"
              maxLength={1000}
              value={data.secrets.password ?? ''}
              error={errors['secrets.password']}
              onChange={(event) => write('password', event.target.value)}
            />
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
              <label className={`flex min-h-9 items-center gap-2 text-sm ${MUTED}`}>
                <input type="checkbox" checked={plain} onChange={(event) => setPlain(event.target.checked)} />
                {t('core.auth.show_password')}
              </label>
              <Button
                onClick={() => {
                  write('password', strongPassword());
                  setPlain(true);
                }}
              >
                {t('core.access.strong')}
              </Button>
            </div>
          </div>
          <TextField
            label={t('core.access.second_factor')}
            hint={t('core.access.second_factor_help')}
            maxLength={300}
            {...field('secondFactor')}
          />
          <div className="space-y-2">
            <TextAreaField
              label={t('core.access.note')}
              rows={2}
              hint={kept.includes('note') ? t('core.access.note_kept') : t('core.access.note_help')}
              maxLength={5000}
              value={data.secrets.note ?? ''}
              error={errors['secrets.note']}
              onChange={(event) => write('note', event.target.value)}
            />
            {eraser('note', t('core.access.note_erase'))}
          </div>
        </>
      ) : (
        <TextField
          label={t('core.access.holder')}
          placeholder={t('core.access.holder_example')}
          maxLength={255}
          {...field('holder')}
        />
      )}
      <div className="space-y-2 border-t border-[var(--border-subtle)] pt-5">
        <Radios label={t('core.access.who')}>
          <Radio
            name="who"
            checked={!data.onlySome}
            label={t('core.access.who_all')}
            help={t('core.access.who_all_help')}
            onPick={() => form.setData('onlySome', false)}
          />
          <Radio
            name="who"
            checked={data.onlySome}
            label={t('core.access.who_some')}
            help={t('core.access.who_some_help')}
            onPick={() => form.setData('onlySome', true)}
          />
        </Radios>
        {data.onlySome && (
          <div className="rounded-md border border-[var(--border-strong)] p-1">
            <Choices
              label={t('core.access.who')}
              options={viewers.map(({ id, name }) => ({ value: id, text: name, as: 'person' as const }))}
              value={data.people}
              onChange={(people) => form.setData('people', people)}
            />
          </div>
        )}
        {data.onlySome && stays && <p className={`text-start text-xs ${MUTED}`}>{t('core.access.you_stay')}</p>}
        {errors.people && (
          <p role="alert" className="text-start text-xs text-[var(--status-danger)]">
            {errors.people}
          </p>
        )}
      </div>
      {(custom.length > 0 || (byPassword && secrets.length > 0)) && (
        <div className="space-y-5 border-t border-[var(--border-subtle)] pt-5 text-start">
          {byPassword && secrets.length > 0 && custom.length === 0 && <h3 className={H2}>{t('core.fields.title')}</h3>}
          {custom.length > 0 && (
            <div className="grid sm:grid-cols-2">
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
          {byPassword &&
            secrets.map(({ id, name, help, long, required }) => {
              const Input = long ? TextAreaField : TextField;

              return (
                <div key={id} className="space-y-2">
                  <Input
                    label={name}
                    hint={[help, kept.includes(id) ? t('core.access.secret_kept') : t('core.access.secret_help')]
                      .filter(Boolean)
                      .join(' ')}
                    dir="ltr"
                    autoComplete="off"
                    required={required}
                    maxLength={long ? 5000 : 255}
                    {...(long ? { rows: 2 } : {})}
                    value={data.secrets[id] ?? ''}
                    error={errors[`secrets.${id}`]}
                    onChange={(event: { target: { value: string } }) => write(id, event.target.value)}
                  />
                  {!required && eraser(id, t('core.access.secret_erase', { field: name }))}
                </div>
              );
            })}
        </div>
      )}
      <FieldsLink kind="core.access" fields={custom} />
    </FormDrawer>
  );
}

const Aside = ({ children }: { children: ReactNode }) => (
  <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-start text-xs">{children}</p>
);

const Radios = ({ label, children }: { label: string; children: ReactNode }) => (
  <fieldset className="space-y-2 text-start">
    <legend className="mb-1.5 text-sm font-medium">{label}</legend>
    {children}
  </fieldset>
);

interface RadioProps {
  name: string;
  checked: boolean;
  label: string;
  help: string;
  onPick: () => void;
}

function Radio({ name, checked, label, help, onPick }: RadioProps) {
  return (
    <label className="flex min-h-9 items-start gap-2.5 text-sm">
      <input
        type="radio"
        name={name}
        checked={checked}
        onChange={onPick}
        className="mt-0.5 size-4 accent-[var(--accent-solid)]"
      />
      <span>
        {label}
        <span className={`block text-xs ${MUTED}`}>{help}</span>
      </span>
    </label>
  );
}
