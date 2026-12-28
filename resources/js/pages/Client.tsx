import type { FormEvent } from 'react';
import { Link, router, useForm, usePage } from '@inertiajs/react';
import { Avatar, Button, CheckboxField, Notice, Tag, countryName, t } from '../../../web/ui-kit';
import type { DataScope } from '../components/DataScopeField';
import { ClientHistory, type History } from '../components/ClientHistory';
import { LogoField } from '../components/LogoField';
import { Reminders } from '../records/extras/Reminders';
import type { About } from '../records/extras/reminders';
import { Comments } from '../records/comments/Comments';
import type { Talk } from '../records/comments/talk';
import { useFresh } from '../records/fresh';
import { CustomCard, Incomplete } from '../records/CustomCard';
import type { CustomValue, Option } from '../records/types';
import { useSaid } from '../records/Offered';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

export interface Client {
  id: string;
  kind: 'organization' | 'person';
  name: string;
  legalName: string;
  /** ISO 3166-1, or empty. */
  country: string;
  document: string;
  email: string;
  phone: string;
  archived: boolean;
  /** The address of the image, or empty. */
  logo: string;
  tags: string[];
}

export interface Contact {
  id: string;
  name: string;
  jobTitle: string;
  email: string;
  phone: string;
  tags: string[];
}

interface Colleague {
  id: string;
  name: string;
  email: string;
  dataScope: DataScope;
  assigned: boolean;
}

interface ClientProps {
  client: Client;
  contacts: Contact[];
  /** Those of the agency, for their colors. */
  tags: Option[];
  canEdit: boolean;
  /** Only for whoever may choose who works with the client. */
  team?: Colleague[];
  /** What the person keeps about the client. */
  about: About;
  talk: Talk;
  history: History;
  custom: { values: CustomValue[]; missing: string[] };
}

const SECTION = 'space-y-4 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-5 text-start';
const ACTION =
  'rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]';

export default function ClientPage(props: ClientProps) {
  const { client, contacts, tags, canEdit, team, about, talk, history, custom } = props;
  const { errors } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const { notice, bar } = useSaid();
  useFresh(['client', 'contacts', 'about', 'talk', 'history', 'custom'], 'core');
  const path = `/app/clients/${client.id}`;
  const details = [
    [t('core.clients.kind'), t(`core.clients.kind_${client.kind}`)],
    [t('core.clients.legal_name'), client.legalName],
    [t('core.clients.country'), client.country && countryName(client.country)],
    [t('core.clients.document'), client.document],
  ].filter(([, value]) => value);

  return (
    <AgencyLayout
      title={client.name}
      actions={
        canEdit && (
          <Link href={`${path}/edit`} className={ACTION}>
            {t('core.clients.edit_action')}
          </Link>
        )
      }
    >
      <div className="max-w-3xl space-y-6">
        <Link href="/app/clients" className="block text-start text-sm text-[var(--text-secondary)] underline">
          {t('core.clients.back')}
        </Link>
        {notice}
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        {client.archived && <Notice tone="warning">{t('core.clients.archived')}</Notice>}
        <Incomplete missing={custom.missing} />

        <section className={SECTION}>
          <h2 className="text-sm font-semibold">{t('core.clients.details')}</h2>
          {canEdit ? (
            <LogoField path={path} name={client.name} logo={client.logo} />
          ) : (
            client.logo && <Avatar name={client.name} image={client.logo} square />
          )}
          <dl className="space-y-2 text-sm">
            {details.map(([label, value]) => (
              <div key={label} className="flex flex-wrap gap-x-4">
                <dt className="w-full sm:w-40 text-[var(--text-secondary)]">{label}</dt>
                <dd className="min-w-0 break-words tabular-nums">
                  <bdi>{value}</bdi>
                </dd>
              </div>
            ))}
          </dl>
          <Reach email={client.email} phone={client.phone} />
          <Tags names={client.tags} all={tags} />
        </section>

        <CustomCard values={custom.values} />

        <section className={SECTION}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold">{t('core.clients.contacts')}</h2>
            {canEdit && (
              <Link href={`${path}/contacts/new`} className={ACTION}>
                {t('core.contacts.create')}
              </Link>
            )}
          </div>
          {contacts.length === 0 ? (
            <p className="text-sm text-[var(--text-secondary)]">{t('core.clients.no_contacts')}</p>
          ) : (
            <ul className="divide-y divide-[var(--border-subtle)]">
              {contacts.map((contact) => (
                <li key={contact.id} className="flex flex-wrap items-center justify-between gap-4 py-3">
                  <div className="min-w-0 space-y-1">
                    <p className="text-sm font-medium break-words">
                      <bdi>{contact.name}</bdi>
                    </p>
                    {contact.jobTitle && (
                      <p className="text-xs break-words text-[var(--text-secondary)]">
                        <bdi>{contact.jobTitle}</bdi>
                      </p>
                    )}
                    <Reach email={contact.email} phone={contact.phone} />
                    <Tags names={contact.tags} all={tags} />
                  </div>
                  {canEdit && (
                    <Link
                      href={`${path}/contacts/${contact.id}`}
                      aria-label={t('core.contacts.edit_named', { name: contact.name })}
                      className="rounded-md px-3 py-2 text-sm font-medium text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]"
                    >
                      {t('core.clients.edit_action')}
                    </Link>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>

        <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
          <Reminders about={{ key: about.key, id: client.id, texts: '', due: '' }} list={about.reminders} />
        </div>

        <Comments talk={talk} titled />

        {team && <Team path={path} team={team} />}

        <ClientHistory history={history} />

        {canEdit && (
          <section className={SECTION}>
            {client.archived ? (
              <Button onClick={() => router.delete(`${path}/archive`)}>{t('core.clients.restore')}</Button>
            ) : (
              <>
                <p className="text-sm text-[var(--text-secondary)]">{t('core.clients.archive_help')}</p>
                <Button onClick={() => router.post(`${path}/archive`)}>{t('core.clients.archive')}</Button>
              </>
            )}
          </section>
        )}
        {bar}
      </div>
    </AgencyLayout>
  );
}

function Tags({ names, all }: { names: string[]; all: Option[] }) {
  if (names.length === 0) return null;

  return (
    <p className="flex flex-wrap gap-1.5">
      {names.map((name) => (
        <Tag key={name} name={name} color={all.find((tag) => tag.value === name)?.color} />
      ))}
    </p>
  );
}

function Reach({ email, phone }: { email: string; phone: string }) {
  if (!email && !phone) return null;

  return (
    <p className="flex flex-wrap gap-x-4 gap-y-1 text-sm break-words">
      {email && (
        <a href={`mailto:${email}`} className="min-w-0 underline">
          <bdi>{email}</bdi>
        </a>
      )}
      {phone && (
        <a href={`tel:${phone.replace(/[^+\d]/g, '')}`} className="tabular-nums underline">
          <bdi>{phone}</bdi>
        </a>
      )}
    </p>
  );
}

function Team({ path, team }: { path: string; team: Colleague[] }) {
  const form = useForm({ team: team.filter((colleague) => colleague.assigned).map(({ id }) => id) });
  const hints: Partial<Record<DataScope, string>> = {
    all: t('core.clients.team_sees_all'),
    own_only: t('core.clients.team_own_only'),
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.put(`${path}/team`);
  };

  return (
    <form onSubmit={submit} className={SECTION}>
      <fieldset className="space-y-3">
        <legend className="mb-3 text-sm font-semibold">{t('core.clients.team')}</legend>
        <p className="text-sm text-[var(--text-secondary)]">{t('core.clients.team_help')}</p>
        {team.map((colleague) => (
          <CheckboxField
            key={colleague.id}
            label={colleague.name}
            hint={hints[colleague.dataScope]}
            checked={form.data.team.includes(colleague.id)}
            onChange={(event) =>
              form.setData(
                'team',
                event.target.checked
                  ? [...form.data.team, colleague.id]
                  : form.data.team.filter((id) => id !== colleague.id),
              )
            }
          />
        ))}
      </fieldset>
      <Button type="submit" disabled={form.processing}>
        {t('core.clients.team_save')}
      </Button>
    </form>
  );
}
