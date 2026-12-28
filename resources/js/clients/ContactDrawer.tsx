import { useRef, useState } from 'react';
import { useForm } from '@inertiajs/react';
import { Button, CheckboxField, SelectField, TextField, languageName, t } from '../../../web/ui-kit';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields, TagsInput } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import { MUTED } from '../records/look';
import type { Field, Option } from '../records/types';
import { Face } from './parts';
import type { Contact } from './types';

// The server refuses a larger file too.
const MAX_MEGABYTES = 2;

export interface Editing {
  /** Null while creating one. */
  contact: Contact | null;
  /** The fields that the agency created. */
  custom: Field[];
  locales: string[];
}

interface ContactDrawerProps {
  editing: Editing;
  tags: Option[];
  path: string;
  /** That of the client. */
  language: string;
  /** Who speaks for the client now. */
  main?: Contact;
  onClose: () => void;
}

/** Creates or changes a contact, over the list of them. */
export function ContactDrawer({ editing, tags, path, language, main, onClose }: ContactDrawerProps) {
  const { contact, custom, locales } = editing;
  const form = useForm({
    name: contact?.name ?? '',
    jobTitle: contact?.jobTitle ?? '',
    email: contact?.email ?? '',
    phone: contact?.phone ?? '',
    locale: contact?.locale ?? '',
    tags: contact?.tags ?? [],
    // The first contact is always the main one.
    main: contact?.main ?? !main,
    photo: '',
    removePhoto: false,
    custom: valuesOf(custom),
  });
  const fixed = contact?.main || !main;
  const field = (name: 'name' | 'jobTitle' | 'email' | 'phone' | 'locale') => ({
    name,
    value: form.data[name],
    error: form.errors[name],
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });

  return (
    <FormDrawer
      title={contact ? t('core.contacts.edit') : t('core.contacts.create')}
      submitLabel={contact ? t('core.records.save') : t('core.contacts.create_action')}
      processing={form.processing}
      dirty={form.isDirty}
      onClose={onClose}
      onSubmit={() => {
        const options = { preserveScroll: true, preserveState: true };
        if (contact) form.put(`${path}/${contact.id}`, options);
        else form.post(path, options);
      }}
    >
      <PhotoField
        name={form.data.name}
        image={form.data.photo || (form.data.removePhoto ? '' : (contact?.photo ?? ''))}
        error={form.errors.photo}
        onChange={(photo) => form.setData((now) => ({ ...now, photo, removePhoto: !photo }))}
      />
      <TextField label={t('core.clients.name')} autoComplete="off" required maxLength={160} {...field('name')} />
      <TextField label={t('core.contacts.job_title')} autoComplete="off" maxLength={160} {...field('jobTitle')} />
      <div className="grid gap-5 sm:grid-cols-2">
        <TextField
          label={t('core.clients.email')}
          type="email"
          dir="ltr"
          autoComplete="off"
          maxLength={254}
          {...field('email')}
        />
        <TextField
          label={t('core.clients.phone')}
          type="tel"
          dir="ltr"
          autoComplete="off"
          maxLength={40}
          {...field('phone')}
        />
      </div>
      <SelectField label={t('core.clients.locale')} {...field('locale')}>
        <option value="">{t('core.contacts.same_language', { language: languageName(language) })}</option>
        {locales
          .filter((locale) => locale !== language || locale === form.data.locale)
          .map((locale) => (
            <option key={locale} value={locale}>
              {languageName(locale)}
            </option>
          ))}
      </SelectField>
      <CheckboxField
        label={t('core.client.main_contact')}
        disabled={fixed}
        hint={
          contact?.main
            ? t('core.contacts.main_fixed')
            : main
              ? t('core.contacts.main_now', { name: main.name })
              : t('core.contacts.main_first')
        }
        checked={form.data.main}
        onChange={(event) => form.setData('main', event.target.checked)}
      />
      <TagsInput
        label={t('core.bulk.tags')}
        options={tags}
        value={form.data.tags}
        error={form.errors.tags}
        onChange={(value) => form.setData('tags', value)}
      />
      {custom.length > 0 && (
        <div className="grid sm:grid-cols-2">
          <FormFields
            form={custom}
            fields={custom}
            values={form.data.custom}
            errors={form.errors as Record<string, string>}
            onChange={(name, value) => form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))}
          />
        </div>
      )}
      <FieldsLink kind="core.contact" fields={custom} />
      <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-xs">{t('core.contacts.no_access')}</p>
    </FormDrawer>
  );
}

interface PhotoFieldProps {
  name: string;
  image: string;
  error?: string;
  /** A data URL, or empty for no image. */
  onChange: (photo: string) => void;
}

/** Chooses the image of a person, which goes with the rest of the form. */
function PhotoField({ name, image, error, onChange }: PhotoFieldProps) {
  const input = useRef<HTMLInputElement>(null);
  const [refused, setRefused] = useState(false);
  const wrong = refused ? t('core.clients.logo_invalid', { max: MAX_MEGABYTES }) : error;

  const read = (file: File) => {
    setRefused(false);
    if (file.size > MAX_MEGABYTES << 20 || !['image/png', 'image/jpeg'].includes(file.type)) {
      setRefused(true);

      return;
    }
    const reader = new FileReader();
    reader.onload = () => onChange(String(reader.result));
    reader.readAsDataURL(file);
  };

  return (
    <div className="flex items-center gap-4">
      <Face name={name} image={image} big />
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap gap-2">
          <input
            ref={input}
            type="file"
            accept="image/png,image/jpeg"
            aria-label={t('core.contacts.photo')}
            hidden
            onChange={(event) => {
              const file = event.target.files?.[0];
              event.target.value = '';
              if (file) read(file);
            }}
          />
          <Button onClick={() => input.current?.click()}>
            {image ? t('core.contacts.photo_change') : t('core.contacts.photo_choose')}
          </Button>
          {image && (
            <Button variant="ghost" onClick={() => onChange('')}>
              {t('core.contacts.photo_remove')}
            </Button>
          )}
        </div>
        {wrong ? (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {wrong}
          </p>
        ) : (
          <p className={`text-xs ${MUTED}`}>{t('core.contacts.photo_help', { max: MAX_MEGABYTES })}</p>
        )}
      </div>
    </div>
  );
}
