import { t } from '../../../web/ui-kit';
import { LogButton } from '../hours/Hours';
import { Load } from '../hours/Load';
import { PageLinks } from '../hours/PageLinks';
import type { LoadOf, Page } from '../hours/types';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';

/** How much work waits for the team, beside the lists of what it did. */
export default function HoursPage({ load, pages }: { load: LoadOf; pages: Page[] }) {
  useFresh(['load'], 'core');

  return (
    <AgencyLayout title={t('core.hours.title')} subtitle={t('core.hours.load_about')} actions={<LogButton />}>
      <div className="space-y-4">
        <PageLinks pages={pages} current={pages[0].path} />
        <Load load={load} />
      </div>
    </AgencyLayout>
  );
}
