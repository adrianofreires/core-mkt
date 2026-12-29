import { useRef, useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  IconChevronDown,
  IconChevronUp,
  IconGrip,
  IconMore,
  IconOut,
  IconTrash,
  Menu,
  ModuleIcon,
  ProgressBar,
  TextField,
  formatDate,
  formatNumber,
  moduleText,
  t,
  useDismiss,
} from '../../../web/ui-kit';
import { hourChoices, useHours } from '../hours/Hours';
import { linesOf } from './checklists';
import { Choices } from './Choices';
import { Conflict } from './Conflict';
import { FlowPanel, UseFlow } from './flow/FlowPanel';
import { useHold } from './fresh';
import { CARD, H2, INPUT, MUTED } from './look';
import { inTurn } from './queue';
import { CommentsSign, MarkText, People, RecordCell, StatusIcon, TimeSign, TONES } from './RecordCell';
import { useSorting } from './sorting';
import { optionText, type Kind, type Panel, type Option, type Part, type Parts } from './types';
import { choicesOf, doneOf } from './parts';
import type { RecordActions } from './useRecordActions';

const MAX_NAME = 160;

type Field = 'people' | 'due' | 'hours';

interface PartsPanelProps {
  panel: Panel & { parts: Parts };
  kind: Kind;
  /** The address of the actions of the record. */
  actions: string;
  /** What a person does to any record, and so to each part. */
  own: RecordActions;
  /** The title of the record. */
  whole: string;
}

/** The records inside this one: the steps of a workflow, or a list. */
export function PartsPanel(props: PartsPanelProps) {
  return props.panel.parts.flow ? <FlowPanel {...props} /> : <PartList {...props} />;
}

/** Each part has what changes most often in it. */
function PartList({ panel, kind, actions, own, whole }: PartsPanelProps) {
  const { path, texts, canWrite, deletion } = kind;
  const statuses = kind.statuses ?? [];
  const { list, minutes, late, due, max, people, people_hint: peopleHint } = panel.parts;
  const divides = !!panel.add;
  const hours = useHours();
  const [adding, setAdding] = useState(false);
  const [title, setTitle] = useState('');
  const [said, setSaid] = useState('');
  const [error, setError] = useState<string>();
  const [clash, setClash] = useState<{ text: string; insist: () => void }>();
  // The new order shows at once, until the server says the same.
  const [ahead, setAhead] = useState<string[]>();
  const rows = useRef<HTMLUListElement>(null);
  const label = moduleText(panel.label);

  const options = (after?: () => void) => ({
    preserveScroll: true,
    preserveState: true,
    onError: (errors: Record<string, string>) => setError(Object.values(errors)[0]),
    onFinish: after,
  });
  const run = (action: string, values: Record<string, string[]>, after?: () => void) => {
    setError(undefined);
    inTurn((done) =>
      router.post(
        `${actions}/${action}`,
        { values },
        options(() => {
          after?.();
          done();
        }),
      ),
    );
  };
  const save = (part: Part, field: Field, value: string[], insist = false) => {
    const seen = seenIn(part)[field];
    if (!insist && value.join() === seen.join()) return;
    setError(undefined);
    setClash(undefined);
    inTurn((done) =>
      router.patch(
        `${path}/${part.id}`,
        { values: { [field]: value }, ...(!insist && { seen: { [field]: seen } }) },
        {
          ...options(done),
          onError: ({ conflict, ...errors }) => {
            if (conflict) setClash({ text: conflict, insist: () => save(part, field, value, true) });
            else setError(Object.values(errors)[0]);
          },
        },
      ),
    );
  };
  const add = (titles: string[]) => {
    if (titles.length === 0) return;
    setTitle('');
    run('part_add', { titles });
  };

  const known = ahead ? list.toSorted((a, b) => ahead.indexOf(a.id) - ahead.indexOf(b.id)) : list;
  const sorting = useSorting(
    known.map(({ id }) => id),
    rows,
    ({ id, before, at }) => {
      const order = known.map((part) => part.id).filter((one) => one !== id);
      setAhead([...order.slice(0, at), id, ...order.slice(at)]);
      const text = known.find((part) => part.id === id)?.title ?? '';
      setSaid(t('core.checklist.moved', { text, position: at + 1, count: list.length }));
      run('part_move', { part: [id], before: [before] }, () => setAhead(undefined));
    },
  );
  useHold(!!sorting.dragged || !!title);

  if (list.length === 0 && !adding) {
    return (
      <section className={`${CARD} space-y-3 p-5`}>
        <h2 className={H2}>{label}</h2>
        <p className={`max-w-[65ch] text-sm ${MUTED}`}>
          {moduleText(`${texts}${divides ? 'parts_help' : 'parts_none'}`)}
        </p>
        <div className="flex flex-wrap gap-2">
          {divides && <Button onClick={() => setAdding(true)}>{moduleText(`${texts}part_create`)}</Button>}
          {divides && !!panel.parts.flows?.length && (
            <UseFlow flows={panel.parts.flows} due={due} actions={actions} onError={setError} />
          )}
        </div>
        {error && (
          <p role="alert" className={`text-sm ${TONES.danger}`}>
            {error}
          </p>
        )}
      </section>
    );
  }

  const { done, total } = doneOf(list, statuses);

  return (
    <section aria-label={label} className={CARD}>
      <p role="status" className="sr-only">
        {said}
      </p>
      <div className="space-y-3 p-5 pb-3">
        <div className="flex items-center gap-2">
          <h2 className={`flex-1 ${H2}`}>{label}</h2>
          <span className={`text-xs tabular-nums ${MUTED}`}>
            {total > 0 && t('core.records.progress', { done, total })}
            {minutes > 0 &&
              `${total > 0 ? ', ' : ''}${moduleText(`${texts}parts_sum`, { hours: formatNumber(minutes / 60) })}`}
          </span>
        </div>
        {total > 0 && <ProgressBar value={(done / total) * 100} />}
      </div>
      <ul ref={rows}>
        {sorting.sort(known).map((part) => {
          const status = statuses.find((one) => one.value === part.status);
          const names = part.people ?? [];
          const subject = { key: texts.slice(0, -1), id: part.id, title: part.title, whole };
          const clocks = part.time?.can ? hourChoices(hours, subject, status?.final) : [];
          const faces = <People names={names} compact />;
          const day = part.cells?.find((cell) => cell.kind === 'date');
          const date = part.due ? (
            <RecordCell cell={day ?? { kind: 'date', text: part.due }} statuses={statuses} compact />
          ) : (
            <span className={MUTED}>{t('core.board.no_due')}</span>
          );
          const estimate = part.minutes ? (
            <span className="whitespace-nowrap tabular-nums">
              {t('core.records.hours', { hours: formatNumber(part.minutes / 60) })}
            </span>
          ) : (
            <span className={MUTED}>{t('core.parts.no_hours')}</span>
          );
          const ask = (field: string, value: string) =>
            t('core.parts.change', { field, name: part.title, value: value || t('core.parts.nothing') });

          return (
            <li
              key={part.id}
              data-id={part.id}
              className={`grid grid-cols-[1.75rem_2.25rem_minmax(0,1fr)_auto] items-center gap-x-1 border-t border-[var(--border-subtle)] py-1.5 ps-2 pe-3 text-sm md:grid-cols-[1.5rem_2.25rem_minmax(0,1fr)_5.5rem_8.5rem_4rem_2.25rem] ${sorting.dragged === part.id ? 'bg-[var(--surface-subtle)]' : 'hover:bg-[var(--surface-subtle)]'}`}
            >
              {divides ? (
                <button
                  type="button"
                  aria-label={t('core.checklist.move', { text: part.title })}
                  title={t('core.checklist.drag')}
                  {...sorting.handle(part.id)}
                  className={`inline-flex h-9 w-6 cursor-grab touch-none items-center justify-center rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] active:cursor-grabbing max-md:h-10 max-md:w-7 ${MUTED}`}
                >
                  <IconGrip />
                </button>
              ) : (
                <span />
              )}
              {status && part.own ? (
                <Menu
                  label={t('core.records.status_of', { name: part.title, status: optionText(status) })}
                  icon={<StatusIcon status={status} />}
                  className="has-[[aria-expanded=true]]:z-20"
                  choices={choicesOf(statuses, part.status).map((one) => ({
                    id: one.value,
                    label: optionText(one),
                    icon: <StatusIcon status={one} />,
                    checked: one === status,
                    onSelect: () => own.setStatus(part, one),
                  }))}
                />
              ) : (
                <span title={status && optionText(status)} className="inline-flex justify-center">
                  {status && <StatusIcon status={status} />}
                  <span className="sr-only">{status && optionText(status)}</span>
                </span>
              )}
              <span className="min-w-0 py-1.5">
                <Link
                  href={`${path}/${part.id}`}
                  className={`font-medium break-words underline-offset-4 hover:underline ${status?.final ? MUTED : ''}`}
                >
                  <bdi>{part.title}</bdi>
                </Link>
                {(part.mark || !!part.items || !!part.comments || !!part.time?.spent) && (
                  <span className={`mt-0.5 flex flex-wrap items-center gap-x-3 text-xs ${MUTED}`}>
                    {part.mark && <MarkText mark={part.mark} />}
                    {!!part.items && (
                      <span className="inline-flex items-center gap-1 tabular-nums">
                        <ModuleIcon name="square-check" className="size-3.5" />
                        <span className="sr-only">{t('core.board.checklist')}</span>
                        {t('core.records.progress', { done: part.done ?? 0, total: part.items })}
                      </span>
                    )}
                    <TimeSign time={part.time} />
                    <CommentsSign count={part.comments} />
                  </span>
                )}
              </span>
              <span className="max-md:col-start-3 max-md:row-start-2 max-md:-ms-1.5 max-md:flex max-md:items-center max-md:gap-2 md:contents">
                {people ? (
                  <PeoplePop
                    label={ask(t('core.board.people'), names.join(', '))}
                    face={faces}
                    hint={peopleHint && moduleText(peopleHint)}
                    options={people}
                    value={part.members}
                    onDone={(value) => save(part, 'people', value)}
                  />
                ) : (
                  <span className={FACE}>{faces}</span>
                )}
                {part.own ? (
                  <Pop label={ask(t('core.board.due'), part.due ? formatDate(part.due) : '')} end face={date}>
                    {(close) => (
                      <ValueForm
                        label={t('core.board.due')}
                        type="date"
                        value={part.due ?? ''}
                        onSave={(value) => {
                          close();
                          save(part, 'due', value ? [value] : []);
                        }}
                        extra={
                          part.due && (
                            <Button
                              variant="ghost"
                              onClick={() => {
                                close();
                                save(part, 'due', []);
                              }}
                            >
                              {t('core.parts.clear_due')}
                            </Button>
                          )
                        }
                      />
                    )}
                  </Pop>
                ) : (
                  <span className={FACE}>{date}</span>
                )}
                {part.own ? (
                  <Pop
                    label={ask(t('core.parts.hours'), part.minutes ? formatNumber(part.minutes / 60) : '')}
                    end
                    face={estimate}
                  >
                    {(close) => (
                      <ValueForm
                        label={t('core.parts.hours')}
                        type="number"
                        value={seenIn(part).hours[0] ?? ''}
                        onSave={(value) => {
                          close();
                          save(part, 'hours', value ? [value] : []);
                        }}
                      />
                    )}
                  </Pop>
                ) : (
                  <span className={FACE}>{estimate}</span>
                )}
              </span>
              <span className="has-[[aria-expanded=true]]:z-20 max-md:col-start-4 max-md:row-start-1">
                {!divides && clocks.length > 0 && (
                  <Menu
                    label={t('core.checklist.actions', { name: part.title })}
                    icon={<IconMore />}
                    choices={clocks}
                  />
                )}
                {divides && (
                  <Menu
                    label={t('core.checklist.actions', { name: part.title })}
                    icon={<IconMore />}
                    choices={[
                      ...clocks,
                      {
                        id: 'up',
                        label: t('core.checklist.move_up'),
                        icon: <IconChevronUp />,
                        onSelect: () => sorting.step(part.id, -1),
                      },
                      {
                        id: 'down',
                        label: t('core.checklist.move_down'),
                        icon: <IconChevronDown />,
                        onSelect: () => sorting.step(part.id, 1),
                      },
                      ...(canWrite
                        ? [
                            {
                              id: 'out',
                              label: moduleText(`${texts}part_out`),
                              icon: <IconOut />,
                              onSelect: () =>
                                inTurn((next) =>
                                  router.post(`${path}/${part.id}/actions/part_out`, { values: {} }, options(next)),
                                ),
                            },
                          ]
                        : []),
                      ...(deletion
                        ? [
                            {
                              id: 'delete',
                              label: t('core.records.delete'),
                              icon: <IconTrash />,
                              onSelect: () => own.remove(part),
                            },
                          ]
                        : []),
                    ]}
                  />
                )}
              </span>
            </li>
          );
        })}
      </ul>
      {divides && list.length < max && (
        <form
          className="flex items-start gap-2 border-t border-[var(--border-subtle)] px-5 py-3"
          onSubmit={(event) => {
            event.preventDefault();
            add(title.trim() ? [title.trim()] : []);
          }}
        >
          <input
            autoFocus={adding}
            aria-label={moduleText(`${texts}part_new`)}
            placeholder={moduleText(`${texts}part_new_help`)}
            autoComplete="off"
            maxLength={MAX_NAME}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            onPaste={(event) => {
              const lines = linesOf(event.clipboardData.getData('text'));
              if (lines.length < 2) return;
              event.preventDefault();
              add([...linesOf(title), ...lines]);
            }}
            className={`min-h-10 flex-1 max-md:min-h-11 ${INPUT}`}
          />
          <Button type="submit" className="min-h-10 max-md:min-h-11" disabled={!title.trim()}>
            {t('core.form.add_tag')}
          </Button>
        </form>
      )}
      {error && (
        <p role="alert" className={`border-t border-[var(--border-subtle)] px-5 py-3 text-sm ${TONES.danger}`}>
          {error}
        </p>
      )}
      {late > 0 && due && (
        <p className={NOTE}>{moduleText(`${texts}parts_late`, { count: late, date: formatDate(due) })}</p>
      )}
      {!divides && <p className={NOTE}>{moduleText(`${texts}parts_read_only`)}</p>}
      {clash && (
        <Conflict
          text={clash.text}
          onInsist={clash.insist}
          onDrop={() => {
            setClash(undefined);
            router.reload();
          }}
        />
      )}
    </section>
  );
}

const NOTE = `border-t border-[var(--border-subtle)] px-5 py-3 text-xs ${MUTED}`;
const FACE = 'inline-flex min-h-9 items-center px-1.5 text-[13px]';

/** What the fields of a part have, as its own form sends them. */
const seenIn = (part: Part): Record<Field, string[]> => ({
  people: part.members,
  due: part.due ? [part.due] : [],
  hours: part.minutes ? [String(part.minutes / 60)] : [],
});

interface PopProps {
  label: string;
  face: ReactNode;
  /** Near the end of a phone. */
  end?: boolean;
  onClose?: () => void;
  children: (close: () => void) => ReactNode;
}

/** A value that opens a small panel to change it. */
function Pop({ label, face, end, onClose, children }: PopProps) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  const close = () => {
    setOpen(false);
    onClose?.();
  };
  useDismiss(box, open, close);
  useHold(open);

  return (
    <span ref={box} className="relative inline-flex">
      <button
        type="button"
        aria-label={label}
        aria-expanded={open}
        onClick={() => (open ? close() : setOpen(true))}
        className={`${FACE} rounded-md text-start hover:bg-[var(--surface-canvas)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10`}
      >
        {face}
      </button>
      {open && (
        <span
          role="group"
          aria-label={label}
          className={`absolute end-0 top-full z-30 mt-1 block w-64 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-2 shadow-[var(--shadow-lg)] ${end ? 'max-md:w-52' : 'max-md:start-0 max-md:end-auto'}`}
        >
          {children(close)}
        </span>
      )}
    </span>
  );
}

interface PeoplePopProps {
  label: string;
  face: ReactNode;
  hint?: string;
  options: Option[];
  value: string[];
  onDone: (value: string[]) => void;
}

/** Chooses people, and saves them all when it closes. */
function PeoplePop({ label, face, hint, options, value, onDone }: PeoplePopProps) {
  const [draft, setDraft] = useState<string[]>();

  return (
    <Pop
      label={label}
      face={face}
      onClose={() => {
        if (draft) onDone(draft);
        setDraft(undefined);
      }}
    >
      {() => (
        <span className="block max-h-72 overflow-y-auto">
          <Choices
            label={t('core.board.people')}
            options={options.map((one) => ({ ...one, as: 'person' }))}
            value={draft ?? value}
            onChange={setDraft}
          />
          {hint && <span className={`block px-2 pt-1 text-xs ${MUTED}`}>{hint}</span>}
        </span>
      )}
    </Pop>
  );
}

interface ValueFormProps {
  label: string;
  type: 'date' | 'number';
  value: string;
  extra?: ReactNode;
  onSave: (value: string) => void;
}

function ValueForm({ label, type, value, extra, onSave }: ValueFormProps) {
  const [now, setNow] = useState(value);

  return (
    <form
      noValidate
      className="space-y-3 p-1"
      onSubmit={(event) => {
        event.preventDefault();
        onSave(now);
      }}
    >
      <TextField
        label={label}
        type={type}
        autoFocus
        value={now}
        {...(type === 'number' && { min: 0, step: 'any', inputMode: 'decimal' as const })}
        onChange={(event) => setNow(event.target.value)}
      />
      <span className="flex flex-wrap gap-2">
        <Button type="submit">{t('core.records.save')}</Button>
        {extra}
      </span>
    </form>
  );
}
