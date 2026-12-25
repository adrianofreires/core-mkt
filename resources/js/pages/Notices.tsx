import { Link, router, usePage } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { useLive } from '../live';
import { MarkAll, NoNotices, NoticeRows, Which } from '../notices/NoticeRows';
import { NoticesLayout } from '../notices/NoticesLayout';
import type { NoticeList } from '../notices/types';
import { CARD, LINK, MUTED } from '../records/look';

export default function NoticesPage({ notices, more, onlyUnread, later, until }: NoticeList) {
  const { unread, status } = usePage<SharedProps>().props;
  const address = (values: Record<string, string>) => {
    const query = new URLSearchParams({ ...(onlyUnread && { unread: '1' }), ...values }).toString();

    return query ? `/app/notices?${query}` : '/app/notices';
  };

  useLive((topic) => {
    if (topic === 'notices' && !later) router.reload({ only: ['notices', 'more', 'until', 'unread'] });
  });

  return (
    <NoticesLayout tab="notices" status={status}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Which
          onlyUnread={onlyUnread}
          unread={unread}
          onSelect={(only) => router.get('/app/notices', only ? { unread: '1' } : {}, { preserveScroll: true })}
        />
        {unread > 0 && <MarkAll until={until} />}
      </div>
      <div className={`${CARD} pb-2`}>
        {notices.length > 0 ? <NoticeRows list={notices} /> : <NoNotices any={onlyUnread || later} />}
      </div>
      {(more || later) && (
        <div className="flex flex-wrap gap-2">
          {later && (
            <Link href={address({})} className={LINK}>
              {t('core.notices.first_page')}
            </Link>
          )}
          {more && (
            <Link href={address({ after: notices[notices.length - 1].id })} className={LINK}>
              {t('core.notices.next_page')}
            </Link>
          )}
        </div>
      )}
      <p className={`text-start text-xs ${MUTED}`}>{t('core.notices.kept')}</p>
    </NoticesLayout>
  );
}
