import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { Button, Dialog, IconMore, Menu, SelectField, t } from '../../../web/ui-kit';
import { CARD, H2, LINK, MUTED, PRIMARY_LINK } from '../records/look';
import type { Option } from '../records/types';
import { ContactDrawer, type Editing } from './ContactDrawer';
import { Face, Reach, Tags } from './parts';
import { speaks, type Client, type Contact, type Ways } from './types';

interface ContactsProps {
  client: Client;
  agency: Ways;
  contacts: Contact[];
  tags: Option[];
  /** The form that is open, by its own address. */
  editing?: Editing;
  path: string;
  canEdit: boolean;
}

/** Who speaks for the client, with the main one first. */
export function Contacts({ client, agency, contacts, tags, editing, path, canEdit }: ContactsProps) {
  const [leaving, setLeaving] = useState<Contact>();
  const here = `${path}/contacts`;
  const go = (address: string) => router.visit(address, { preserveState: true, preserveScroll: true });
  const create = (look: string) => (
    <Link href={`${here}/new`} preserveState preserveScroll className={look}>
      {t('core.contacts.create')}
    </Link>
  );

  return (
    <>
      <section aria-labelledby="contacts" className={CARD}>
        <div className="flex min-h-14 items-center justify-between gap-2 border-b border-[var(--border-subtle)] py-2 ps-5 pe-3">
          <h2 id="contacts" className={H2}>
            {t('core.clients.contacts')}
          </h2>
          {canEdit && contacts.length > 0 && create(LINK)}
        </div>
        {contacts.length === 0 ? (
          <div className="space-y-4 px-5 py-10 text-center">
            <p className="text-sm font-medium">{t('core.contacts.none')}</p>
            <p className={`mx-auto max-w-[45ch] text-sm ${MUTED}`}>{t('core.contacts.none_help')}</p>
            {canEdit && <p>{create(PRIMARY_LINK)}</p>}
          </div>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {contacts.map((contact) => (
              <li key={contact.id} className="flex items-start gap-3 py-3 ps-5 pe-3">
                <Face name={contact.name} image={contact.photo} />
                <div className="min-w-0 flex-1 space-y-1 text-[13px]">
                  <div>
                    <p className="flex flex-wrap items-center gap-x-2 text-sm">
                      <bdi className="font-medium break-words">{contact.name}</bdi>
                      {contact.main && (
                        <span className="rounded border border-[var(--border-strong)] px-1.5 py-0.5 text-xs">
                          {t('core.contacts.main_badge')}
                        </span>
                      )}
                    </p>
                    {(contact.jobTitle || contact.locale) && (
                      <p className={`break-words ${MUTED}`}>
                        {[contact.jobTitle, contact.locale && speaks(contact.locale)].filter(Boolean).join(' · ')}
                      </p>
                    )}
                    <Reach email={contact.email} phone={contact.phone} />
                  </div>
                  <Tags names={contact.tags} all={tags} />
                </div>
                {canEdit && (
                  <Menu
                    label={t('core.contacts.options', { name: contact.name })}
                    icon={<IconMore />}
                    choices={[
                      {
                        id: 'edit',
                        label: t('core.clients.edit_action'),
                        onSelect: () => go(`${here}/${contact.id}`),
                      },
                      ...(contact.main
                        ? []
                        : [
                            {
                              id: 'main',
                              label: t('core.contacts.make_main'),
                              onSelect: () => router.post(`${here}/${contact.id}/main`, {}, { preserveScroll: true }),
                            },
                          ]),
                      {
                        id: 'delete',
                        label: t('core.contacts.delete'),
                        onSelect: () => setLeaving(contact),
                      },
                    ]}
                  />
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
      {editing && canEdit && (
        <ContactDrawer
          key={editing.contact?.id ?? 'new'}
          editing={editing}
          tags={tags}
          path={here}
          language={client.locale || agency.locale}
          main={contacts.find((contact) => contact.main)}
          onClose={() => go(here)}
        />
      )}
      {leaving && (
        <DeleteContact
          contact={leaving}
          others={contacts.filter(({ id }) => id !== leaving.id)}
          path={here}
          onClose={() => setLeaving(undefined)}
        />
      )}
    </>
  );
}

interface DeleteContactProps {
  contact: Contact;
  others: Contact[];
  path: string;
  onClose: () => void;
}

/** Asks before, and who speaks for the client from then on. */
function DeleteContact({ contact, others, path, onClose }: DeleteContactProps) {
  const [next, setNext] = useState(others[0]?.id ?? '');
  const replaced = contact.main && others.length > 0;

  return (
    <Dialog title={t('core.contacts.delete_question', { name: contact.name })} onClose={onClose}>
      <p className="text-sm">{t('core.contacts.delete_help')}</p>
      {replaced && (
        <SelectField
          label={t('core.contacts.next_main')}
          value={next}
          onChange={(event) => setNext(event.target.value)}
        >
          {others.map(({ id, name }) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </SelectField>
      )}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button
          variant="danger"
          onClick={() => {
            onClose();
            router.delete(`${path}/${contact.id}${replaced ? `?next=${next}` : ''}`, {
              preserveScroll: true,
            });
          }}
        >
          {t('core.contacts.delete')}
        </Button>
      </div>
    </Dialog>
  );
}
