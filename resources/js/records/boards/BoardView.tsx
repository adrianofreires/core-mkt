import { useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, IconButton, IconX, formatDate, t } from '../../../../web/ui-kit';
import { useHold } from '../fresh';
import type { Offer } from '../../layouts/AgencyLayout';
import { FinishDialog } from '../FinishDialog';
import { FLOATING } from '../look';
import { accept } from '../Offered';
import { isOpen, openParts } from '../parts';
import { optionText, type Board, type Card, type Kind, type Period, type View } from '../types';
import { finishAll } from '../useRecordActions';
import { Calendar } from './Calendar';
import type { Change } from './card';
import { Kanban } from './Kanban';
import { Peek } from './Peek';
import { Timeline } from './Timeline';

interface BoardViewProps {
  kind: Kind;
  view: View;
  board: Board;
  period: Period;
  shows: (status: string) => boolean;
  onShow: (status: string) => void;
  onPeriod: (period: Period) => void;
}

interface Said {
  text: string;
  /** It goes back to what the card had, unless someone else changed what the person did. */
  undo?: { id: string; change: Change; seen: Change };
  /** What the person wanted when someone else had changed the same thing. */
  insist?: { id: string; change: Change };
  offer?: Offer;
}

type Answer = { saved: true; message?: string; offer?: Offer } | { message: string } | { failed: string };

const FIELDS = ['status', 'start', 'due'] as const;

async function send(address: string, change: Change, seen?: Change): Promise<Answer> {
  const values = (from: Change) => Object.fromEntries(Object.entries(from).map(([name, value]) => [name, [value]]));
  try {
    const response = await fetch(`${address}/move`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ values: values(change), ...(seen && { seen: values(seen) }) }),
    });
    if (response.ok) return (await response.json()) as { saved: true };
    const answer = (await response.json()) as { message?: string; errors?: Record<string, string | string[]> };
    if (response.status === 412 && answer.message) return { message: answer.message };

    return { failed: Object.values(answer.errors ?? {}).flat()[0] ?? '' };
  } catch {
    return { failed: '' };
  }
}

/** A list in another view. What the person changes shows at once, and goes back when the server refuses it. */
export function BoardView({ kind, view, board, period, shows, onShow, onPeriod }: BoardViewProps) {
  const { path, texts } = kind;
  const statuses = kind.statuses ?? [];
  // What the person changed and the server has not shown yet.
  const [ahead, setAhead] = useState<Record<string, Change>>({});
  const [said, setSaid] = useState<Said>();
  const [finishing, setFinishing] = useState<{ card: Card; change: Change }>();
  const [peek, setPeek] = useState<string>();
  const queue = useRef(Promise.resolve());
  const waiting = useRef(0);
  useHold(Object.keys(ahead).length > 0);

  const cards = board.cards.map((card) => (ahead[card.id] ? { ...card, ...ahead[card.id] } : card));
  const latest = useRef(cards);
  latest.current = cards;
  const counts = { ...board.counts };
  for (const card of board.cards) {
    const to = ahead[card.id]?.status;
    if (!to || !card.status || to === card.status) continue;
    counts[card.status] = (counts[card.status] ?? 1) - 1;
    counts[to] = (counts[to] ?? 0) + 1;
  }

  const describe = (card: Card, change: Change): string => {
    const name = card.title;
    const status = change.status && statuses.find((one) => one.value === change.status);
    if (status) {
      const open = status.final ? (card.pending ?? 0) : 0;

      return [
        t('core.board.moved', { name, status: optionText(status) }),
        open > 0 && t('core.board.pending', { count: open }),
      ]
        .filter(Boolean)
        .join(' ');
    }
    if (change.due !== undefined && change.due !== card.due) {
      return change.due
        ? t('core.board.due_on', { name, date: formatDate(change.due) })
        : t('core.board.no_due_now', { name });
    }

    return change.start
      ? t('core.board.starts_on', { name, date: formatDate(change.start) })
      : t('core.board.no_start_now', { name });
  };

  const apply = (card: Card, wanted: Change, { insist = false, undo }: { insist?: boolean; undo?: Change } = {}) => {
    const seen: Change = {};
    for (const field of FIELDS) if (wanted[field] !== undefined) seen[field] = card[field] ?? '';
    setAhead((all) => ({ ...all, [card.id]: { ...all[card.id], ...wanted } }));
    setSaid(undo ? undefined : { text: describe(card, wanted), undo: { id: card.id, change: seen, seen: wanted } });

    // One after the other, so that a second change of the same card never arrives before the first.
    waiting.current++;
    queue.current = queue.current.then(async () => {
      const answer = await send(`${path}/${card.id}`, wanted, insist ? undefined : (undo ?? seen));
      waiting.current--;
      if ('saved' in answer) {
        const { message, offer } = answer;
        if (message && offer) setSaid((now) => now && { ...now, text: `${now.text} ${message}`, offer });
      } else if ('message' in answer) {
        setSaid({ text: `${answer.message} ${t('core.board.not_done')}`, insist: { id: card.id, change: wanted } });
      } else if ('failed' in answer) {
        setSaid({ text: answer.failed || t('core.board.failed', { name: card.title }) });
      }
      if (waiting.current > 0) return;
      router.reload({
        // The page has them now, or they were refused.
        onSuccess: () => waiting.current === 0 && setAhead({}),
        onError: () => setAhead({}),
      });
    });
  };
  const change = (card: Card, wanted: Change) => {
    const final = statuses.find((one) => one.value === wanted.status)?.final;
    if (final && isOpen(card, statuses) && openParts(card, statuses).length > 0) setFinishing({ card, change: wanted });
    else apply(card, wanted);
  };
  const again = ({ id, change: wanted }: { id: string; change: Change }, how: { insist?: boolean; undo?: Change }) => {
    const card = latest.current.find((one) => one.id === id) ?? gone.current[id];
    if (card) apply(card, wanted, how);
  };
  // A card that left the filter with a change may still come back.
  const gone = useRef<Record<string, Card>>({});
  for (const card of cards) gone.current[card.id] = card;

  const shared = { cards, statuses, texts, today: board.today, change, open: (card: Card) => setPeek(card.id) };
  const looked = peek ? cards.find((card) => card.id === peek) : undefined;

  return (
    <div>
      {view === 'board' && <Kanban {...shared} counts={counts} shows={shows} onShow={onShow} />}
      {view === 'calendar' && (
        <Calendar {...shared} period={period} undated={board.undated} more={board.more} onPeriod={onPeriod} />
      )}
      {view === 'timeline' && (
        <Timeline {...shared} groups={board.groups ?? []} undated={board.undated} more={board.more} />
      )}
      {said && (
        <div role="status" className={`mt-4 flex max-w-full flex-wrap items-center gap-2 ps-4 text-sm ${FLOATING}`}>
          <span className="min-w-0 flex-1 py-1 text-start max-md:basis-full">{said.text}</span>
          {said.undo && (
            <Button variant="ghost" onClick={() => again(said.undo!, { undo: said.undo!.seen })}>
              {t('core.board.undo')}
            </Button>
          )}
          {said.offer && (
            <Button
              onClick={() => {
                setSaid(undefined);
                accept(said.offer!);
              }}
            >
              {said.offer.label}
            </Button>
          )}
          {said.insist && (
            <Button onClick={() => again(said.insist!, { insist: true })}>{t('core.board.insist')}</Button>
          )}
          <IconButton label={t('core.board.close')} onClick={() => setSaid(undefined)}>
            <IconX />
          </IconButton>
        </div>
      )}
      {finishing && (
        <FinishDialog
          record={finishing.card}
          statuses={statuses}
          texts={texts}
          onClose={() => setFinishing(undefined)}
          onOnly={() => {
            setFinishing(undefined);
            apply(finishing.card, finishing.change);
          }}
          onAll={() => {
            setFinishing(undefined);
            finishAll(`${path}/${finishing.card.id}`);
          }}
        />
      )}
      {looked && (
        <Peek
          key={looked.id}
          card={looked}
          statuses={statuses}
          texts={texts}
          address={`${path}/${looked.id}`}
          change={change}
          onClose={() => setPeek(undefined)}
        />
      )}
    </div>
  );
}
