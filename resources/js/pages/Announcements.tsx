import { usePage } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { NewLink, Tabs } from '../announcements/Tabs';
import { Items, type Item } from '../announcements/read';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';
import { CARD, MUTED } from '../records/look';

/** What the agency announces to the person now. */
export default function Announcements({ mine, manages }: { mine: Item[]; manages: boolean }) {
  const { user } = usePage<SharedProps>().props;
  useFresh(['mine'], 'core');

  return (
    <AgencyLayout title={t('core.announcements.title')} actions={manages && <NewLink />}>
      <div className="space-y-5">
        {manages && <Tabs current="mine" />}
        {mine.length === 0 && (
          <p className={`${CARD} max-w-3xl p-5 text-sm ${MUTED}`}>{t('core.announcements.nothing')}</p>
        )}
        <Items list={mine} level={2} base="/app/announcements" timeZone={user.timeZone} />
      </div>
    </AgencyLayout>
  );
}
