import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { IconChevronRight, Switch, formatDate, formatDateTime, moduleText, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, MUTED } from '../records/look';
import { todayIn } from '../records/repeat';
import { SettingsLayout } from '../settings/SectionLayout';
import { AUTOMATIONS, hourText, resultOf, sentenceOf, timeText, type Automation } from '../settings/automations';

export default function SettingsAutomations({ automations }: { automations: Automation[] }) {
  const { agency } = usePage<SharedProps>().props;
  const [busy, setBusy] = useState('');
  const today = todayIn(agency.timeZone);
  const turn = (id: string, on: boolean) =>
    router.put(
      `${AUTOMATIONS}/${id}/enabled`,
      { on, list: true },
      { preserveScroll: true, onStart: () => setBusy(id), onFinish: () => setBusy('') },
    );

  /** What a rule that is on did, or when it starts. */
  const line = ({ last, next, kind }: Automation) => {
    if (last?.failed) {
      const moment = formatDateTime(last.at, agency.timeZone);

      return next?.retry
        ? t('core.automations.failed_line', { moment, time: timeText(next.retry, agency.timeZone) })
        : `${moment} · ${resultOf(last)}`;
    }
    if (last) return `${formatDateTime(last.at, agency.timeZone)} · ${resultOf(last)}`;
    if (!next || kind === 'timer') return '';
    const hour = hourText(next.hour);

    return next.day === today
      ? t('core.automations.starts_today', { hour })
      : t('core.automations.starts', { date: formatDate(next.day), hour });
  };

  return (
    <SettingsLayout help={t('core.automations.help')}>
      {[...new Set(automations.map((one) => one.group))].map((group) => (
        <section key={group} aria-label={moduleText(group)} className="space-y-2 text-start">
          <h3 className={`text-xs font-medium ${MUTED}`}>{moduleText(group)}</h3>
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {automations
              .filter((one) => one.group === group)
              .map((one) => (
                <li
                  key={one.id}
                  className="relative flex items-center gap-2 py-3 ps-4 pe-2 hover:bg-[var(--surface-subtle)]"
                >
                  <div className="min-w-0 flex-1 text-sm">
                    <Link
                      href={`${AUTOMATIONS}/${one.id}`}
                      className="font-medium after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-[var(--accent-solid)]"
                    >
                      {moduleText(one.texts)}
                    </Link>
                    <p className={`break-words ${MUTED}`}>
                      {one.enabled ? sentenceOf(one) : moduleText(`${one.texts}_about`)}
                    </p>
                    {one.enabled && line(one) && (
                      <p
                        className={`mt-0.5 text-xs tabular-nums ${one.last?.failed ? 'text-[var(--status-danger)]' : MUTED}`}
                      >
                        {line(one)}
                      </p>
                    )}
                  </div>
                  <Switch
                    on={one.enabled}
                    label={moduleText(one.texts)}
                    disabled={busy === one.id}
                    onChange={(on) => turn(one.id, on)}
                  />
                  <IconChevronRight className={`size-4 shrink-0 rtl:-scale-x-100 max-md:hidden ${MUTED}`} />
                </li>
              ))}
          </ul>
        </section>
      ))}
    </SettingsLayout>
  );
}
