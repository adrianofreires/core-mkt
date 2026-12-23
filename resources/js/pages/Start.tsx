import '../../../web/ui-kit/tokens.css';
import { currencyName, currentLocale, formatDateTime, languageName, t } from '../../../web/ui-kit';

interface StartProps {
  agency: { name: string; currency: string; timeZone: string };
  domain: string;
}

export default function Start({ agency, domain }: StartProps) {
  const details = [
    [t('core.start.domain'), domain],
    [t('core.start.language'), languageName(currentLocale())],
    [t('core.start.time_zone'), agency.timeZone],
    [t('core.start.currency'), currencyName(agency.currency)],
    [t('core.start.now'), formatDateTime(new Date(), agency.timeZone)],
  ];

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--surface-canvas)] px-6 py-10 text-[var(--text-primary)]">
      <main className="w-full max-w-md space-y-6 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-6 text-start">
        <div className="space-y-1">
          <h1 className="text-xl font-semibold tracking-tight">{agency.name}</h1>
          <p className="text-sm text-[var(--text-secondary)]">{t('core.start.description')}</p>
        </div>
        <dl className="divide-y divide-[var(--border-subtle)] text-sm">
          {details.map(([label, value]) => (
            <div key={label} className="flex items-baseline justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{label}</dt>
              <dd className="min-w-0 break-words text-end tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
      </main>
    </div>
  );
}
