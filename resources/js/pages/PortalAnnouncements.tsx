import { Link, usePage } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { Items, type Item } from '../announcements/read';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL, PORTAL_ANNOUNCEMENTS, PORTAL_H1 } from '../portal/look';
import { BACK } from '../portal/works';
import { useFresh } from '../records/fresh';
import { CARD, MUTED } from '../records/look';

/** What the agency announces to the client now. */
export default function PortalAnnouncements({ mine }: { mine: Item[] }) {
  const { user, agency, portal } = usePage<PortalProps>().props;
  useFresh(['mine']);

  return (
    <PortalLayout>
      <div className="space-y-6">
        <div>
          <Link href={PORTAL} className={BACK}>
            {t('core.announcements.back')}
          </Link>
          <h1 className={PORTAL_H1}>{t('core.announcements.title')}</h1>
        </div>
        {mine.length === 0 && (
          <p className={`${CARD} max-w-3xl p-5 text-sm ${MUTED}`}>{t('core.announcements.nothing')}</p>
        )}
        <Items
          list={mine}
          level={2}
          base={PORTAL_ANNOUNCEMENTS}
          timeZone={user.timeZone}
          from={agency.name}
          looking={portal.preview}
        />
      </div>
    </PortalLayout>
  );
}
