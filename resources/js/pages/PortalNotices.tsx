import { Link, usePage } from '@inertiajs/react';
import { Button, t } from '../../../web/ui-kit';
import { PortalLayout, type PortalProps } from '../layouts/PortalLayout';
import { PORTAL_ACCOUNT, PORTAL_H1 } from '../portal/look';
import { NoNotices, Rows, markRead, type Told } from '../portal/notices';
import { useFresh } from '../records/fresh';
import { CARD, LINK, MUTED } from '../records/look';

/** Every notice of a contact, which the bell opens. */
export default function PortalNotices({ notices, days }: { notices: Told[]; days: number }) {
  const { unread } = usePage<PortalProps>().props;
  useFresh(['notices']);

  return (
    <PortalLayout>
      <div className="mx-auto max-w-2xl space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h1 className={PORTAL_H1}>{t('core.heard.title')}</h1>
          <div className="flex flex-wrap items-center gap-3">
            {unread > 0 && <Button onClick={() => markRead()}>{t('core.heard.mark')}</Button>}
            <Link href={PORTAL_ACCOUNT} className={LINK}>
              {t('core.heard.choose')}
            </Link>
          </div>
        </div>
        <div className={`${CARD} overflow-hidden pb-2`}>
          {notices.length > 0 ? <Rows list={notices} /> : <NoNotices />}
        </div>
        <p className={`text-xs ${MUTED}`}>{t('core.heard.kept', { days })}</p>
      </div>
    </PortalLayout>
  );
}
