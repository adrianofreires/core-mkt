import { useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconCalendar,
  IconCirclePlay,
  IconLock,
  IconMore,
  IconTrash,
  IconUndo,
  IconUsers,
  Menu,
  ProgressBar,
  SelectField,
  TextAreaField,
  TextField,
  formatDate,
  formatNumber,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { hourChoices, useHours } from '../../hours/Hours';
import { Choices } from '../Choices';
import { useHold } from '../fresh';
import { CARD, H2, INPUT, MUTED } from '../look';
import { inTurn } from '../queue';
import { CommentsSign, People, StatusIcon, TONES, TimeSign } from '../RecordCell';
import { optionText, type FlowOption, type Kind, type Option, type Panel, type Part, type Parts } from '../types';
import type { RecordActions } from '../useRecordActions';
import { stateOf } from './flow';
import { MovesDialog } from './MovesDialog';
import { doneOf } from '../parts';
import { StepList, StepNotes } from './Waiting';

const MAX_WHY = 500;

interface FlowPanelProps {
  panel: Panel & { parts: Parts };
  kind: Kind;
  /** The address of the actions of the record. */
  actions: string;
  own: RecordActions;
  whole: string;
}

type Ask = { what: 'back' | 'free' | 'who' | 'due'; part: Part } | { what: 'moves' };

/** The steps of a workflow, in their order, with whose turn it is. */
export function FlowPanel({ panel, kind, actions, own, whole }: FlowPanelProps) {
  const { path, texts, canWrite, deletion } = kind;
  const statuses = kind.statuses ?? [];
  const { list, flow, late, due, max, people, people_hint: peopleHint } = panel.parts;
  const hours = useHours();
  const [ask, setAsk] = useState<Ask>();
  const [title, setTitle] = useState('');
  const [error, setError] = useState<string>();
  useHold(!!ask || !!title);

  const options = (done: () => void) => ({
    preserveScroll: true,
    preserveState: true,
    onSuccess: () => setAsk(undefined),
    onError: (errors: Record<string, string>) => {
      setAsk(undefined);
      setError(Object.values(errors)[0]);
    },
    onFinish: done,
  });
  const run = (address: string, values: Record<string, string[]> = {}) => {
    setError(undefined);
    inTurn((done) => router.post(address, { values }, options(done)));
  };
  const save = (part: Part, field: string, value: string[], seen: string[]) => {
    setError(undefined);
    inTurn((done) =>
      router.patch(`${path}/${part.id}`, { values: { [field]: value }, seen: { [field]: seen } }, options(done)),
    );
  };

  const final = statuses.find((one) => one.final);
  const doing = statuses.find((one) => one.icon === 'circle-play') ?? statuses.slice(1).find((one) => !one.final);
  const stateIn = (part: Part) => stateOf(part, statuses);
  const { done, total } = doneOf(list, statuses);
  // One button of the screen is the main one: the first step that this person may finish.
  const lead = list.find((part) => part.own && stateIn(part) === 'open');

  return (
    <section aria-label={t('core.flow.title')} className={CARD}>
      <div className="space-y-3 p-5">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className={`min-w-0 break-words ${H2}`}>
            <bdi>{t('core.flow.named', { name: flow?.name ?? '' })}</bdi>
          </h2>
          <span className={`text-xs whitespace-nowrap tabular-nums ${MUTED}`}>
            {total > 0 && t('core.records.progress', { done, total })}
          </span>
        </div>
        {total > 0 && <ProgressBar value={(done / total) * 100} />}
      </div>
      {flow?.moves && (
        <div className="flex flex-wrap items-center gap-3 border-t border-[var(--border-subtle)] px-5 py-3 text-sm">
          <span className="min-w-0 flex-1 basis-56">
            <bdi>
              {t(flow.moves.done ? 'core.flow.ended_late' : 'core.flow.ends_later', {
                name: flow.moves.step,
                date: formatDate(flow.moves.day),
              })}
            </bdi>
          </span>
          <Button onClick={() => setAsk({ what: 'moves' })}>{t('core.flow.see_moves')}</Button>
        </div>
      )}
      <ol>
        {list.map((part, at) => {
          const state = stateIn(part);
          const status = statuses.find((one) => one.value === part.status);
          const day = part.cells?.find((cell) => cell.kind === 'date');
          const isLate = state === 'open' && !!day?.days && day.days < 0;
          const subject = { key: texts.slice(0, -1), id: part.id, title: part.title, whole };
          const clocks = part.time?.can && state !== 'wait' ? hourChoices(hours, subject, status?.final) : [];
          const choices = [
            ...clocks,
            ...(state === 'open' && part.own && doing && status === statuses[0]
              ? [
                  {
                    id: 'start',
                    label: t('core.flow.start'),
                    icon: <IconCirclePlay />,
                    onSelect: () => own.setStatus(part, doing),
                  },
                ]
              : []),
            ...(part.step?.before?.length
              ? [
                  {
                    id: 'back',
                    label: t('core.flow.back'),
                    icon: <IconUndo />,
                    onSelect: () => setAsk({ what: 'back', part }),
                  },
                ]
              : []),
            ...(part.step?.frees
              ? [
                  {
                    id: 'free',
                    label: t('core.flow.free'),
                    icon: <IconLock />,
                    onSelect: () => setAsk({ what: 'free', part }),
                  },
                ]
              : []),
            ...(state !== 'done' && people
              ? [
                  {
                    id: 'who',
                    label: t('core.flow.change_who'),
                    icon: <IconUsers />,
                    onSelect: () => setAsk({ what: 'who', part }),
                  },
                ]
              : []),
            ...(state !== 'done' && canWrite
              ? [
                  {
                    id: 'due',
                    label: t('core.flow.change_due'),
                    icon: <IconCalendar />,
                    onSelect: () => setAsk({ what: 'due', part }),
                  },
                ]
              : []),
            ...(state === 'done' && part.own && doing
              ? [
                  {
                    id: 'reopen',
                    label: t('core.records.reopen'),
                    icon: <IconUndo />,
                    onSelect: () => own.setStatus(part, doing),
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
          ];

          return (
            <li key={part.id} className="relative flex gap-3 border-t border-[var(--border-subtle)] px-5 py-3.5">
              {at < list.length - 1 && (
                <span
                  aria-hidden="true"
                  className={`absolute start-[1.78rem] top-10 -bottom-3 w-px ${state === 'done' ? 'bg-[var(--border-strong)]' : 'bg-[var(--border-subtle)]'}`}
                />
              )}
              <span
                title={state === 'wait' ? t('core.flow.waiting') : status && optionText(status)}
                className="relative z-[1] mt-0.5 h-fit bg-[var(--surface-base)]"
              >
                {state === 'wait' ? (
                  <IconLock className={`size-[18px] ${MUTED}`} />
                ) : (
                  status && <StatusIcon status={status} />
                )}
                <span className="sr-only">
                  {state === 'wait' ? t('core.flow.waiting') : status && optionText(status)}
                </span>
              </span>
              <div className="min-w-0 flex-1 space-y-1">
                <Link
                  href={`${path}/${part.id}`}
                  className={`text-sm break-words underline-offset-4 hover:underline ${state === 'open' ? 'font-medium' : state === 'done' ? MUTED : ''}`}
                >
                  <bdi>{part.title}</bdi>
                </Link>
                <p className={`flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums ${MUTED}`}>
                  <People names={part.people ?? []} compact={false} />
                  {part.minutes > 0 && (
                    <span>{t('core.records.hours', { hours: formatNumber(part.minutes / 60) })}</span>
                  )}
                  {part.due && (
                    <span className={isLate ? TONES.danger : ''}>
                      {t(
                        state === 'done'
                          ? 'core.flow.was_due'
                          : isLate
                            ? 'core.flow.overdue'
                            : state === 'wait'
                              ? 'core.flow.expected'
                              : 'core.flow.until',
                        { date: formatDate(part.due) },
                      )}
                    </span>
                  )}
                  <TimeSign time={part.time} />
                  <CommentsSign count={part.comments} />
                </p>
                {part.step && state !== 'done' && <StepNotes step={part.step} />}
                {state === 'open' && part.own && final && (
                  <Button
                    variant={part === lead ? 'primary' : 'secondary'}
                    className="mt-1.5 min-h-9 max-md:min-h-11"
                    onClick={() => own.setStatus(part, final)}
                  >
                    {t('core.flow.finish')}
                  </Button>
                )}
              </div>
              {choices.length > 0 && (
                <span className="self-start has-[[aria-expanded=true]]:z-20">
                  <Menu
                    label={t('core.checklist.actions', { name: part.title })}
                    icon={<IconMore />}
                    choices={choices}
                  />
                </span>
              )}
            </li>
          );
        })}
      </ol>
      {canWrite && list.length < max && (
        <form
          className="flex items-start gap-2 border-t border-[var(--border-subtle)] px-5 py-3"
          onSubmit={(event) => {
            event.preventDefault();
            if (!title.trim()) return;
            setTitle('');
            run(`${actions}/part_add`, { titles: [title.trim()] });
          }}
        >
          <input
            aria-label={t('core.flow.new')}
            placeholder={t('core.flow.new_last')}
            autoComplete="off"
            maxLength={160}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            className={`min-h-10 min-w-0 flex-1 max-md:min-h-11 ${INPUT}`}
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
        <p className={`border-t border-[var(--border-subtle)] px-5 py-3 text-xs ${MUTED}`}>
          {moduleText(`${texts}parts_late`, { count: late, date: formatDate(due) })}
        </p>
      )}
      {ask?.what === 'moves' && flow?.moves && (
        <MovesDialog
          moves={flow.moves}
          onMove={() => run(`${actions}/dates_move`, { seen: [flow.moves!.seen] })}
          onKeep={() => run(`${actions}/dates_keep`, { seen: [flow.moves!.seen] })}
          onClose={() => setAsk(undefined)}
        />
      )}
      {ask?.what === 'back' && (
        <BackDialog
          title={ask.part.title}
          step={ask.part.step!}
          onSend={(values) => run(`${path}/${ask.part.id}/actions/step_back`, values)}
          onClose={() => setAsk(undefined)}
        />
      )}
      {ask?.what === 'free' && (
        <FreeDialog
          title={ask.part.title}
          before={ask.part.step?.waits?.title ?? ''}
          onFree={() => run(`${path}/${ask.part.id}/actions/step_free`)}
          onClose={() => setAsk(undefined)}
        />
      )}
      {ask?.what === 'who' && (
        <ValueDialog
          title={t('core.flow.who_of', { name: ask.part.title })}
          value={ask.part.members}
          onSave={(value) => save(ask.part, 'people', value, ask.part.members)}
          onClose={() => setAsk(undefined)}
        >
          {(value, set) => (
            <div className="max-h-72 overflow-y-auto">
              <Choices
                label={t('core.board.people')}
                options={(people ?? []).map((one): Option => ({ ...one, as: 'person' }))}
                value={value}
                onChange={set}
              />
              {peopleHint && <p className={`px-2 pt-1 text-xs ${MUTED}`}>{moduleText(peopleHint)}</p>}
            </div>
          )}
        </ValueDialog>
      )}
      {ask?.what === 'due' && (
        <ValueDialog
          title={t('core.flow.due_of', { name: ask.part.title })}
          value={ask.part.due ? [ask.part.due] : []}
          onSave={(value) => save(ask.part, 'due', value, ask.part.due ? [ask.part.due] : [])}
          onClose={() => setAsk(undefined)}
        >
          {(value, set) => (
            <TextField
              label={t('core.board.due')}
              type="date"
              autoFocus
              value={value[0] ?? ''}
              onChange={(event) => set(event.target.value ? [event.target.value] : [])}
            />
          )}
        </ValueDialog>
      )}
    </section>
  );
}

interface ValueDialogProps {
  title: string;
  value: string[];
  onSave: (value: string[]) => void;
  onClose: () => void;
  children: (value: string[], set: (value: string[]) => void) => ReactNode;
}

function ValueDialog({ title, value, onSave, onClose, children }: ValueDialogProps) {
  const [now, setNow] = useState(value);

  return (
    <Dialog title={title} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          onSave(now);
        }}
      >
        {children(now, setNow)}
        <Buttons onClose={onClose} disabled={now.join() === value.join()}>
          {t('core.records.save')}
        </Buttons>
      </form>
    </Dialog>
  );
}

function Buttons({ onClose, disabled, children }: { onClose: () => void; disabled?: boolean; children: ReactNode }) {
  return (
    <div className="flex flex-wrap justify-end gap-2">
      <Button variant="ghost" onClick={onClose}>
        {t('core.form.cancel')}
      </Button>
      <Button type="submit" variant="primary" disabled={disabled}>
        {children}
      </Button>
    </div>
  );
}

interface BackDialogProps {
  title: string;
  step: NonNullable<Part['step']>;
  onSend: (values: Record<string, string[]>) => void;
  onClose: () => void;
}

/** Sends the work back to a step that is done, and says why. */
export function BackDialog({ title, step, onSend, onClose }: BackDialogProps) {
  const before = step.before ?? [];
  const [to, setTo] = useState(before[0]?.value ?? '');
  const [why, setWhy] = useState('');
  const [due, setDue] = useState('');

  return (
    <Dialog title={t('core.flow.back_title', { name: title })} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          onSend({ to: [to], why: [why.trim()], due: due ? [due] : [] });
        }}
      >
        <SelectField label={t('core.flow.back_to')} value={to} onChange={(event) => setTo(event.target.value)}>
          {before.map((one) => (
            <option key={one.value} value={one.value}>
              {one.text}
            </option>
          ))}
        </SelectField>
        <TextAreaField
          label={t('core.flow.back_why')}
          hint={t('core.flow.back_why_help')}
          rows={3}
          maxLength={MAX_WHY}
          value={why}
          onChange={(event) => setWhy(event.target.value)}
        />
        {step.dated && (
          <TextField
            label={t('core.flow.back_due')}
            type="date"
            value={due}
            onChange={(event) => setDue(event.target.value)}
          />
        )}
        <p className={`text-xs ${MUTED}`}>{t('core.flow.back_help')}</p>
        <Buttons onClose={onClose} disabled={!why.trim() || (step.dated && !due)}>
          {t('core.flow.back_send')}
        </Buttons>
      </form>
    </Dialog>
  );
}

interface FreeDialogProps {
  title: string;
  before: string;
  onFree: () => void;
  onClose: () => void;
}

export function FreeDialog({ title, before, onFree, onClose }: FreeDialogProps) {
  return (
    <Dialog title={t('core.flow.free_title', { name: title })} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          onFree();
        }}
      >
        <p className="text-sm">{t('core.flow.free_help', { name: before })}</p>
        <Buttons onClose={onClose}>{t('core.flow.free_send')}</Buttons>
      </form>
    </Dialog>
  );
}

interface UseFlowProps {
  flows: FlowOption[];
  /** The due date of the record. */
  due?: string;
  actions: string;
  onError: (text: string) => void;
}

/** Gives a workflow to a record without parts. */
export function UseFlow({ flows, due, actions, onError }: UseFlowProps) {
  const [open, setOpen] = useState(false);
  const [id, setId] = useState('');
  const flow = flows.find((one) => one.id === id) ?? flows[0];
  useHold(open);

  return (
    <>
      <Button onClick={() => setOpen(true)}>{t('core.flow.use')}</Button>
      {open && (
        <Dialog title={t('core.flow.use')} onClose={() => setOpen(false)}>
          <form
            className="space-y-4"
            onSubmit={(event) => {
              event.preventDefault();
              setOpen(false);
              inTurn((done) =>
                router.post(
                  `${actions}/flow_use`,
                  { values: { flow: [flow.id] } },
                  {
                    preserveScroll: true,
                    preserveState: true,
                    onError: (errors) => onError(Object.values(errors)[0]),
                    onFinish: done,
                  },
                ),
              );
            }}
          >
            <SelectField label={t('core.flow.one')} value={flow.id} onChange={(event) => setId(event.target.value)}>
              {flows.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name}
                </option>
              ))}
            </SelectField>
            <div className="rounded-md bg-[var(--surface-subtle)] p-3">
              <StepList steps={flow.steps} />
            </div>
            {flow.ends && due && (
              <p className="text-sm">
                {t('core.flow.use_ends', { before: formatDate(due), date: formatDate(flow.ends) })}
              </p>
            )}
            <Buttons onClose={() => setOpen(false)}>{t('core.flow.use_send')}</Buttons>
          </form>
        </Dialog>
      )}
    </>
  );
}
