import { useState, type FormEvent } from 'react';
import { Link, router, useForm } from '@inertiajs/react';
import { Button, TextField, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields, TagsInput } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import type { Field, Option } from '../records/types';
import type { Contact } from './Client';

interface ContactFormProps {
  client: { id: string; name: string };
  /** Null while creating one. */
  contact: Contact | null;
  tags: Option[];
  /** The fields that the agency created. */
  custom: Field[];
}

export default function ContactForm({ client, contact, tags, custom }: ContactFormProps) {
  const clientPath = `/app/clients/${client.id}`;
  const path = `${clientPath}/contacts`;
  const form = useForm({
    name: contact?.name ?? '',
    jobTitle: contact?.jobTitle ?? '',
    email: contact?.email ?? '',
    phone: contact?.phone ?? '',
    tags: contact?.tags ?? [],
    custom: valuesOf(custom),
  });
  const [deleting, setDeleting] = useState(false);
  const field = (name: Exclude<keyof typeof form.data, 'tags' | 'custom'>) => ({
    name,
    value: form.data[name],
    error: form.errors[name],
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (contact) form.put(`${path}/${contact.id}`);
    else form.post(path);
  };

  return (
    <AgencyLayout title={contact ? t('core.contacts.edit') : t('core.contacts.create')} subtitle={client.name}>
      <div className="max-w-3xl space-y-6">
        {deleting && contact && (
          <ConfirmDialog
            title={t('core.contacts.delete_question', { name: contact.name })}
            confirmLabel={t('core.contacts.delete')}
            onConfirm={() => router.delete(`${path}/${contact.id}`)}
            onClose={() => setDeleting(false)}
          >
            <p className="text-sm text-[var(--text-secondary)]">{t('core.contacts.delete_help')}</p>
          </ConfirmDialog>
        )}
        <Link href={clientPath} className="block text-start text-sm text-[var(--text-secondary)] underline">
          {t('core.clients.back_to', { name: client.name })}
        </Link>
        <form
          onSubmit={submit}
          className="space-y-5 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5"
        >
          <p className="text-start text-sm text-[var(--text-secondary)]">{t('core.contacts.no_access')}</p>
          <TextField label={t('core.clients.name')} autoComplete="off" required maxLength={160} {...field('name')} />
          <TextField label={t('core.contacts.job_title')} autoComplete="off" maxLength={160} {...field('jobTitle')} />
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
                onChange={(name, value) =>
                  form.setData((now) => ({ ...now, custom: { ...now.custom, [name]: value } }))
                }
              />
            </div>
          )}
          <FieldsLink kind="core.contact" fields={custom} />
          <div className="flex flex-wrap gap-2">
            <Button type="submit" variant="primary" disabled={form.processing}>
              {t('core.contacts.save')}
            </Button>
            {contact && (
              <Button variant="ghost" onClick={() => setDeleting(true)}>
                {t('core.contacts.delete')}
              </Button>
            )}
          </div>
        </form>
      </div>
    </AgencyLayout>
  );
}
