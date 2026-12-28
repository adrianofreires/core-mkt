import { useState, type ReactNode } from 'react';
import { usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconButton,
  IconChevronDown,
  IconChevronUp,
  IconMore,
  IconPalette,
  IconPlus,
  IconTrash,
  IconX,
  Menu,
  TextAreaField,
  isColor,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { ColorField } from '../settings/fields';
import { linesOf, newId } from './checklists';
import { saidOf } from './Keeping';
import { CARD, H2, INPUT, MUTED } from './look';
import { Options } from './Options';
import type { Field, Plan, PlanStage, PlanTask } from './types';

const MAX_STAGES = 30;
const MAX_TASKS = 300;
const MAX_DAYS = 3650;
const GRID =
  'grid grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_2.5rem] gap-2 sm:grid-cols-[minmax(0,1fr)_9.5rem_4.5rem_4.5rem_2.5rem]';
export const NUMBER = `h-10 w-full px-1 text-center tabular-nums max-md:h-11 ${INPUT}`;

interface PlanFieldProps {
  field: Field;
  value?: string;
  error?: string;
  onChange: (value: string) => void;
}

export const swap = <T,>(list: T[], at: number, by: number) => {
  const next = [...list];
  [next[at], next[at + by]] = [next[at + by], next[at]];

  return next;
};

/** The stages of a template, each one with its tasks, in days that count from the start: sdk.Plan. */
export function PlanField({ field, value, error, onChange }: PlanFieldProps) {
  const { colors = [] } = usePage<{ colors?: string[] }>().props;
  const [painting, setPainting] = useState<PlanStage>();
  const plan: Plan = value ? (JSON.parse(value) as Plan) : { stages: [], tasks: [] };
  const put = (part: Partial<Plan>) => onChange(JSON.stringify({ ...plan, ...part }));
  const putStage = (id: string, part: Partial<PlanStage>) =>
    put({ stages: plan.stages.map((one) => (one.id === id ? { ...one, ...part } : one)) });
  const loose = plan.tasks.filter((task) => !task.stage);
  const tasks = (stage: string, list: PlanTask[], last?: number) => (
    <Tasks
      field={field}
      list={list}
      last={last}
      full={plan.tasks.length >= MAX_TASKS}
      add={(fresh) =>
        put({ tasks: [...plan.tasks, ...fresh.map((one) => ({ ...one, stage, due: last ?? 1 }))].slice(0, MAX_TASKS) })
      }
      change={(id, part) => put({ tasks: plan.tasks.map((one) => (one.id === id ? { ...one, ...part } : one)) })}
      remove={(id) => put({ tasks: plan.tasks.filter((one) => one.id !== id) })}
    />
  );
  const addStage = () => {
    const from = Math.min(MAX_DAYS, Math.max(0, ...plan.stages.map((one) => one.to)) + 1);
    const color = colors.find((one) => !plan.stages.some((stage) => stage.color === one)) ?? colors[0];
    const fresh = { id: newId(), name: '', about: '', color, from, to: Math.min(MAX_DAYS, from + 6) };
    put({ stages: [...plan.stages, fresh] });
  };

  return (
    <section aria-label={moduleText(field.label)} className="space-y-3 text-start">
      <h3 className={H2}>{moduleText(field.label)}</h3>
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      {plan.stages.map((stage, at) => {
        const name = stage.name || t('core.templates.stage_unnamed');

        return (
          <section
            key={stage.id}
            aria-label={name}
            className={`${CARD} border-s-4`}
            style={{ borderInlineStartColor: stage.color }}
          >
            <div className="flex flex-wrap items-center gap-2 border-b border-[var(--border-subtle)] p-3">
              <button
                type="button"
                aria-label={t('core.templates.stage_look_of', { name })}
                title={t('core.templates.stage_look')}
                onClick={() => setPainting(stage)}
                className="inline-flex size-10 shrink-0 items-center justify-center rounded-md border border-[var(--border-strong)] hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
              >
                <span className="size-5 rounded-full" style={{ backgroundColor: stage.color }} />
              </button>
              <input
                aria-label={t('core.templates.stage_name', { number: at + 1 })}
                autoFocus={!stage.name}
                autoComplete="off"
                placeholder={t('core.templates.stage_placeholder')}
                maxLength={60}
                value={stage.name}
                onChange={(event) => putStage(stage.id, { name: event.target.value })}
                className={`h-10 min-w-32 flex-1 font-medium max-md:h-11 ${INPUT}`}
              />
              <span className="flex items-center gap-1.5 text-sm max-sm:order-last max-sm:basis-full">
                <span className={MUTED}>{t('core.templates.day')}</span>
                <span className="w-16">
                  <Day
                    label={t('core.templates.stage_from')}
                    value={stage.from}
                    set={(from) => putStage(stage.id, { from })}
                  />
                </span>
                <span className={MUTED}>{t('core.templates.day_to')}</span>
                <span className="w-16">
                  <Day label={t('core.templates.stage_to')} value={stage.to} set={(to) => putStage(stage.id, { to })} />
                </span>
              </span>
              <Menu
                label={t('core.templates.stage_actions', { name })}
                icon={<IconMore />}
                choices={[
                  ...(at > 0
                    ? [
                        {
                          id: 'up',
                          label: t('core.checklist.move_up'),
                          icon: <IconChevronUp />,
                          onSelect: () => put({ stages: swap(plan.stages, at, -1) }),
                        },
                      ]
                    : []),
                  ...(at < plan.stages.length - 1
                    ? [
                        {
                          id: 'down',
                          label: t('core.checklist.move_down'),
                          icon: <IconChevronDown />,
                          onSelect: () => put({ stages: swap(plan.stages, at, 1) }),
                        },
                      ]
                    : []),
                  {
                    id: 'look',
                    label: t('core.templates.stage_look'),
                    icon: <IconPalette />,
                    onSelect: () => setPainting(stage),
                  },
                  {
                    id: 'delete',
                    label: t('core.templates.stage_delete'),
                    icon: <IconTrash />,
                    // Its tasks stay in the template.
                    onSelect: () =>
                      put({
                        stages: plan.stages.filter((one) => one.id !== stage.id),
                        tasks: plan.tasks.map((task) => (task.stage === stage.id ? { ...task, stage: '' } : task)),
                      }),
                  },
                ]}
              />
            </div>
            {stage.to < stage.from && (
              <p role="alert" className="px-4 pt-2 text-xs text-[var(--status-danger)]">
                {t('core.templates.stage_back')}
              </p>
            )}
            {tasks(
              stage.id,
              plan.tasks.filter((task) => task.stage === stage.id),
              stage.to,
            )}
          </section>
        );
      })}
      {(loose.length > 0 || plan.stages.length === 0) && (
        <section aria-label={t('core.stages.loose')} className={CARD}>
          <h4 className="px-4 pt-3 text-sm font-medium">{t('core.stages.loose')}</h4>
          {tasks('', loose)}
        </section>
      )}
      {plan.stages.length < MAX_STAGES && (
        <Button onClick={addStage}>
          <IconPlus />
          {t('core.templates.stage_add')}
        </Button>
      )}
      {painting && (
        <Dialog title={painting.name || t('core.templates.stage_unnamed')} onClose={() => setPainting(undefined)}>
          <TextAreaField
            label={t('core.stages.about')}
            rows={2}
            maxLength={500}
            value={painting.about}
            onChange={(event) => setPainting({ ...painting, about: event.target.value })}
          />
          <ColorField
            label={t('core.templates.stage_color')}
            value={painting.color}
            suggested={colors}
            onChange={(color) => setPainting({ ...painting, color })}
          />
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onClick={() => setPainting(undefined)}>
              {t('core.form.cancel')}
            </Button>
            <Button
              disabled={!isColor(painting.color)}
              onClick={() => {
                putStage(painting.id, { about: painting.about, color: painting.color.toUpperCase() });
                setPainting(undefined);
              }}
            >
              {t('core.templates.apply')}
            </Button>
          </div>
        </Dialog>
      )}
    </section>
  );
}

function Day({ label, value, set }: { label: string; value: number; set: (day: number) => void }) {
  return (
    <input
      type="number"
      min={1}
      max={MAX_DAYS}
      aria-label={label}
      title={label}
      value={value || ''}
      onChange={(event) => set(Math.min(MAX_DAYS, Math.max(0, Math.round(Number(event.target.value)))))}
      className={NUMBER}
    />
  );
}

interface TasksProps {
  field: Field;
  list: PlanTask[];
  /** The last day of the stage. */
  last?: number;
  full: boolean;
  add: (tasks: Omit<PlanTask, 'stage' | 'due'>[]) => void;
  change: (id: string, part: Partial<PlanTask>) => void;
  remove: (id: string) => void;
}

function Tasks({ field, list, last, full, add, change, remove }: TasksProps) {
  const [text, setText] = useState('');
  const templates = field.templates ?? [];
  const create = (lines: string[]) => {
    if (lines.length === 0) return;
    add(lines.map((line) => ({ id: newId(), title: line.slice(0, 160), person: '', minutes: 0, template: '' })));
    setText('');
  };

  return (
    <>
      {list.length > 0 && (
        <div aria-hidden="true" className={`${GRID} px-4 pt-2 text-xs max-sm:hidden ${MUTED}`}>
          <span>{t('core.templates.task')}</span>
          <span>{t('core.templates.person')}</span>
          <span className="text-center">{t('core.templates.hours')}</span>
          <span className="text-center">{t('core.templates.due')}</span>
        </div>
      )}
      <ul>
        {list.map((task) => {
          const from = templates.find((one) => one.template === task.template);
          const said = [
            from && t('core.templates.task_from', { name: from.title }),
            saidOf(from ? from.details : task.details),
            last && task.due > last ? t('core.templates.task_after') : '',
          ].filter(Boolean);

          return (
            <li
              key={task.id}
              className={`${GRID} items-start px-4 py-2 max-sm:border-t max-sm:border-[var(--border-subtle)]`}
            >
              <span className="min-w-0 max-sm:col-span-4">
                <input
                  aria-label={t('core.templates.task_name')}
                  aria-invalid={!task.title.trim()}
                  autoComplete="off"
                  maxLength={160}
                  value={task.title}
                  onChange={(event) => change(task.id, { title: event.target.value })}
                  className={`h-10 w-full max-md:h-11 ${INPUT}`}
                />
                {said.length > 0 && <span className={`mt-1 block text-xs ${MUTED}`}>{said.join(', ')}</span>}
              </span>
              <Labeled name={t('core.templates.person')}>
                <select
                  aria-label={t('core.templates.person_of', { name: task.title })}
                  value={task.person}
                  onChange={(event) => change(task.id, { person: event.target.value })}
                  className={`h-10 w-full max-md:h-11 ${INPUT}`}
                >
                  <Options options={field.options ?? []} />
                </select>
              </Labeled>
              <Labeled name={t('core.templates.hours')}>
                <Hours
                  label={t('core.templates.hours_of', { name: task.title })}
                  minutes={task.minutes}
                  set={(minutes) => change(task.id, { minutes })}
                />
              </Labeled>
              <Labeled name={t('core.templates.due')}>
                <Day
                  label={t('core.templates.due_of', { name: task.title })}
                  value={task.due}
                  set={(due) => change(task.id, { due })}
                />
              </Labeled>
              <span className="flex justify-end max-sm:pt-5">
                <IconButton
                  label={t('core.templates.task_remove', { name: task.title })}
                  onClick={() => remove(task.id)}
                >
                  <IconX />
                </IconButton>
              </span>
            </li>
          );
        })}
      </ul>
      {!full && (
        <div className="flex flex-wrap gap-2 p-3">
          <input
            aria-label={t('core.templates.task_new')}
            placeholder={t('core.templates.task_new')}
            autoComplete="off"
            maxLength={160}
            value={text}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
              event.preventDefault();
              create(linesOf(text));
            }}
            onPaste={(event) => {
              const lines = linesOf(event.clipboardData.getData('text'));
              if (lines.length < 2) return;
              event.preventDefault();
              create(lines);
            }}
            className={`h-10 min-w-40 flex-1 max-md:h-11 ${INPUT}`}
          />
          <Button disabled={!text.trim()} onClick={() => create(linesOf(text))}>
            {t('core.form.add_tag')}
          </Button>
          {templates.length > 0 && (
            <select
              aria-label={t('core.templates.task_from_add')}
              value=""
              onChange={(event) => {
                const from = templates.find((one) => one.template === event.target.value);
                if (from) add([{ ...from, id: newId() }]);
              }}
              className={`h-10 max-sm:w-full max-md:h-11 sm:w-44 ${INPUT}`}
            >
              <option value="">{t('core.templates.task_from_choose')}</option>
              {templates.map((one) => (
                <option key={one.template} value={one.template}>
                  {one.title}
                </option>
              ))}
            </select>
          )}
        </div>
      )}
    </>
  );
}

/** Hours that keep what the person types, such as "1.", until it is a number. */
export function Hours({ label, minutes, set }: { label: string; minutes: number; set: (minutes: number) => void }) {
  const [text, setText] = useState(minutes ? String(Math.round((minutes / 60) * 100) / 100) : '');

  return (
    <input
      type="number"
      min={0}
      step="any"
      inputMode="decimal"
      aria-label={label}
      value={text}
      onChange={(event) => {
        setText(event.target.value);
        set(Math.min(100000 * 60, Math.max(0, Math.round(Number(event.target.value) * 60))));
      }}
      className={NUMBER}
    />
  );
}

/** On a phone each cell has its name above. */
export function Labeled({ name, children }: { name: string; children: ReactNode }) {
  return (
    <span className="min-w-0">
      <span aria-hidden="true" className={`mb-1 block text-xs whitespace-nowrap sm:hidden ${MUTED}`}>
        {name}
      </span>
      {children}
    </span>
  );
}
