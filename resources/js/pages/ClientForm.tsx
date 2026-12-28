import { useMemo, type FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, SelectField, TextField, countryName, currentLocale, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';
import type { Client } from './Client';
import { FieldsLink } from '../records/CustomInputs';
import { FormFields, TagsInput } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import type { Field, Option } from '../records/types';

const PATH = '/app/clients';

interface ClientFormProps {
  /** Null while creating one. */
  client: Client | null;
  country: string;
  countries: string[];
  tags: Option[];
  /** The fields that the agency created. */
  custom: Field[];
}

export default function ClientForm({ client, country, countries, tags, custom }: ClientFormProps) {
  const form = useForm({
    kind: client?.kind ?? 'organization',
    name: client?.name ?? '',
    legalName: client?.legalName ?? '',
    country,
    document: client?.document ?? '',
    email: client?.email ?? '',
    phone: client?.phone ?? '',
    tags: client?.tags ?? [],
    custom: valuesOf(custom),
  });
  const field = (name: Exclude<keyof typeof form.data, 'tags' | 'custom'>) => ({
    name,
    value: form.data[name],
    error: form.errors[name],
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });
  const sortedCountries = useMemo(
    () =>
      countries
        .map((code) => ({ code, name: countryName(code) }))
        .sort((a, b) => a.name.localeCompare(b.name, currentLocale())),
    [countries],
  );

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (client) form.put(`${PATH}/${client.id}`);
    else form.post(PATH);
  };

  return (
    <AgencyLayout title={client ? t('core.clients.edit') : t('core.clients.create')} subtitle={client?.name}>
      <div className="max-w-3xl space-y-6">
        <Link
          href={client ? `${PATH}/${client.id}` : PATH}
          className="block text-start text-sm text-[var(--text-secondary)] underline"
        >
          {client ? t('core.clients.back_to', { name: client.name }) : t('core.clients.back')}
        </Link>
        <form
          onSubmit={submit}
          className="space-y-5 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5"
        >
          <SelectField label={t('core.clients.kind')} required {...field('kind')}>
            <option value="organization">{t('core.clients.kind_organization')}</option>
            <option value="person">{t('core.clients.kind_person')}</option>
          </SelectField>
          <TextField
            label={t('core.clients.name')}
            hint={t('core.clients.name_help')}
            autoComplete="off"
            required
            maxLength={160}
            {...field('name')}
          />
          {form.data.kind === 'organization' && (
            <TextField
              label={t('core.clients.legal_name')}
              autoComplete="off"
              maxLength={160}
              {...field('legalName')}
            />
          )}
          <SelectField label={t('core.clients.country')} {...field('country')}>
            <option value="">{t('core.clients.no_country')}</option>
            {sortedCountries.map(({ code, name }) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
          </SelectField>
          <TextField
            label={t('core.clients.document')}
            hint={t('core.clients.document_help')}
            dir="ltr"
            autoComplete="off"
            maxLength={40}
            {...field('document')}
          />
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
          <FieldsLink kind="core.client" fields={custom} />
          <Button type="submit" variant="primary" disabled={form.processing}>
            {t('core.clients.save')}
          </Button>
        </form>
      </div>
    </AgencyLayout>
  );
}
