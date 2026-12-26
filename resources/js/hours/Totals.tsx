import { useState } from 'react';
import { Link, usePage } from '@inertiajs/react';
import { Button, formatMoney, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CARD, H2, MUTED } from '../records/look';
import { useHours } from './Hours';
import { Segments } from './Segments';
import { clock } from './time';
import type { GroupHoursOf, SummaryOf, Total } from './types';

interface Tile {
  id: string;
  name: string;
  value: string;
  about?: string;
}

function Tiles({ tiles }: { tiles: Tile[] }) {
  return (
    <dl className={`${CARD} grid grid-cols-2 gap-x-4 gap-y-4 p-5 lg:auto-cols-fr lg:grid-flow-col lg:grid-cols-none`}>
      {tiles.map(({ id, name, value, about }) => (
        <div key={id}>
          <dt className={`text-xs ${MUTED}`}>{name}</dt>
          <dd className="mt-0.5 text-xl font-semibold tabular-nums">{value}</dd>
          {about && <dd className={`text-xs tabular-nums ${MUTED}`}>{about}</dd>}
        </div>
      ))}
    </dl>
  );
}

const FEW = 6;

/** Time added up by one thing or another, the longest first. */
function Totals({ tables }: { tables: { id: string; name: string; rows: Total[] }[] }) {
  const { currency } = usePage<SharedProps>().props.agency;
  const [by, setBy] = useState(tables[0].id);
  const [all, setAll] = useState(false);
  const { rows } = tables.find(({ id }) => id === by) ?? tables[0];
  const top = Math.max(1, ...rows.map(({ minutes }) => minutes));
  if (rows.length === 0) return null;

  return (
    <section aria-label={t('core.hours.totals')} className={CARD}>
      <div className="flex flex-wrap items-center gap-2 p-4 pb-2">
        <h2 className={`me-auto ps-1 ${H2}`}>{t('core.hours.totals')}</h2>
        {tables.length > 1 && (
          <Segments
            name={t('core.hours.totals_by')}
            options={tables}
            value={by}
            onChange={(id) => {
              setBy(id);
              setAll(false);
            }}
          />
        )}
      </div>
      <ul className="pb-3">
        {(all ? rows : rows.slice(0, FEW)).map((row) => (
          <li
            key={row.id}
            className="grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-4 gap-y-1 px-5 py-2 text-sm md:grid-cols-[minmax(0,14rem)_minmax(0,1fr)_4.5rem_7rem]"
          >
            {row.href ? (
              <Link href={row.href} className="min-w-0 break-words underline-offset-4 hover:underline">
                <bdi>{row.name}</bdi>
              </Link>
            ) : (
              <bdi className="min-w-0 break-words">{row.name}</bdi>
            )}
            <span className="h-1.5 rounded-full bg-[var(--surface-subtle)] max-md:hidden">
              <span
                className="block h-full rounded-full bg-[var(--text-tertiary)]"
                style={{ width: `${(row.minutes / top) * 100}%` }}
              />
            </span>
            <span className="text-end tabular-nums">{clock(row.minutes)}</span>
            <span className={`text-end tabular-nums ${MUTED}`}>
              {row.worth !== undefined && formatMoney(row.worth, currency)}
            </span>
          </li>
        ))}
      </ul>
      {rows.length > FEW && (
        <div className="border-t border-[var(--border-subtle)] p-2">
          <Button variant="ghost" onClick={() => setAll(!all)}>
            {all ? t('core.hours.show_less') : t('core.hours.show_all', { count: rows.length })}
          </Button>
        </div>
      )}
    </section>
  );
}

/** Above the list of the hours of the team: what the filters let through. */
export function TeamSummary({ summary }: { summary: SummaryOf }) {
  const { currency } = usePage<SharedProps>().props.agency;
  const { count, minutes, billable, worth, blank, people = [], clients = [], projects = [] } = summary;
  if (count === 0) return null;

  return (
    <div className="space-y-4">
      <Tiles
        tiles={[
          { id: 'all', name: t('core.hours.logged'), value: clock(minutes), about: t('core.hours.entries', { count }) },
          {
            id: 'billable',
            name: t('core.hours.billable_yes'),
            value: clock(billable),
            about: t('core.hours.share', { share: Math.round((billable / minutes) * 100) }),
          },
          ...(worth === undefined
            ? []
            : [
                {
                  id: 'worth',
                  name: t('core.hours.value'),
                  value: formatMoney(worth, currency),
                  about: blank ? t('core.hours.blank', { time: clock(blank) }) : t('core.hours.not_invoice'),
                },
              ]),
        ]}
      />
      <Totals
        tables={[
          { id: 'people', name: t('core.hours.person'), rows: people },
          { id: 'clients', name: t('core.hours.client'), rows: clients },
          { id: 'projects', name: t('core.hours.project'), rows: projects },
        ]}
      />
    </div>
  );
}

/** The tab of a group, such as a project with its tasks. */
export function GroupHours({ group }: { group: GroupHoursOf }) {
  const hours = useHours();
  const { currency } = usePage<SharedProps>().props.agency;
  const { spent, planned, split, money, over, people, records } = group;
  let rest: string | undefined;
  if (planned) {
    rest =
      split > planned
        ? t('core.hours.split_over', { time: clock(split - planned) })
        : t('core.hours.split_left', { time: clock(planned - split) });
  }
  const tables = [
    ...(people ? [{ id: 'people', name: t('core.hours.person'), rows: people }] : []),
    { id: 'records', name: t('core.hours.record'), rows: records },
  ];

  return (
    <div className="space-y-4">
      <Tiles
        tiles={[
          {
            id: 'spent',
            name: t('core.hours.logged'),
            value: clock(spent),
            about: planned ? t('core.hours.of_group', { time: clock(planned) }) : t('core.hours.group_not_planned'),
          },
          { id: 'split', name: t('core.hours.split_title'), value: clock(split), about: rest },
          ...(money && group.client
            ? [
                {
                  id: 'worth',
                  name: t('core.hours.value'),
                  value: formatMoney(money.worth, currency),
                  about: money.rate
                    ? t('core.hours.rate_group', { rate: formatMoney(money.rate, currency) })
                    : t('core.hours.rate_each'),
                },
              ]
            : []),
        ]}
      />
      {money && group.client && hours && (
        <Button onClick={() => hours.setValue({ group })}>{t('core.hours.change_group')}</Button>
      )}
      {over.length > 0 && (
        <section aria-label={t('core.hours.overruns')} className={CARD}>
          <h2 className={`p-5 pb-2 ${H2}`}>{t('core.hours.overruns')}</h2>
          <ul className="pb-3">
            {over.map((one) => (
              <li key={one.href} className="flex items-center gap-3 px-5 py-1.5 text-sm">
                <Link href={one.href} className="min-w-0 flex-1 break-words underline-offset-4 hover:underline">
                  <bdi>{one.title}</bdi>
                </Link>
                <span className="shrink-0 text-[var(--status-warning)] tabular-nums">
                  {t('core.hours.mark', { spent: clock(one.spent), planned: clock(one.planned) })}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
      {records.length > 0 ? (
        <Totals tables={tables} />
      ) : (
        <p className={`text-sm ${MUTED}`}>{t('core.hours.group_empty')}</p>
      )}
      {group.hidden && <p className={`text-xs ${MUTED}`}>{t('core.hours.group_own_only')}</p>}
    </div>
  );
}
