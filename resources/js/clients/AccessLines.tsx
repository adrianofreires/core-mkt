import { usePage } from '@inertiajs/react';
import { Avatar, t } from '../../../web/ui-kit';
import { moment } from '../components/ClientHistory';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import type { Line } from './vault';

/** Lines of the record. Told says also which access, where they are of many. */
export function AccessLines({ lines, told = false }: { lines: Line[]; told?: boolean }) {
  const { timeZone } = usePage<SharedProps>().props.user;

  return (
    <ul className="divide-y divide-[var(--border-subtle)] text-start text-sm">
      {lines.map((line) => {
        const person = line.person || t('core.notices.someone');

        return (
          <li key={line.id} className={`flex items-start gap-3 py-3 ${told ? 'px-5' : ''}`}>
            <Avatar name={person} team={!line.ofClient} />
            <p className="min-w-0 break-words">
              <bdi className="font-medium">{person}</bdi>
              {line.ofClient && <span className={MUTED}>{t('core.access.of_the_client')}</span>}{' '}
              {t(`core.access.did_${line.deed}`)}
              {told && `: ${t('core.access.of_client', { access: line.access, client: line.clientName })}`}
              <span className={`block text-xs tabular-nums ${MUTED}`}>
                {[moment(line.at, timeZone), line.gone && t('core.access.gone')].filter(Boolean).join(' · ')}
              </span>
            </p>
          </li>
        );
      })}
    </ul>
  );
}
