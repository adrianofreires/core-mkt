import { usePage } from '@inertiajs/react';
import { currencyName, currentLocale, formatDateTime, languageName, t } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

export default function Home() {
  const { agency } = usePage<SharedProps>().props;
  const details = [
    [t('core.home.domain'), agency.domain],
    [t('core.home.language'), languageName(currentLocale())],
    [t('core.home.time_zone'), agency.timeZone],
    [t('core.home.currency'), currencyName(agency.currency)],
    [t('core.home.now'), formatDateTime(new Date(), agency.timeZone)],
  ];

  return (
    <AgencyLayout title={t('core.nav.home')} subtitle={t('core.home.description')}>
      <dl className="max-w-md divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] px-6 py-2 text-sm">
        {details.map(([label, value]) => (
          <div key={label} className="flex items-baseline justify-between gap-4 py-2.5">
            <dt className="text-[var(--text-secondary)]">{label}</dt>
            <dd className="min-w-0 break-words text-end tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
    </AgencyLayout>
  );
}
