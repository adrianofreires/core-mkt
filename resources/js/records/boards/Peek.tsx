import { useState, type ReactNode } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  SelectField,
  TextField,
  formatDate,
  formatNumber,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { WaitsFor } from '../flow/Waiting';
import { PartOf } from '../PartOf';
import { choicesOf, shareOf } from '../parts';
import { People } from '../RecordCell';
import { optionText, type Card, type Status } from '../types';
import { Client, clientName, statusOf, type Change } from './card';

interface PeekProps {
  card: Card;
  statuses: Status[];
  texts: string;
  /** The page of the record. */
  address: string;
  change: (card: Card, change: Change) => void;
  onClose: () => void;
}

const Line = ({ name, children }: { name: string; children: ReactNode }) => (
  <>
    <dt className={MUTED}>{name}</dt>
    <dd className="min-w-0">{children}</dd>
  </>
);

/** What a card opens: enough to answer a question, or to change a date, without leaving the board. */
export function Peek({ card, statuses, texts, address, change, onClose }: PeekProps) {
  const before = { status: card.status ?? '', start: card.start ?? '', due: card.due ?? '' };
  const [now, setNow] = useState(before);
  const share = shareOf(card, statuses);
  const wrong = !!now.start && !!now.due && now.due < now.start;
  // Only what the person changed, because someone else may be changing the rest.
  const next: Change = Object.fromEntries(
    Object.entries(now).filter(([name, value]) => value !== before[name as keyof Change]),
  );
  const same = Object.keys(next).length === 0;
  const day = (date: string) => (date ? formatDate(date) : t('core.board.no_date'));

  return (
    <Dialog title={card.title} onClose={onClose}>
      {card.for && (
        <p className={`-mt-2 flex flex-wrap items-center gap-1.5 text-sm ${MUTED}`}>
          <Client cell={card.for} />
          <bdi>{clientName(card.for)}</bdi>
          {card.within && <bdi className="basis-full">{card.within}</bdi>}
        </p>
      )}
      {card.part_of && (
        <p className="-mt-2 flex text-sm">
          <PartOf whole={card.part_of} texts={texts} path={address.slice(0, address.lastIndexOf('/'))} />
        </p>
      )}
      {card.waits && <WaitsFor waits={card.waits} icon />}
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (same || wrong) return;
          onClose();
          change(card, next);
        }}
      >
        {card.own && (
          <>
            <SelectField
              label={moduleText(`${texts}status`)}
              value={now.status}
              onChange={(event) => setNow({ ...now, status: event.target.value })}
            >
              {choicesOf(statuses, card.status).map((status) => (
                <option key={status.value} value={status.value}>
                  {optionText(status)}
                </option>
              ))}
            </SelectField>
            <div className="grid grid-cols-2 gap-3">
              <TextField
                label={t('core.board.start')}
                type="date"
                value={now.start}
                onChange={(event) => setNow({ ...now, start: event.target.value })}
              />
              <TextField
                label={t('core.board.due')}
                type="date"
                value={now.due}
                error={wrong ? t('core.board.before_start') : undefined}
                onChange={(event) => setNow({ ...now, due: event.target.value })}
              />
            </div>
          </>
        )}
        <dl className="grid grid-cols-[7rem_minmax(0,1fr)] items-center gap-x-3 gap-y-2 text-sm">
          {!card.own && (
            <>
              <Line name={moduleText(`${texts}status`)}>{optionText(statusOf(statuses, card))}</Line>
              <Line name={t('core.board.start')}>{day(before.start)}</Line>
              <Line name={t('core.board.due')}>{day(before.due)}</Line>
            </>
          )}
          <Line name={t('core.board.people')}>
            <People names={card.people ?? []} compact />
          </Line>
          {card.priority && <Line name={t('core.board.priority')}>{moduleText(card.priority)}</Line>}
          {share && <Line name={moduleText(`${texts}parts`)}>{t('core.records.progress', share)}</Line>}
          {!!card.items && (
            <Line name={t('core.board.checklist')}>
              {t('core.records.progress', { done: card.done ?? 0, total: card.items })}
            </Line>
          )}
          {!!card.comments && <Line name={t('core.comments.title')}>{formatNumber(card.comments)}</Line>}
        </dl>
        {!card.own && <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}read_only`)}</p>}
        <div className="flex flex-wrap gap-2">
          {card.own && (
            <Button type="submit" variant="primary" disabled={same || wrong}>
              {t('core.records.save')}
            </Button>
          )}
          <Button onClick={() => router.visit(address)}>{moduleText(`${texts}open_one`)}</Button>
          <Button variant="ghost" onClick={onClose}>
            {card.own ? t('core.form.cancel') : t('core.records.close')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
