import { useState } from 'react';
import {
  Avatar,
  Button,
  IconButton,
  IconPencil,
  IconPlay,
  IconStop,
  ProgressBar,
  formatDate,
  formatMoney,
  t,
  type Money,
} from '../../../web/ui-kit';
import { Amounts, apartText } from '../money/Amounts';
import { CARD, H2, MUTED } from '../records/look';
import { rateText } from './EntryDialog';
import { RunningClock, useHours } from './Hours';
import { clock } from './time';
import type { Entry, HoursOf } from './types';

const FEW = 4;

interface HoursCardProps {
  card: HoursOf;
  title: string;
  /** The title of the record that this one is a part of. */
  whole?: string;
  finished?: boolean;
}

const hourly = ({ amount, currency }: Money) => formatMoney(amount, currency);

/** The time that a record took, on its page. */
export function HoursCard({ card, title, whole, finished }: HoursCardProps) {
  const hours = useHours();
  const [all, setAll] = useState(false);
  if (!hours) return null;

  const { spent, planned, money, entries } = card;
  const over = planned > 0 && spent > planned;
  const on = hours.isOn(card);
  const subject = { key: card.key, id: card.id, title, whole };

  return (
    <section aria-label={t('core.hours.card')} className={`${CARD} space-y-3 p-5`}>
      <h2 className={H2}>{t('core.hours.card')}</h2>
      <div className="space-y-2">
        <p className="text-sm tabular-nums">
          <span className="text-xl font-semibold">{clock(spent)}</span>{' '}
          <span className={MUTED}>
            {planned ? t('core.hours.of_planned', { time: clock(planned) }) : t('core.hours.not_planned')}
          </span>
        </p>
        {planned > 0 && <ProgressBar value={Math.min(100, (spent / planned) * 100)} />}
        {over && (
          <p className="text-xs font-medium text-[var(--status-warning)]">
            {t('core.hours.over', { time: clock(spent - planned) })}
          </p>
        )}
        {card.parts && spent > 0 && (
          <p className={`text-xs tabular-nums ${MUTED}`}>
            {t('core.hours.split', { own: clock(card.own), parts: clock(spent - card.own) })}
          </p>
        )}
      </div>
      {card.can && (
        <div className="flex flex-wrap gap-2">
          {(on || !finished) && (
            <Button onClick={() => (on ? hours.stop() : hours.start(subject))}>
              {on ? <IconStop /> : <IconPlay />}
              {on ? t('core.hours.stop_short') : t('core.hours.start_short')}
              {on && <RunningClock />}
            </Button>
          )}
          <Button onClick={() => hours.log(subject)}>{t('core.hours.log')}</Button>
        </div>
      )}
      {card.client && (money || !card.billable) && (
        <div className="flex items-start gap-2 border-t border-[var(--border-subtle)] pt-3 text-sm">
          <p className="min-w-0 flex-1">
            {money && card.billable ? (
              <>
                <span className="font-medium tabular-nums">
                  <Amounts all={money.worth} />
                </span>
                <span className={`block text-xs tabular-nums ${MUTED}`}>
                  {card.from === 'person'
                    ? t('core.hours.rate_each')
                    : rateText(card.from, hourly(money.rate.amount ? money.rate : money.above), card.part)}
                  {money.worth.length > 1 && ` · ${apartText(money.worth)}`}
                  {money.blank > 0 && ` · ${t('core.hours.blank', { time: clock(money.blank) })}`}
                </span>
              </>
            ) : (
              <span className={MUTED}>{t('core.hours.not_billable')}</span>
            )}
          </p>
          {money && !card.part && (
            <Button variant="ghost" className="-my-1.5" onClick={() => hours.setValue({ card })}>
              {t('core.hours.change_value')}
            </Button>
          )}
        </div>
      )}
      {entries.length > 0 && (
        <div className="border-t border-[var(--border-subtle)] pt-2">
          <ul>
            {(all ? entries : entries.slice(0, FEW)).map((entry) => (
              <Line key={entry.id} entry={entry} on={card.id} onEdit={() => hours.edit(entry)} />
            ))}
          </ul>
          {entries.length > FEW && (
            <Button variant="ghost" className="-ms-3" onClick={() => setAll(!all)}>
              {all ? t('core.hours.show_less') : t('core.hours.show_entries', { count: entries.length })}
            </Button>
          )}
        </div>
      )}
      {card.hidden && <p className={`text-xs ${MUTED}`}>{t('core.hours.own_only')}</p>}
    </section>
  );
}

function Line({ entry, on, onEdit }: { entry: Entry; on: string; onEdit: () => void }) {
  const day = formatDate(entry.day);

  return (
    <li className="flex items-start gap-2.5 py-1.5 text-sm">
      <Avatar name={entry.name} team />
      <span className="min-w-0 flex-1">
        <span className="flex justify-between gap-2">
          <bdi className="truncate">{entry.name}</bdi>
          <span className="tabular-nums">{clock(entry.minutes)}</span>
        </span>
        <span className={`block text-xs break-words ${MUTED}`}>
          {entry.record === on ? day : t('core.hours.day_in', { day, name: entry.title || t('core.hours.unseen') })}
          {entry.charged && !entry.billable && ` · ${t('core.hours.not_billable')}`}
          {entry.note && <bdi className="block">{entry.note}</bdi>}
        </span>
      </span>
      {entry.can && (
        <span className="-my-0.5">
          <IconButton
            label={t('core.hours.change_one', { time: clock(entry.minutes), person: entry.name, day })}
            onClick={onEdit}
          >
            <IconPencil />
          </IconButton>
        </span>
      )}
    </li>
  );
}
