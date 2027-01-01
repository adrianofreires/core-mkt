import { useState } from 'react';
import { useForm } from '@inertiajs/react';
import { CheckboxField, Notice, SelectField, TextField, t } from '../../../web/ui-kit';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import type { EditingChannel } from './channels';

// No name of a channel is empty, so this is none of them.
const OTHER = '';

interface ChannelDrawerProps {
  editing: EditingChannel;
  /** Where it goes: the page of the client, or the portal. */
  path: string;
  /** Somebody of the team writes it, and may show it to the client. */
  team?: { shows: boolean };
  onSaved?: () => void;
  onClose: () => void;
}

/** Adds or changes a channel, for the team and for a contact of the client. */
export function ChannelDrawer({ editing, path, team, onSaved, onClose }: ChannelDrawerProps) {
  const { channel, networks, custom } = editing;
  const known = !channel || networks.some(({ name }) => name === channel.name);
  const [other, setOther] = useState(!known);
  const form = useForm({
    name: channel?.name ?? networks[0]?.name ?? '',
    url: channel?.url ?? '',
    about: channel?.about ?? '',
    inPortal: channel?.inPortal ?? false,
    revision: channel?.revision ?? 0,
    custom: valuesOf(custom),
  });
  const { data } = form;
  const errors = form.errors as Record<string, string | undefined>;
  const network = other ? undefined : networks.find(({ name }) => name === data.name);
  const phone = network?.icon === 'whatsapp';

  return (
    <FormDrawer
      title={t(channel ? 'core.channel.edit' : 'core.channel.create')}
      submitLabel={t(channel ? 'core.records.save' : 'core.channel.create')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() => {
        const options = { preserveScroll: true, preserveState: true, onSuccess: onSaved };
        if (channel) form.put(`${path}/${channel.id}`, options);
        else form.post(path, options);
      }}
    >
      {errors.form && <Notice tone="danger">{errors.form}</Notice>}
      <SelectField
        label={t('core.channel.name')}
        value={other ? OTHER : data.name}
        error={other ? undefined : errors.name}
        onChange={({ target }) => {
          setOther(target.value === OTHER);
          form.setData('name', target.value);
        }}
      >
        {networks.map(({ name }) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
        <option value={OTHER}>{t('core.channel.other')}</option>
      </SelectField>
      {other && (
        <TextField
          label={t('core.channel.other_name')}
          hint={t('core.channel.other_help')}
          name="name"
          required
          autoComplete="off"
          maxLength={60}
          value={data.name}
          error={errors.name}
          onChange={(event) => form.setData('name', event.target.value)}
        />
      )}
      <TextField
        label={t(phone ? 'core.channel.phone' : 'core.channel.url')}
        hint={
          phone ? t('core.channel.phone_help') : t(network?.handles ? 'core.channel.handle_help' : 'core.channel.url_help')
        }
        name="url"
        required
        dir="ltr"
        autoComplete="off"
        maxLength={300}
        value={data.url}
        error={errors.url}
        onChange={(event) => form.setData('url', event.target.value)}
      />
      <TextField
        label={t('core.portal_accesses.optional', { label: t('core.channel.about') })}
        hint={t('core.channel.about_help')}
        name="about"
        autoComplete="off"
        maxLength={200}
        value={data.about}
        error={errors.about}
        onChange={(event) => form.setData('about', event.target.value)}
      />
      {custom.length > 0 && (
        <div className="grid gap-5 sm:grid-cols-2">
          <FormFields
            form={custom}
            fields={custom}
            values={data.custom}
            errors={form.errors as Record<string, string>}
            onChange={(name, value) => form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))}
          />
        </div>
      )}
      {team?.shows && (
        <CheckboxField
          label={t('core.channel.show')}
          checked={data.inPortal}
          onChange={(event) => form.setData('inPortal', event.target.checked)}
        />
      )}
      {team && <FieldsLink kind="core.channel" fields={custom} />}
    </FormDrawer>
  );
}
