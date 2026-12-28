import { Link } from '@inertiajs/react';
import { Avatar, formatList, t } from '../../../web/ui-kit';
import { CARD, MUTED } from '../records/look';
import { ANCHOR, Mail, Phone } from './parts';
import { apart, type Client, type Contact, type Ways } from './types';

interface ClientHeadProps {
  client: Client;
  agency: Ways;
  main: Contact | null;
  path: string;
  canEdit: boolean;
}

/** What the team looks for before anything else, above every tab. */
export function ClientHead({ client, agency, main, path, canEdit }: ClientHeadProps) {
  const different = apart(client, agency);

  return (
    <section
      aria-label={t('core.client.summary')}
      className={`${CARD} flex flex-wrap items-center gap-x-8 gap-y-3 px-5 py-4`}
    >
      <div className="flex min-w-0 items-center gap-3">
        <Avatar name={client.name} image={client.logo} square huge />
        <div className="min-w-0">
          <p className={`text-xs ${MUTED}`}>{t('core.client.groups')}</p>
          <p className="mt-0.5 text-sm font-medium break-words">
            <bdi>{client.groupNames.length > 0 ? formatList(client.groupNames) : t('core.client.no_group')}</bdi>
          </p>
        </div>
      </div>
      {different.length > 0 && (
        <div className="min-w-0 text-[13px]">
          <p className={`text-xs ${MUTED}`}>{t('core.client.different')}</p>
          <p className="mt-0.5 break-words tabular-nums">{different.join(' · ')}</p>
        </div>
      )}
      <div className="min-w-0 text-[13px] sm:ms-auto">
        <p className={`text-xs ${MUTED}`}>{t('core.client.main_contact')}</p>
        {main ? (
          <div className="mt-1 flex items-center gap-2.5">
            <Avatar name={main.name} image={main.photo} large />
            <div className="min-w-0">
              <p className="font-medium break-words">
                <bdi>{main.name}</bdi>
                {main.jobTitle && <span className={`font-normal ${MUTED}`}> · {main.jobTitle}</span>}
              </p>
              <p className="flex flex-wrap gap-x-3">
                {main.email && <Mail to={main.email} />}
                {main.phone && <Phone number={main.phone} />}
              </p>
            </div>
          </div>
        ) : (
          <p className="mt-1">
            {canEdit ? (
              <Link href={`${path}/contacts/new`} className={ANCHOR}>
                {t('core.client.add_contact')}
              </Link>
            ) : (
              t('core.client.no_main')
            )}
          </p>
        )}
      </div>
    </section>
  );
}
