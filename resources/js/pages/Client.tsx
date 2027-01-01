import { Link, router, usePage } from '@inertiajs/react';
import { IconMore, Menu, Notice, formatList, moduleText, t } from '../../../web/ui-kit';
import { BrandView } from '../clients/BrandView';
import type { Brand } from '../clients/brand';
import { Accesses } from '../clients/Accesses';
import type { Asking } from '../clients/Asking';
import type { Access, EditingAccess } from '../clients/vault';
import { Channels } from '../clients/Channels';
import type { Channel, ChannelsOut, EditingChannel } from '../clients/channels';
import { ClientHead } from '../clients/ClientHead';
import { CorrectionCard } from '../clients/Correction';
import { ClientTabs } from '../clients/ClientTabs';
import type { Editing } from '../clients/ContactDrawer';
import { Contacts } from '../clients/Contacts';
import type { ClientPortal } from '../clients/portal';
import { Notes } from '../clients/Notes';
import { Profile, type Colleague } from '../clients/Profile';
import { ANCHOR } from '../clients/parts';
import type { Client, ClientTab, Contact, Papers, Ways } from '../clients/types';
import { ClientHistory, type History } from '../components/ClientHistory';
import { useIdentityCheck } from '../components/IdentityCheck';
import type { Note } from '../components/PrivateNotes';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { Files } from '../files/Files';
import type { Folder } from '../files/files';
import type { Checked, Correction } from '../portal/company';
import { Comments } from '../records/comments/Comments';
import type { Talk } from '../records/comments/talk';
import type { About } from '../records/extras/reminders';
import { useFresh } from '../records/fresh';
import { CARD, H2, LINK, MUTED, PRIMARY_LINK } from '../records/look';
import { useSaid } from '../records/Offered';
import { RecordListing } from '../records/RecordListing';
import type { CustomValue, List, Listing, Option } from '../records/types';
import { useCreate } from '../records/useCreate';

interface ClientProps {
  client: Client;
  agencyWays: Ways;
  /** Who speaks for the client. */
  main: Contact | null;
  /** The names of the required fields that nobody filled. */
  missing: string[];
  /** What its country calls the document, or nothing without a Country Pack for it. */
  papers: Papers | null;
  tabs: ClientTab[];
  tab: string;
  canEdit: boolean;

  // Each tab brings only what it shows.
  tags?: Option[];
  custom?: CustomValue[];
  workers?: string[];
  /** What a contact asked to correct in the portal, for whoever may edit the client. */
  correction?: Correction | null;
  /** Who confirmed the data in the portal, while it is still the same. */
  checked?: Checked | null;
  team?: Colleague[];
  contacts?: Contact[];
  /** Who enters the portal, or null while the server keeps it closed. */
  portal?: ClientPortal | null;
  /** The form of a contact, of an access, or of a channel. */
  editing?: Editing | EditingAccess | EditingChannel;
  /** The records of a module. */
  children?: Listing & { list: List };
  talk?: Talk;
  files?: Folder;
  brand?: Brand;
  channels?: Channel[];
  channelsOut?: ChannelsOut;
  notes?: Note[];
  about?: About;
  accesses?: Access[];
  asking?: Asking | null;
  keepsAccesses?: boolean;
  history?: History;
}

/** A client. Above, what the team always needs. Below, one tab at a time, each with an address. */
export default function ClientPage(props: ClientProps) {
  const { client, agencyWays, main, missing, papers, tabs, tab, canEdit, tags = [], children } = props;
  const { errors, user } = usePage<SharedProps & { errors: { form?: string } }>().props;
  const { notice, bar } = useSaid();
  const { attempt, dialog } = useIdentityCheck();
  const create = useCreate(children, 'children');
  useFresh(
    [
      'client',
      'main',
      'missing',
      'papers',
      'tabs',
      'custom',
      'workers',
      'correction',
      'checked',
      'contacts',
      'portal',
      'children',
      'talk',
      'files',
      'brand',
      'channels',
      'channelsOut',
      'notes',
      'about',
      'accesses',
      'asking',
      'history',
    ],
    children?.module ?? 'core',
  );
  const path = `/app/clients/${client.id}`;
  const creates = children?.creates;

  return (
    <AgencyLayout
      title={client.name}
      actions={
        canEdit && (
          <>
            <Link href={`${path}/edit`} className={LINK}>
              {t('core.clients.edit_action')}
            </Link>
            <Menu
              label={t('core.client.more')}
              icon={<IconMore />}
              choices={[
                client.archived
                  ? {
                      id: 'restore',
                      label: t('core.clients.restore'),
                      onSelect: () => router.delete(`${path}/archive`),
                    }
                  : {
                      id: 'archive',
                      label: t('core.clients.archive'),
                      onSelect: () => router.post(`${path}/archive`),
                    },
              ]}
            />
          </>
        )
      }
    >
      <div className="space-y-5">
        <Link href="/app/clients" className={`block w-fit text-sm underline ${MUTED}`}>
          {t('core.clients.back')}
        </Link>
        {notice}
        {errors.form && <Notice tone="danger">{errors.form}</Notice>}
        <ClientHead client={client} agency={agencyWays} main={main} path={path} canEdit={canEdit} />
        {client.archived && <Notice tone="warning">{t('core.clients.archived')}</Notice>}
        {missing.length > 0 && (
          <p className={`${CARD} px-4 py-3 text-sm`}>
            {t('core.client.incomplete', { fields: formatList(missing) })}{' '}
            {canEdit && (
              <Link href={`${path}/edit`} className={ANCHOR}>
                {t('core.client.fill_now')}
              </Link>
            )}
          </p>
        )}
        {papers?.notice && (
          <p className={`${CARD} px-4 py-3 text-sm`}>
            {moduleText(papers.notice)}{' '}
            {canEdit && (
              <Link href={`${path}/edit`} className={ANCHOR}>
                {t('core.clients.fix')}
              </Link>
            )}
          </p>
        )}
        <div className="grid gap-5 lg:grid-cols-[12.5rem_minmax(0,1fr)] lg:gap-8">
          <ClientTabs tabs={tabs} current={tab} path={path} />
          <div className={`min-w-0 space-y-5 ${children ? '' : 'max-w-4xl'}`}>
            {props.correction && <CorrectionCard correction={props.correction} path={path} timeZone={user.timeZone} />}
            {props.workers && (
              <Profile
                client={client}
                agency={agencyWays}
                tags={tags}
                custom={props.custom ?? []}
                workers={props.workers}
                team={props.team}
                missing={missing}
                papers={papers}
                checked={props.checked ?? null}
                path={path}
                canEdit={canEdit}
              />
            )}
            {props.contacts && (
              <Contacts
                client={client}
                agency={agencyWays}
                contacts={props.contacts}
                tags={tags}
                editing={props.editing as Editing | undefined}
                path={path}
                canEdit={canEdit}
                portal={props.portal}
                attempt={attempt}
              />
            )}
            {children && (
              <>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h2 className={H2}>{moduleText(`${children.texts}title`)}</h2>
                  <div className="flex flex-wrap items-center gap-3">
                    <Link href={`${children.path}?client=${client.id}`} className={`text-[13px] ${ANCHOR} ${MUTED}`}>
                      {t('core.client.whole_list')}
                    </Link>
                    {creates &&
                      (children.inline ? (
                        create.button
                      ) : (
                        <Link href={`${children.path}/new?client=${client.id}`} className={PRIMARY_LINK}>
                          {moduleText(`${children.texts}create`)}
                        </Link>
                      ))}
                  </div>
                </div>
                <RecordListing key={`${tab}/${children.list.tab}`} {...children} />
              </>
            )}
            {props.brand && <BrandView key={client.id} brand={props.brand} />}
            {props.channels && (
              <Channels
                key={client.id}
                channels={props.channels}
                out={props.channelsOut}
                editing={props.editing as EditingChannel | undefined}
                client={client.id}
                path={path}
                canEdit={canEdit}
              />
            )}
            {props.files && <Files key={client.id} folder={props.files} />}
            {props.talk && <Comments key={client.id} talk={props.talk} titled />}
            {props.notes && props.about && (
              <Notes notes={props.notes} about={props.about} client={client.id} path={path} />
            )}
            {props.accesses && (
              <Accesses
                key={client.id}
                accesses={props.accesses}
                editing={props.editing as EditingAccess | undefined}
                path={path}
                keeps={!!props.keepsAccesses}
                asking={props.asking}
                client={client.id}
                attempt={attempt}
              />
            )}
            {props.history && <ClientHistory history={props.history} />}
          </div>
        </div>
        {bar}
      </div>
      {create.drawer}
      {dialog}
    </AgencyLayout>
  );
}
