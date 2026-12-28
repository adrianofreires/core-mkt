import { useForm } from '@inertiajs/react';
import { CheckboxField, SelectField, TextField, languageName, t } from '../../../web/ui-kit';
import { PhotoField } from '../components/PhotoField';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields, TagsInput } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { FormDrawer } from '../records/FormDrawer';
import type { Field, Option } from '../records/types';
import type { Contact } from './types';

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
