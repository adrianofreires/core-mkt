import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconArrow,
  IconChevronDown,
  IconChevronUp,
  IconGantt,
  IconGrip,
  IconKanban,
  IconList,
  IconMore,
  IconPencil,
  IconPlus,
  IconTrash,
  Menu,
  ProgressBar,
  moduleText,
  t,
  type MenuChoice,
} from '../../../../web/ui-kit';
import { BoardView } from '../boards/BoardView';
import { DueText } from '../boards/card';
import { useCarry } from '../boards/carry';
import { addDays, shortDay } from '../boards/days';
import { Conflict } from '../Conflict';
import { useHold } from '../fresh';
import { CARD, H2, INPUT, MUTED } from '../look';
import { isOpen } from '../parts';
import { Share } from '../PartOf';
import { inTurn } from '../queue';
import { CommentsSign, MarkText, People, RepeatSign, StatusIcon, TimeSign } from '../RecordCell';
import type { Card, Kind, Stage, Stages } from '../types';
import { DeleteStageDialog, StageDialog, type StageDraft } from './StageDialogs';
import { arranged, flat, moved, steps } from './stages';

interface StagesTabProps {
  stages: Stages;
  /** Of the records inside. */
  kind: Kind;
  colors: string[];
  /** Of the record that has the stages. */
  address: string;
  texts: string;
}

type Way = 'board' | 'list' | 'timeline';
/** What the data-drop of the column without a stage says. */
const LOOSE = 'none';
const HEAD = 'stage:';
const STAY = { preserveScroll: true, preserveState: true };

/** The records inside another one, by the stage that each one is in. */
export function StagesTab({ stages, kind, colors, address, texts }: StagesTabProps) {
  const { more, today, max, can, quick } = stages;
  const statuses = kind.statuses ?? [];
  // A small screen has no room for columns.
  const [way, setWay] = useState<Way>(() => (window.matchMedia('(width < 48rem)').matches ? 'list' : 'board'));
  const [hide, setHide] = useState(false);
  const [editing, setEditing] = useState<StageDraft>();
  const [removing, setRemoving] = useState<Stage>();
  const [adding, setAdding] = useState('');
  const [said, setSaid] = useState('');
  const [error, setError] = useState<string>();
  const [clash, setClash] = useState<{ text: string; card: Card; to: string }>();
  // What the person moved shows at once, until the server says the same.
  const [order, setOrder] = useState<string[]>();
  const [places, setPlaces] = useState<Record<string, string>>({});
  useHold(!!adding);

  const list = arranged(stages.list, order);
  const cards = stages.cards.map((card) => (card.id in places ? { ...card, group: places[card.id] } : card));

  // A grip that the keyboard moved is in another place, and keeps the focus.
  const focus = useRef('');
  useEffect(() => {
    if (!focus.current) return;
    document.getElementById(`grip-${focus.current}`)?.focus();
    focus.current = '';
  });

  const place = (id: string, to: number) => {
    const from = list.findIndex((one) => one.id === id);
    if (from < 0 || to < 0 || to >= list.length || to === from) return;
    setError(undefined);
    setOrder(moved(list, from, to).map((one) => one.id));
    setSaid(t('core.stages.placed', { name: list[from].name, at: to + 1, total: list.length }));
    inTurn((done) =>
      router.post(
        `${address}/actions/stage_move`,
        { values: { id: [id], to: [String(to)] } },
        {
          ...STAY,
          onError: (errors) => setError(Object.values(errors)[0]),
          onFinish: () => {
            setOrder(undefined);
            done();
          },
        },
      ),
    );
  };
  const put = (card: Card, to: string, insist = false) => {
    const from = card.group ?? '';
    if (to === from && !insist) return;
    setError(undefined);
    setClash(undefined);
    setPlaces((all) => ({ ...all, [card.id]: to }));
    inTurn((done) =>
      router.patch(
        `${kind.path}/${card.id}`,
        { values: { stage: [to] }, ...(!insist && { seen: { stage: [from] } }) },
        {
          ...STAY,
          onError: ({ conflict, ...errors }) => {
            if (conflict) setClash({ text: conflict, card, to });
            else setError(Object.values(errors)[0]);
          },
          onFinish: () => {
            setPlaces(({ [card.id]: _, ...rest }) => rest);
            done();
          },
        },
      ),
    );
  };
  const { carried, grab } = useCarry((id, over) => {
    if (id.startsWith(HEAD)) {
      return place(
        id.slice(HEAD.length),
        list.findIndex((one) => one.id === over),
      );
    }
    const card = cards.find((one) => one.id === id);
    if (card) put(card, over === LOOSE ? '' : over);
  });

  const blank = (): StageDraft => {
    const last = list.at(-1);
    // The first color is gray, as what has no stage.
    const vivid = colors.slice(1);

    return {
      name: '',
      about: '',
      color: vivid.find((color) => !list.some((one) => one.color === color)) ?? vivid[0],
      start: last?.due ? addDays(last.due, 1) : (stages.start ?? ''),
      due: '',
    };
  };
  const dialogs = (
    <>
      {editing && (
        <StageDialog
          address={address}
          draft={editing}
          colors={colors}
          end={stages.due}
          onClose={() => setEditing(undefined)}
        />
      )}
      {removing && (
        <DeleteStageDialog
          address={address}
          texts={texts}
          stage={removing}
          others={list.filter((one) => one.id !== removing.id)}
          onClose={() => setRemoving(undefined)}
        />
      )}
    </>
  );

  if (list.length === 0) {
    return (
      <section className={`${CARD} flex flex-col items-center gap-3 px-5 py-10 text-center`}>
        <h2 className={H2}>{moduleText(`${texts}stages_none`)}</h2>
        <p className={`max-w-[52ch] text-sm ${MUTED}`}>
          {moduleText(`${texts}stages_about`, { count: cards.length + more })}
        </p>
        {can && <Button onClick={() => setEditing(blank())}>{t('core.stages.first')}</Button>}
        {dialogs}
      </section>
    );
  }

  const loose = cards.filter((card) => !list.some((one) => one.id === card.group));
  const columns: { stage?: Stage; id: string; own: Card[] }[] = [
    ...list.map((stage) => ({ stage, id: stage.id, own: cards.filter((card) => card.group === stage.id) })),
    ...(loose.length > 0 ? [{ id: LOOSE, own: loose }] : []),
  ];
  const seen = (own: Card[]) => (hide ? own.filter((card) => isOpen(card, statuses)) : own);

  const actionsOf = (stage: Stage, at: number): MenuChoice[] => [
    ...(quick
      ? [
          {
            id: 'add',
            label: moduleText(`${kind.texts}create`),
            icon: <IconPlus />,
            onSelect: () => setAdding(stage.id),
          },
        ]
      : []),
    {
      id: 'edit',
      label: t('core.stages.edit'),
      icon: <IconPencil />,
      onSelect: () =>
        setEditing({
          id: stage.id,
          name: stage.name,
          about: stage.about ?? '',
          color: stage.color,
          start: stage.start ?? '',
          due: stage.due ?? '',
        }),
    },
    ...(at > 0
      ? [
          {
            id: 'before',
            label: t('core.stages.before'),
            icon: way === 'board' ? <IconArrow className="rotate-180 rtl:rotate-0" /> : <IconChevronUp />,
            onSelect: () => place(stage.id, at - 1),
          },
        ]
      : []),
    ...(at < list.length - 1
      ? [
          {
            id: 'after',
            label: t('core.stages.after'),
            icon: way === 'board' ? <IconArrow className="rtl:rotate-180" /> : <IconChevronDown />,
            onSelect: () => place(stage.id, at + 1),
          },
        ]
      : []),
    { id: 'delete', label: t('core.stages.delete'), icon: <IconTrash />, onSelect: () => setRemoving(stage) },
  ];
  const menuOf = (stage: Stage, at: number) => (
    <Menu
      label={t('core.stages.actions', { name: stage.name })}
      icon={<IconMore />}
      choices={actionsOf(stage, at)}
      className="has-[[aria-expanded=true]]:z-20"
    />
  );
  const moveOf = (card: Card) => (
    <Menu
      label={t('core.stages.change', { name: card.title })}
      icon={<IconMore />}
      className="has-[[aria-expanded=true]]:z-20"
      choices={[
        ...list.map((stage) => ({
          id: stage.id,
          label: stage.name,
          checked: stage.id === card.group,
          onSelect: () => put(card, stage.id),
        })),
        {
          id: LOOSE,
          label: t('core.stages.loose'),
          checked: loose.some((one) => one.id === card.id),
          onSelect: () => put(card, ''),
        },
      ]}
    />
  );
  const press = (id: string, at: number) => (event: KeyboardEvent) => {
    const by = steps(event.key, getComputedStyle(event.currentTarget).direction === 'rtl');
    if (!by) return;
    event.preventDefault();
    focus.current = id;
    place(id, at + by);
  };
  const adder = (stage: Stage) =>
    quick &&
    (adding === stage.id ? (
      <Adder
        address={`${address}/actions/${quick}`}
        label={moduleText(`${kind.texts}create`)}
        stage={stage.id}
        onClose={() => setAdding('')}
      />
    ) : (
      <button
        type="button"
        onClick={() => setAdding(stage.id)}
        className={`flex min-h-10 w-full items-center gap-2 rounded-md px-2 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11 ${MUTED}`}
      >
        <IconPlus className="size-4" />
        {moduleText(`${kind.texts}create`)}
      </button>
    ));

  const ways = [
    { id: 'board', name: t('core.views.board'), Icon: IconKanban },
    { id: 'list', name: t('core.views.list'), Icon: IconList },
    { id: 'timeline', name: t('core.views.timeline'), Icon: IconGantt },
  ] as const;

  return (
    <div className="space-y-4 text-start">
      <p aria-live="polite" className="sr-only">
        {said}
      </p>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div
          role="group"
          aria-label={t('core.views.label')}
          className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5"
        >
          {ways.map(({ id, name, Icon }) => (
            <button
              key={id}
              type="button"
              aria-pressed={way === id}
              onClick={() => setWay(id)}
              className={`inline-flex min-h-8 items-center gap-1.5 rounded px-2.5 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${way === id ? 'bg-[var(--surface-subtle)] font-medium' : MUTED}`}
            >
              <Icon className="size-4" />
              {name}
            </button>
          ))}
        </div>
        <CheckboxField
          label={t('core.stages.hide_done')}
          checked={hide}
          onChange={(event) => setHide(event.target.checked)}
        />
        {can && list.length < max && (
          <Button className="ms-auto min-h-10" onClick={() => setEditing(blank())}>
            {t('core.stages.new')}
          </Button>
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}

      {way === 'board' && (
        <>
          <div data-scroll className="-mx-4 overflow-x-auto px-4 pb-2 md:-mx-6 md:px-6">
            <div className="grid auto-cols-[minmax(15rem,1fr)] grid-flow-col gap-3 max-md:auto-cols-[82vw]">
              {columns.map(({ stage, id, own }, at) => {
                const heading = carried?.id.startsWith(HEAD);
                const over = carried?.over === id && (heading ? !!stage && carried.id !== HEAD + id : true);
                const name = stage?.name ?? t('core.stages.loose');

                return (
                  <section
                    key={id}
                    data-drop={id}
                    aria-label={name}
                    className={`min-w-0 space-y-2 rounded-lg border p-1.5 ${over ? 'border-[var(--accent-solid)] bg-[var(--surface-subtle)]' : 'border-transparent'} ${carried?.id === HEAD + id ? 'opacity-50' : ''}`}
                  >
                    <div
                      onPointerDown={stage && can ? grab(HEAD + id) : undefined}
                      className={`${CARD} relative ${stage && can ? 'cursor-grab select-none' : ''}`}
                    >
                      <span
                        aria-hidden="true"
                        className="block h-1.5 rounded-t-lg bg-[var(--border-strong)]"
                        style={{ background: stage?.color }}
                      />
                      <div className="space-y-2 p-3 pt-2 text-xs">
                        <div className="flex items-start gap-1">
                          <h2 title={stage?.about} className="min-w-0 flex-1 pt-1 text-sm font-semibold break-words">
                            <bdi>{name}</bdi>
                          </h2>
                          {stage && can && (
                            <span data-still className="-me-1.5 flex items-start">
                              <button
                                type="button"
                                id={`grip-${id}`}
                                onKeyDown={press(id, at)}
                                aria-label={t('core.stages.grip', { name, at: at + 1, total: list.length })}
                                className={`inline-flex size-9 items-center justify-center rounded opacity-0 focus-visible:opacity-100 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${MUTED}`}
                              >
                                <IconGrip className="size-4" />
                              </button>
                              {menuOf(stage, at)}
                            </span>
                          )}
                        </div>
                        {stage ? (
                          <StageFacts stage={stage} texts={texts} />
                        ) : (
                          can && <p className={MUTED}>{t('core.stages.loose_help')}</p>
                        )}
                      </div>
                    </div>
                    {seen(own).map((card) => (
                      <article
                        key={card.id}
                        onPointerDown={can ? grab(card.id) : undefined}
                        className={`${CARD} relative space-y-2 p-3 text-xs hover:border-[var(--border-strong)] ${can ? 'cursor-grab select-none' : ''} ${carried?.id === card.id ? 'opacity-50' : ''}`}
                      >
                        <div className="flex items-start gap-2">
                          <CardStatus card={card} kind={kind} />
                          <CardTitle card={card} kind={kind} />
                          {can && (
                            <span data-still className="relative z-10 -me-1.5 -mt-1.5 has-[[aria-expanded=true]]:z-20">
                              {moveOf(card)}
                            </span>
                          )}
                        </div>
                        <div className={`flex min-h-7 items-center gap-2 ${MUTED}`}>
                          <span className="flex min-w-0 flex-1 flex-wrap gap-x-2.5">
                            <DueText card={card} statuses={statuses} today={today} />
                            {card.repeats && <RepeatSign />}
                            {card.marks?.map((mark, index) => (
                              <MarkText key={index} mark={mark} />
                            ))}
                            <Share record={card} statuses={statuses} texts={kind.texts} short />
                            <CommentsSign count={card.comments} />
                          </span>
                          {!!card.people?.length && <People names={card.people} compact />}
                        </div>
                      </article>
                    ))}
                    {seen(own).length === 0 && (
                      <p
                        className={`rounded-lg border border-dashed border-[var(--border-subtle)] px-3 py-5 text-center text-xs ${MUTED}`}
                      >
                        {own.length > 0 ? t('core.stages.all_done') : moduleText(`${kind.texts}none`)}
                      </p>
                    )}
                    {stage && adder(stage)}
                  </section>
                );
              })}
            </div>
          </div>
          {can && (
            <p className={`text-xs ${MUTED}`}>
              <span className="max-md:hidden">{t('core.stages.help')}</span>
              <span className="md:hidden">{t('core.stages.help_touch')}</span>
            </p>
          )}
        </>
      )}

      {way === 'list' &&
        columns.map(({ stage, id, own }, at) => (
          <section
            key={id}
            aria-label={stage?.name ?? t('core.stages.loose')}
            className={`${CARD} border-s-4`}
            style={{ borderInlineStartColor: stage?.color ?? 'var(--border-strong)' }}
          >
            <div className="space-y-2 p-4 pb-3">
              <div className="flex items-start gap-2">
                <div className="min-w-0 flex-1">
                  <h2 className={`break-words ${H2}`}>
                    <bdi>{stage?.name ?? t('core.stages.loose')}</bdi>
                  </h2>
                  {stage?.about && (
                    <p className={`mt-0.5 max-w-[65ch] text-sm break-words whitespace-pre-line ${MUTED}`}>
                      {stage.about}
                    </p>
                  )}
                </div>
                {stage && can && <span className="-me-2 -mt-1">{menuOf(stage, at)}</span>}
              </div>
              {stage && (
                <div className="space-y-2 text-xs">
                  <StageFacts stage={stage} texts={texts} />
                </div>
              )}
            </div>
            <ul>
              {seen(own).map((card) => (
                <li
                  key={card.id}
                  className="relative flex min-h-11 items-center gap-3 border-t border-[var(--border-subtle)] py-1.5 ps-4 pe-2 text-sm hover:bg-[var(--surface-subtle)]"
                >
                  <CardStatus card={card} kind={kind} />
                  <CardTitle card={card} kind={kind} />
                  <span className="max-md:hidden">
                    {!!card.people?.length && <People names={card.people} compact />}
                  </span>
                  <span className={`shrink-0 text-xs ${MUTED}`}>
                    <DueText card={card} statuses={statuses} today={today} />
                  </span>
                  {can && <span className="relative z-10 has-[[aria-expanded=true]]:z-20">{moveOf(card)}</span>}
                </li>
              ))}
            </ul>
            {stage && quick && <div className="border-t border-[var(--border-subtle)] p-2">{adder(stage)}</div>}
          </section>
        ))}

      {way === 'timeline' && (
        <BoardView
          kind={kind}
          view="timeline"
          board={{
            today,
            cards: flat(seen(cards)).filter((card) => card.start || card.due),
            undated: flat(seen(cards)).filter((card) => !card.start && !card.due).length,
            more: 0,
            groups: [
              ...list.map(({ id, name, color, start, due }) => ({ name: id, title: name, color, start, due })),
              { name: '', title: t('core.stages.loose') },
            ],
          }}
          period={{ at: today, by: 'month' }}
          shows={() => true}
          onShow={() => undefined}
          onPeriod={() => undefined}
        />
      )}
      {more > 0 && <p className={`text-xs ${MUTED}`}>{t('core.stages.more', { count: more })}</p>}
      {clash && (
        <Conflict
          text={clash.text}
          onInsist={() => put(clash.card, clash.to, true)}
          onDrop={() => setClash(undefined)}
        />
      )}
      {dialogs}
    </div>
  );
}

const CardStatus = ({ card, kind }: { card: Card; kind: Kind }) => {
  const status = kind.statuses?.find((one) => one.value === card.status);

  return status ? <StatusIcon status={status} /> : null;
};

/** The whole card opens the record. */
const CardTitle = ({ card, kind }: { card: Card; kind: Kind }) => (
  <Link
    href={`${kind.path}/${card.id}`}
    draggable={false}
    className={`min-w-0 flex-1 text-start text-sm break-words after:absolute after:inset-0 after:rounded-lg focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-[var(--accent-solid)] ${card.muted ? MUTED : 'font-medium'}`}
  >
    <bdi>{card.title}</bdi>
  </Link>
);

function StageFacts({ stage, texts }: { stage: Stage; texts: string }) {
  const { start, due, late = 0, done, total, over = 0, planned, spent } = stage;
  const dates =
    start && due
      ? t('core.filters.range', { from: shortDay(start), to: shortDay(due) })
      : due
        ? t('core.stages.until', { date: shortDay(due) })
        : start
          ? t('core.stages.since', { date: shortDay(start) })
          : t('core.stages.no_dates');

  return (
    <>
      <p className={`flex flex-wrap gap-x-2 tabular-nums ${MUTED}`}>
        <span>{dates}</span>
        {late > 0 && (
          <span className="font-medium text-[var(--status-danger)]">{t('core.stages.late', { count: late })}</span>
        )}
      </p>
      {total > 0 && <ProgressBar value={(done / total) * 100} />}
      <p className={`flex flex-wrap justify-between gap-x-3 ${MUTED}`}>
        {total > 0 && <span className="tabular-nums">{moduleText(`${texts}stages_done`, { done, total })}</span>}
        {(!!spent || planned > 0) && spent !== undefined && <TimeSign time={{ spent, planned, can: false }} />}
      </p>
      {over > 0 && <p className={MUTED}>{moduleText(`${texts}stages_over`, { count: over })}</p>}
    </>
  );
}

interface AdderProps {
  address: string;
  label: string;
  stage: string;
  onClose: () => void;
}

/** Creates one record after the other in a stage. */
function Adder({ address, label, stage, onClose }: AdderProps) {
  const [name, setName] = useState('');
  const [error, setError] = useState<string>();
  const add = () => {
    const wanted = name.trim();
    if (!wanted) return;
    setName('');
    setError(undefined);
    inTurn((done) =>
      router.post(
        address,
        { values: { name: [wanted], stage: [stage] } },
        {
          ...STAY,
          onError: (errors) => {
            setName((now) => now || wanted);
            setError(Object.values(errors)[0]);
          },
          onFinish: done,
        },
      ),
    );
  };

  return (
    <form
      data-still
      className="space-y-2"
      onSubmit={(event) => {
        event.preventDefault();
        add();
      }}
    >
      <input
        autoFocus
        aria-label={label}
        placeholder={label}
        autoComplete="off"
        maxLength={160}
        value={name}
        onChange={(event) => setName(event.target.value)}
        onKeyDown={(event) => event.key === 'Escape' && onClose()}
        className={`w-full max-md:h-11 ${INPUT}`}
      />
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
      <span className="flex gap-1">
        <Button type="submit" disabled={!name.trim()}>
          {t('core.form.add_tag')}
        </Button>
        <Button variant="ghost" onClick={onClose}>
          {t('core.stages.close')}
        </Button>
      </span>
    </form>
  );
}
