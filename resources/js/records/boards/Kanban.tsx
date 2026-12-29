import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { Button, IconMore, Menu, Tag, moduleText, t } from '../../../../web/ui-kit';
import { useHold } from '../fresh';
import { CARD, MUTED } from '../look';
import { WaitsFor } from '../flow/Waiting';
import { PartOf, Share } from '../PartOf';
import { choicesOf } from '../parts';
import { CommentsSign, MarkText, People, RepeatSign, StatusIcon } from '../RecordCell';
import { optionText, type Card } from '../types';
import { useCarry } from './carry';
import { Client, DueText, clientName, shortCount, type BoardProps } from './card';

interface KanbanProps extends BoardProps {
  /** How many records each status has, on the screen or not. */
  counts: Record<string, number>;
  /** Whether the filter lets a status through, and how to add it. */
  shows: (status: string) => boolean;
  onShow: (status: string) => void;
}

const FIRST = 10;
const MORE = 20;
const TAGS = 3;

/** A column for each status, in the order of the agency. The due date orders the cards, and nobody else. */
export function Kanban({ cards, statuses, texts, today, counts, shows, onShow, change, open }: KanbanProps) {
  const targets = choicesOf(statuses);
  // What someone cancelled only shows while the filter asks for it, and nobody drops a card there.
  const columns = statuses.filter((one) => !one.aside || (shows(one.value) && !!counts[one.value]));
  const [shown, setShown] = useState<Record<string, number>>({});
  const [lifted, setLifted] = useState<{ id: string; to: string }>();
  useHold(!!lifted);
  const [said, setSaid] = useState('');
  const { carried, grab } = useCarry((id, status) => {
    const card = cards.find((one) => one.id === id);
    if (card && card.status !== status) change(card, { status });
  });

  // A card that the keyboard moved is another element in its new column, and keeps the focus.
  const focus = useRef('');
  useEffect(() => {
    if (!focus.current) return;
    document.getElementById(`card-${focus.current}`)?.focus();
    focus.current = '';
  });

  const nameOf = (value: string) => {
    const status = statuses.find((one) => one.value === value);

    return status ? optionText(status) : '';
  };
  const press = (card: Card) => (event: KeyboardEvent) => {
    const from = card.status ?? '';
    const to = lifted?.id === card.id ? lifted.to : undefined;
    if (event.key === ' ') {
      event.preventDefault();
      if (!card.own) return setSaid(moduleText(`${texts}read_only`));
      if (to === undefined) {
        setLifted({ id: card.id, to: from });
        return setSaid(t('core.board.lifted', { name: card.title, status: nameOf(from) }));
      }
      setLifted(undefined);
      if (to === from) return setSaid(t('core.board.nothing'));
      focus.current = card.id;
      change(card, { status: to });
      setSaid(t('core.board.moved', { name: card.title, status: nameOf(to) }));
    } else if (to !== undefined && (event.key === 'ArrowLeft' || event.key === 'ArrowRight')) {
      event.preventDefault();
      // The columns follow the direction of the page (EM-18).
      const rtl = getComputedStyle(event.currentTarget).direction === 'rtl';
      const step = (event.key === 'ArrowRight') === rtl ? -1 : 1;
      const at = targets.findIndex((one) => one.value === to);
      const next = targets[Math.min(targets.length - 1, Math.max(0, at + step))].value;
      setLifted({ id: card.id, to: next });
      setSaid(nameOf(next));
      document.getElementById(`column-${next}`)?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    } else if (to !== undefined && (event.key === 'Escape' || event.key === 'Tab')) {
      setLifted(undefined);
      setSaid(t('core.board.nothing'));
    }
  };

  return (
    <div>
      <p aria-live="assertive" className="sr-only">
        {said}
      </p>
      <div data-scroll className="-mx-4 overflow-x-auto px-4 pb-2 md:-mx-6 md:px-6">
        <div className="flex gap-3">
          {columns.map((status) => {
            const mine = cards.filter((card) => card.status === status.value);
            const total = counts[status.value] ?? 0;
            const visible = shows(status.value);
            const list = mine.slice(0, shown[status.value] ?? FIRST);
            const over = carried?.over === status.value || lifted?.to === status.value;
            const name = optionText(status);

            return (
              <section
                key={status.value}
                id={`column-${status.value}`}
                data-drop={status.aside ? undefined : status.value}
                aria-label={`${name}, ${total}`}
                className={`min-h-72 space-y-2 rounded-lg border p-2 ${visible ? 'min-w-56 flex-1 basis-0 max-md:min-w-[80vw]' : 'w-36 shrink-0'} ${
                  over
                    ? 'border-[var(--accent-solid)] bg-[var(--surface-subtle)]'
                    : visible
                      ? 'border-transparent'
                      : 'border-dashed border-[var(--border-strong)]'
                }`}
              >
                <h2 className="flex items-center gap-2 px-1 py-1 text-start text-sm font-semibold">
                  <StatusIcon status={status} />
                  <bdi title={name} className="min-w-0 truncate">
                    {name}
                  </bdi>
                  <span className={`text-xs font-normal tabular-nums ${MUTED}`}>{shortCount(total)}</span>
                </h2>
                {!visible && (
                  <div className={`space-y-2 px-1 text-start text-xs ${MUTED}`}>
                    <p>{t('core.board.outside')}</p>
                    <button
                      type="button"
                      onClick={() => onShow(status.value)}
                      className="min-h-8 rounded font-medium text-[var(--text-primary)] underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
                    >
                      {t('core.board.show')}
                    </button>
                  </div>
                )}
                {visible &&
                  list.map((card) => (
                    <article
                      key={card.id}
                      onPointerDown={card.own ? grab(card.id) : undefined}
                      className={`${CARD} relative space-y-2 p-3 text-xs hover:border-[var(--border-strong)] ${
                        card.own ? 'cursor-grab select-none' : ''
                      } ${carried?.id === card.id || lifted?.id === card.id ? 'opacity-50' : ''}`}
                    >
                      <div className="flex items-start gap-1">
                        <div className="min-w-0 flex-1">
                          {card.for && (
                            <p className={`mb-1 flex items-center gap-1.5 text-[11px] leading-4 ${MUTED}`}>
                              <Client cell={card.for} />
                              <bdi className="min-w-0 truncate">{clientName(card.for)}</bdi>
                            </p>
                          )}
                          <button
                            type="button"
                            id={`card-${card.id}`}
                            aria-describedby={card.own ? 'board-help' : undefined}
                            onClick={() => open(card)}
                            onKeyDown={press(card)}
                            className={`text-start text-sm font-medium break-words outline-none after:absolute after:inset-0 after:rounded-lg focus-visible:after:outline-2 focus-visible:after:outline-[var(--accent-solid)] ${
                              status.final ? MUTED : ''
                            }`}
                          >
                            <bdi>{card.title}</bdi>
                          </button>
                          {card.part_of && (
                            <p className="mt-0.5 flex">
                              <PartOf whole={card.part_of} texts={texts} />
                            </p>
                          )}
                          {card.waits && <WaitsFor waits={card.waits} icon />}
                          {card.within && (
                            <p className={`mt-0.5 truncate ${MUTED}`}>
                              <bdi>{card.within}</bdi>
                            </p>
                          )}
                        </div>
                        {card.own && (
                          <span data-still className="relative z-10 -me-1.5 -mt-1.5 has-[[aria-expanded=true]]:z-20">
                            <Menu
                              label={t('core.board.move', { name: card.title })}
                              icon={<IconMore />}
                              choices={choicesOf(statuses, card.status).map((one) => ({
                                id: one.value,
                                label: optionText(one),
                                icon: <StatusIcon status={one} />,
                                checked: one.value === card.status,
                                onSelect: () => {
                                  if (one.value !== card.status) change(card, { status: one.value });
                                },
                              }))}
                            />
                          </span>
                        )}
                      </div>
                      {!!card.tags?.length && (
                        <p className="flex flex-wrap gap-1.5">
                          {card.tags.slice(0, TAGS).map((tag) => (
                            <Tag key={tag.id} name={tag.name} color={tag.color} />
                          ))}
                        </p>
                      )}
                      <div className={`flex min-h-7 items-center gap-x-2.5 ${MUTED}`}>
                        <span className="flex min-w-0 flex-1 flex-wrap gap-x-2.5">
                          <DueText card={card} statuses={statuses} today={today} />
                          {card.repeats && <RepeatSign />}
                          {card.mark && <MarkText mark={card.mark} />}
                          {card.marks?.map((mark, index) => (
                            <MarkText key={index} mark={mark} />
                          ))}
                          <Share record={card} statuses={statuses} texts={texts} short />
                          <CommentsSign count={card.comments} />
                        </span>
                        {!!card.people?.length && <People names={card.people} compact />}
                      </div>
                    </article>
                  ))}
                {visible && mine.length === 0 && (
                  <p
                    className={`rounded-lg border border-dashed border-[var(--border-subtle)] px-3 py-6 text-center text-xs ${MUTED}`}
                  >
                    {moduleText(`${texts}none`)}
                  </p>
                )}
                {visible &&
                  (list.length < mine.length ? (
                    <Button variant="ghost" onClick={() => setShown({ ...shown, [status.value]: list.length + MORE })}>
                      {t('core.board.show_more', { count: total - list.length })}
                    </Button>
                  ) : (
                    total > mine.length && (
                      <p className={`px-1 text-start text-xs ${MUTED}`}>
                        {t('core.board.not_here', { count: total - mine.length })}
                      </p>
                    )
                  ))}
              </section>
            );
          })}
        </div>
      </div>
      <p id="board-help" className={`mt-2 text-start text-xs ${MUTED}`}>
        <span className="max-md:hidden">{t('core.board.help')}</span>
        <span className="md:hidden">{t('core.board.help_touch')}</span> {t('core.board.order')}
      </p>
    </div>
  );
}
