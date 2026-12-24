import { useState, type FormEvent } from 'react';
import { Link, router } from '@inertiajs/react';
import { Avatar, Button, TextField, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';

const PATH = '/app/clients';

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
}

interface ClientsProps {
  clients: Client[];
  /** There is another page after this one. */
  more: boolean;
  laterPage: boolean;
  search: string;
  archived: boolean;
  canEdit: boolean;
  /** False for whoever sees only part of the clients. */
  seesAll: boolean;
}

export default function Clients({ clients, more, laterPage, search, archived, canEdit, seesAll }: ClientsProps) {
  const [text, setText] = useState(search);
  const address = (query: { search?: string; archived?: boolean; after?: string }) => {
    const params = new URLSearchParams();
    if (query.search) params.set('search', query.search);
    if (query.archived) params.set('archived', '1');
    if (query.after) params.set('after', query.after);

    return params.size > 0 ? `${PATH}?${params}` : PATH;
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    router.get(address({ search: text.trim(), archived }));
  };

  const nothing = search
    ? t('core.clients.no_match')
    : archived
      ? t('core.clients.empty_archived')
      : seesAll
        ? t('core.clients.empty')
        : t('core.clients.empty_limited');

  return (
    <AgencyLayout
      title={t('core.nav.clients')}
      subtitle={seesAll ? t('core.clients.description') : t('core.clients.description_limited')}
      actions={
        canEdit && (
          <Link
            href={`${PATH}/new`}
            className="rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]"
          >
            {t('core.clients.create')}
          </Link>
        )
      }
    >
      <div className="max-w-3xl space-y-6">
        <form role="search" onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div className="min-w-0 flex-1 basis-64">
            <TextField
              label={t('core.clients.search')}
              type="search"
              name="search"
              maxLength={100}
              value={text}
              onChange={(event) => setText(event.target.value)}
            />
          </div>
          <Button type="submit">{t('core.clients.search_action')}</Button>
        </form>

        {clients.length === 0 ? (
          <p className="text-start text-sm text-[var(--text-secondary)]">{nothing}</p>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]">
            {clients.map((client) => (
              <li key={client.id}>
                <Link
                  href={`${PATH}/${client.id}`}
                  className="flex items-center gap-3 px-5 py-4 text-start hover:bg-[var(--surface-subtle)]"
                >
                  <Avatar name={client.name} image={client.logo} square />
                  <span className="min-w-0 flex-1 space-y-1">
                    <span className="block text-sm font-medium break-words">
                      <bdi>{client.name}</bdi>
                    </span>
                    {(client.legalName || client.email) && (
                      <span className="block text-xs break-words text-[var(--text-secondary)]">
                        {client.legalName && <bdi>{client.legalName}</bdi>}
                        {client.legalName && client.email && ' · '}
                        {client.email && <bdi>{client.email}</bdi>}
                      </span>
                    )}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}

        <div className="flex flex-wrap gap-4 text-start text-sm text-[var(--text-secondary)]">
          {laterPage && (
            <Link href={address({ search, archived })} className="underline">
              {t('core.clients.first_page')}
            </Link>
          )}
          {more && (
            <Link href={address({ search, archived, after: clients.at(-1)?.id })} className="underline">
              {t('core.clients.next_page')}
            </Link>
          )}
          <Link href={address({ archived: !archived })} className="underline">
            {archived ? t('core.clients.show_active') : t('core.clients.show_archived')}
          </Link>
        </div>
      </div>
    </AgencyLayout>
  );
}
