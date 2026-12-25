import type { ReactNode } from 'react';
import { Link } from '@inertiajs/react';
import { Notice, TabLinks, t } from '../../../web/ui-kit';
import { AgencyLayout } from '../layouts/AgencyLayout';

const LINK =
  'rounded-md border border-[var(--border-strong)] px-3 py-2 text-sm font-medium hover:bg-[var(--surface-subtle)]';

/** The page of the notices and that of the reminders, as two tabs. */
export function NoticesLayout(props: { tab: 'notices' | 'reminders'; status?: string | null; children: ReactNode }) {
  return (
    <AgencyLayout
      title={t('core.notices.title')}
      actions={
        <Link href="/app/notices/preferences" className={LINK}>
          {t('core.notices.preferences')}
        </Link>
      }
    >
      <div className="max-w-3xl space-y-4">
        <TabLinks
          label={t('core.notices.title')}
          linkComponent={Link}
          current={props.tab}
          tabs={[
            { id: 'notices', label: t('core.notices.tab_notices'), href: '/app/notices' },
            { id: 'reminders', label: t('core.notices.tab_reminders'), href: '/app/reminders' },
          ]}
        />
        {props.status && <Notice tone="positive">{props.status}</Notice>}
        {props.children}
      </div>
    </AgencyLayout>
  );
}
