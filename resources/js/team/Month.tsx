import type { ReactNode } from 'react';
import { Link } from '@inertiajs/react';
import { formatDate, t, type Money } from '../../../web/ui-kit';
import { clock } from '../hours/time';
import type { Entry, Total } from '../hours/types';
import { Amounts } from '../money/Amounts';
import { dayAs } from '../records/boards/days';
import { CARD, H2, LINK, MUTED } from '../records/look';

export interface MonthOf {
  first: string;
  last: string;
  previous: string;
  /** Empty in the month of today. */
  next: string;
  minutes: number;
  /** What the person works until today, without the holidays. */
  goal: number;
  /** Only for whoever sees values. */
  worth?: Money[];
  clients: Total[] | null;
  entries: Entry[];
  /** There is time in records that whoever looks does not see. */
  hidden: boolean;
}

/** What someone logged in a month. The sheet of hours has the rest. */
export function Month({ month, member, path }: { month: MonthOf; member: string; path: string }) {
  const clients = month.clients ?? [];
  const top = Math.max(1, ...clients.map(({ minutes }) => minutes));
  const facts: [string, ReactNode][] = [
    [t('core.member.logged'), clock(month.minutes)],
    [month.next ? t('core.member.goal') : t('core.member.goal_until_today'), clock(month.goal)],
    ...(month.worth === undefined ? [] : [[t('core.member.worth'), <Amounts key="worth" all={month.worth} />] as [string, ReactNode]]),
  ];

  return (
    <>
      <section className={`${CARD} space-y-5 p-5`}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className={`${H2} first-letter:uppercase`}>{dayAs(month.first, { month: 'long', year: 'numeric' })}</h2>
          <div className="flex gap-2">
            <Link href={`${path}/hours?day=${month.previous}`} preserveScroll className={LINK}>
              {t('core.board.previous_month')}
            </Link>
            {month.next && (
              <Link href={`${path}/hours?day=${month.next}`} preserveScroll className={LINK}>
                {t('core.board.next_month')}
              </Link>
            )}
          </div>
        </div>
        <dl className="flex flex-wrap gap-x-10 gap-y-3">
          {facts.map(([name, value]) => (
            <div key={name}>
              <dt className={`text-xs ${MUTED}`}>{name}</dt>
              <dd className="text-xl font-semibold tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
        {clients.length > 0 && (
          <div className="space-y-2">
            <h3 className={`text-xs font-medium ${MUTED}`}>{t('core.member.by_client')}</h3>
            <ul className="space-y-2.5">
              {clients.map((client) => (
                <li key={client.id} className="text-[13px]">
                  <p className="flex justify-between gap-3">
                    <bdi className="min-w-0 break-words">{client.name}</bdi>
                    <span className="tabular-nums">{clock(client.minutes)}</span>
                  </p>
                  <div aria-hidden="true" className="mt-1 h-1.5 rounded-full bg-[var(--surface-subtle)]">
                    <div
                      className="h-full rounded-full bg-[var(--accent-solid)]"
                      style={{ width: `${(client.minutes / top) * 100}%` }}
                    />
                  </div>
                </li>
              ))}
            </ul>
          </div>
        )}
        {month.hidden && <p className={`text-xs ${MUTED}`}>{t('core.member.hours_hidden')}</p>}
      </section>
      <section className={CARD}>
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] py-3 ps-5 pe-3">
          <h2 className={H2}>{t('core.member.last_entries')}</h2>
          <Link href={`/app/hours/team?person=${member}&day=${month.first}..${month.last}`} className={LINK}>
            {t('core.member.open_sheet')}
          </Link>
        </div>
        {month.entries.length === 0 ? (
          <p className={`px-5 py-10 text-center text-sm ${MUTED}`}>{t('core.member.no_hours')}</p>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {month.entries.map((entry) => (
              <li key={entry.id} className="flex items-center gap-4 px-5 py-2.5 text-[13px]">
                <span className="min-w-0 flex-1">
                  <bdi className="block break-words">{entry.title || t('core.hours.unseen')}</bdi>
                  <span className={`block text-xs tabular-nums ${MUTED}`}>
                    {formatDate(entry.day)}
                    {entry.place && (
                      <>
                        {' · '}
                        <bdi>{entry.place}</bdi>
                      </>
                    )}
                  </span>
                </span>
                <span className="tabular-nums">{clock(entry.minutes)}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}
