import { useMemo, type FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import {
  Button,
  SelectField,
  TextField,
  countryName,
  currencyName,
  currencyText,
  currentLocale,
  languageName,
  numberKey,
  t,
  writeNumber,
  type Format,
} from '../../../web/ui-kit';
import { RegionField } from '../clients/RegionField';
import type { Pack } from '../clients/country';
import { ANCHOR } from '../clients/parts';
import type { Address, Client, Ways } from '../clients/types';
import { useNumbers, type Numbered } from '../clients/useNumbers';
import { useCurrencies } from '../money/money';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { Choices } from '../records/Choices';
import { FieldsLink, Group } from '../records/CustomInputs';
import { FormFields, TagsInput } from '../records/FieldInput';
import { valuesOf } from '../records/fields';
import { CARD, H2, MUTED } from '../records/look';
import type { Field, Option } from '../records/types';
import { ZoneOptions } from '../settings/fields';
import { zoneOf } from '../settings/zones';

const PATH = '/app/clients';
const PART = 'space-y-5 border-t border-[var(--border-subtle)] pt-5';
const NOWHERE: Address = { street: '', number: '', extra: '', district: '', city: '', region: '', postalCode: '' };

interface ClientFormProps {
  /** Null while creating one. */
  client: Client | null;
  /** What a new one starts with. */
  start: { kind: Client['kind']; country: string };
  /** What the agency requires: names of clients.Demands. */
  required: string[] | null;
  agencyWays: Ways;
  countries: string[];
  /** Those of the agency, with the main one first, and the one that this client already has. */
  currencies: string[];
  locales: string[];
  groups: { id: string; name: string }[];
  tags: Option[];
  /** The fields that the agency created. */
  custom: Field[];
  /** The Country Packs that the agency uses. */
  packs: Pack[];
  /** The person may create groups. */
  mayManage: boolean;
}

const named = (codes: string[], nameOf: (code: string) => string) =>
  codes.map((code) => ({ code, name: nameOf(code) })).toSorted((a, b) => a.name.localeCompare(b.name, currentLocale()));

/** The name of each demand, by the fields that meet it. */
const DEMANDS: Record<string, string> = {
  document: 'document',
  email: 'email',
  phone: 'phone',
  street: 'address',
  city: 'address',
  groups: 'group',
};

export default function ClientForm(props: ClientFormProps) {
  const {
    client,
    start,
    agencyWays: agency,
    countries,
    currencies,
    locales,
    groups,
    tags,
    custom,
    packs,
    mayManage,
  } = props;
  const required = props.required ?? [];
  const form = useForm({
    kind: client?.kind ?? start.kind,
    name: client?.name ?? '',
    legalName: client?.legalName ?? '',
    country: client ? client.country : start.country,
    document: client?.document ?? '',
    email: client?.email ?? '',
    phone: client?.phone ?? '',
    website: client?.website ?? '',
    ...(client?.address ?? NOWHERE),
    locale: client?.locale ?? '',
    currency: client?.currency ?? '',
    timeZone: client?.timeZone ?? '',
    groups: client?.groups ?? [],
    tags: client?.tags ?? [],
    custom: valuesOf(custom),
  });
  type Name = Exclude<keyof typeof form.data, 'groups' | 'tags' | 'custom'>;
  // What the server had: a client from before a demand may still be saved without it.
  const had = (name: string) =>
    name === 'groups'
      ? !!client?.groups.length
      : !!(client?.address[name as keyof Address] ?? client?.[name as 'document' | 'email' | 'phone']);
  const demanded = (name: string) => required.includes(DEMANDS[name]);
  const old = (name: string) =>
    !!client && demanded(name) && !had(name) ? t('core.clients.required_for_new') : undefined;
  const field = (name: Name, hint?: string) => ({
    name,
    value: form.data[name],
    error: form.errors[name],
    hint: old(name) ?? hint,
    required: name === 'name' || (demanded(name) && !old(name)),
    onChange: (event: { target: { value: string } }) => form.setData(name, event.target.value),
  });
  const { data } = form;
  const pack = packs.find(({ code }) => code === data.country);
  const paper = pack?.documents?.find(({ of }) => of === data.kind);
  const postal = pack?.postalCode ?? undefined;
  const numbers = useNumbers({
    pack,
    data,
    had: { document: client?.document ?? '', postalCode: client?.address.postalCode ?? '' },
    set: (part) => form.setData((was) => ({ ...was, ...part })),
  });
  const { forget } = numbers;
  const numbered = (name: Numbered, format: Format) => {
    const { value: _, ...shared } = field(name);

    return numbers.field(name, format, {
      ...shared,
      onChange: (text) => {
        form.clearErrors(name);
        form.setData(name, text);
      },
    });
  };
  const sortedCountries = useMemo(() => named(countries, countryName), [countries]);
  const offered = useCurrencies();
  const same = (value: string) => t('core.clients.same_as_agency', { value });
  const plain = { autoComplete: 'off', maxLength: 160 };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    numbers.leave();
    if (client) form.put(`${PATH}/${client.id}`);
    else form.post(PATH);
  };

  return (
    <AgencyLayout title={client ? t('core.clients.edit') : t('core.clients.create')} subtitle={client?.name}>
      <div className="max-w-3xl space-y-5">
        <Link
          href={client ? `${PATH}/${client.id}` : PATH}
          className={`block w-fit text-start text-sm underline ${MUTED}`}
        >
          {client ? t('core.clients.back_to', { name: client.name }) : t('core.clients.back')}
        </Link>
        <form noValidate onSubmit={submit} className={`${CARD} space-y-5 p-5`}>
          <div className="grid items-start gap-5 sm:grid-cols-2">
            <SelectField
              label={t('core.clients.kind')}
              {...field('kind')}
              onChange={(event) => {
                const kind = event.target.value as Client['kind'];
                const next = pack?.documents?.find(({ of }) => of === kind);
                const written = next ? writeNumber(next, data.document) : '';
                // One that does not fit stays whole, for whoever chose the wrong kind and comes back.
                const fits = !!written && numberKey(written) === numberKey(data.document);
                forget();
                form.setData((was) => ({
                  ...was,
                  kind,
                  document: fits ? written : was.document,
                }));
              }}
            >
              <option value="organization">{t('core.clients.kind_organization')}</option>
              <option value="person">{t('core.clients.kind_person')}</option>
            </SelectField>
            {paper ? (
              numbered('document', paper)
            ) : (
              <TextField
                label={t('core.clients.document')}
                dir="ltr"
                autoComplete="off"
                maxLength={40}
                {...field('document', t('core.clients.document_help'))}
              />
            )}
            <div role="status" className="empty:hidden sm:col-span-2">
              {numbers.aboutDocument}
            </div>
            <TextField label={t('core.clients.name')} {...plain} {...field('name', t('core.clients.name_help'))} />
            {form.data.kind === 'organization' ? (
              <TextField label={t('core.clients.legal_name')} {...plain} {...field('legalName')} />
            ) : (
              <span className="max-sm:hidden" />
            )}
            <TextField
              label={t('core.clients.phone')}
              type="tel"
              dir="ltr"
              autoComplete="off"
              maxLength={40}
              {...field('phone')}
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
              label={t('core.clients.website')}
              type="url"
              dir="ltr"
              autoComplete="off"
              maxLength={300}
              {...field('website', t('core.clients.website_help'))}
            />
            <div className="min-w-0 sm:col-span-2">
              <Group label={t('core.client.groups')} hint={old('groups')} error={form.errors.groups}>
                {groups.length > 0 ? (
                  <div className="rounded-md border border-[var(--border-strong)] p-1 sm:columns-2">
                    <Choices
                      label={t('core.client.groups')}
                      options={groups.map(({ id, name }) => ({ value: id, text: name }))}
                      value={form.data.groups}
                      onChange={(value) => form.setData('groups', value)}
                    />
                  </div>
                ) : (
                  <p className={`text-sm ${MUTED}`}>
                    {t('core.clients.no_groups')}{' '}
                    {mayManage && (
                      <Link href="/app/settings/client-groups" className={ANCHOR}>
                        {t('core.clients.first_group')}
                      </Link>
                    )}
                  </p>
                )}
              </Group>
            </div>
          </div>
          <section className={PART}>
            <h2 className={H2}>{t('core.clients.address')}</h2>
            <div className="grid items-start gap-5 sm:grid-cols-6">
              <div className="sm:col-span-3">
                <SelectField
                  label={t('core.clients.country')}
                  {...field('country')}
                  onChange={(event) => {
                    forget();
                    form.setData('country', event.target.value);
                  }}
                >
                  <option value="">{t('core.clients.no_country')}</option>
                  {sortedCountries.map(({ code, name }) => (
                    <option key={code} value={code}>
                      {name}
                    </option>
                  ))}
                </SelectField>
              </div>
              <div className="sm:col-span-3">
                {postal ? (
                  numbered('postalCode', postal)
                ) : (
                  <TextField label={t('core.clients.postal_code')} {...plain} {...field('postalCode')} />
                )}
              </div>
              <p role="status" className="text-sm empty:hidden sm:col-span-6">
                {numbers.aboutPostalCode}
              </p>
              <div className="sm:col-span-4">
                <TextField label={t('core.clients.street')} {...plain} {...field('street')} />
              </div>
              <div className="sm:col-span-2">
                <TextField label={t('core.clients.number')} {...plain} {...field('number')} />
              </div>
              <div className="sm:col-span-3">
                <TextField label={t('core.clients.extra')} {...plain} {...field('extra')} />
              </div>
              <div className="sm:col-span-3">
                <TextField
                  label={t('core.clients.district')}
                  {...plain}
                  {...field('district', pack ? undefined : t('core.clients.district_help'))}
                />
              </div>
              <div className="sm:col-span-3">
                <TextField label={t('core.clients.city')} {...plain} {...field('city')} />
              </div>
              <div className="sm:col-span-3">
                <RegionField pack={pack} {...field('region')} />
              </div>
            </div>
          </section>
          <section className={PART}>
            <div>
              <h2 className={H2}>{t('core.client.ways')}</h2>
              <p className={`text-[13px] ${MUTED}`}>{t('core.clients.ways_help')}</p>
            </div>
            <div className="grid items-start gap-5 sm:grid-cols-3">
              <SelectField label={t('core.clients.locale')} {...field('locale')}>
                <option value="">{same(languageName(agency.locale))}</option>
                {locales.map((locale) => (
                  <option key={locale} value={locale}>
                    {languageName(locale)}
                  </option>
                ))}
              </SelectField>
              {currencies.length > 1 && (
                <SelectField
                  label={t('core.clients.currency')}
                  {...field(
                    'currency',
                    offered.includes(data.currency || agency.currency)
                      ? t('core.clients.currency_help')
                      : t('core.clients.currency_out'),
                  )}
                >
                  <option value="">{same(currencyName(agency.currency))}</option>
                  {currencies
                    .filter((code) => code !== agency.currency || data.currency === code)
                    .map((code) => (
                      <option key={code} value={code}>
                        {currencyText(code)}
                      </option>
                    ))}
                </SelectField>
              )}
              <SelectField label={t('core.clients.time_zone')} {...field('timeZone')}>
                <option value="">{same(zoneOf(agency.timeZone).city)}</option>
                <ZoneOptions value={form.data.timeZone} />
              </SelectField>
            </div>
          </section>
          <section className={PART}>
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
          </section>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" variant="primary" disabled={form.processing}>
              {client ? t('core.records.save') : t('core.clients.create_action')}
            </Button>
            <Link
              href={client ? `${PATH}/${client.id}` : PATH}
              className="rounded-md px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]"
            >
              {t('core.form.cancel')}
            </Link>
            {Object.keys(form.errors).length > 0 && (
              <span role="alert" className="text-xs text-[var(--status-danger)]">
                {t('core.clients.check_fields')}
              </span>
            )}
          </div>
        </form>
      </div>
    </AgencyLayout>
  );
}
