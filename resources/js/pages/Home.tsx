import { usePage } from '@inertiajs/react';
import { currencyName, currentLocale, formatDateTime, formatList, languageName, t } from '../../../web/ui-kit';
import { AtHome, type Item } from '../announcements/read';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { useFresh } from '../records/fresh';

interface HomeProps {
  announcements: Item[];
  /** The person takes care of the announcements. */
  announces: boolean;
}

export default function Home({ announcements, announces }: HomeProps) {
  const { agency, user } = usePage<SharedProps>().props;
  useFresh(['announcements'], 'core');
  const details = [
    [t('core.home.domain'), agency.domain],
    [t('core.home.language'), languageName(currentLocale())],
    [t('core.home.time_zone'), agency.timeZone],
    [t('core.home.currency'), formatList(agency.currencies.map((one) => currencyName(one)))],
    [t('core.home.now'), formatDateTime(new Date(), agency.timeZone)],
  ];

  return (
    <AgencyLayout title={t('core.nav.home')} subtitle={t('core.home.description')}>
      <div className="space-y-6">
        <AtHome list={announcements} base="/app/announcements" timeZone={user.timeZone} manages={announces} />
        <dl className="max-w-md divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] px-6 py-2 text-sm">
          {details.map(([label, value]) => (
            <div key={label} className="flex items-baseline justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{label}</dt>
              <dd className="min-w-0 break-words text-end tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
      </div>
    </AgencyLayout>
  );
}
