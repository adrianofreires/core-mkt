import { Link } from '@inertiajs/react';
import { TabLinks, t } from '../../../web/ui-kit';
import { PRIMARY_LINK } from '../records/look';

const PATH = '/app/announcements';

/** Only whoever takes care of the announcements has two pages. */
export const Tabs = ({ current }: { current: 'mine' | 'all' }) => (
  <TabLinks
    label={t('core.announcements.title')}
    current={current}
    linkComponent={Link}
    tabs={[
      { id: 'mine', label: t('core.announcements.mine'), href: PATH },
      { id: 'all', label: t('core.announcements.all'), href: `${PATH}/all` },
    ]}
  />
);

export const NewLink = () => (
  <Link href={`${PATH}/new`} className={PRIMARY_LINK}>
    {t('core.announcements.new')}
  </Link>
);
