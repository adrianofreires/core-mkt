import { useState } from 'react';
import {
  Button,
  CheckboxField,
  IconButton,
  IconChevronDown,
  IconChevronUp,
  IconMore,
  IconTrash,
  IconX,
  Menu,
  SelectField,
  formatNumber,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { linesOf } from '../checklists';
import { CARD, H2, INPUT, MUTED } from '../look';
import { Options } from '../Options';
import { Hours, Labeled, NUMBER, swap } from '../PlanField';
import type { Field, Flow, FlowStep, Option } from '../types';

const MAX_STEPS = 50;
const MAX_DAYS = 365;

const flowOf = (value?: string): Flow => (value ? (JSON.parse(value) as Flow) : { dated: true, steps: [] });
const same = (a: FlowStep[], b: FlowStep[]) => JSON.stringify(a) === JSON.stringify(b);

interface FlowFieldProps {
  field: Field;
  value?: string;
  error?: string;
  /** An empty text for none. */
  onChange: (value: string) => void;
}

/** Which workflow a template follows, or whether the steps of its own have dates: sdk.Flow. */
export function FlowHead({ field, value, error, onChange }: FlowFieldProps) {
  const flow = flowOf(value);
  if (!field.flows) {
    return (
      <CheckboxField
        label={t('core.flow.dated')}
        hint={flow.dated ? t('core.flow.dated_help') : t('core.flow.undated_help')}
        checked={flow.dated}
        onChange={(event) => onChange(JSON.stringify({ ...flow, dated: event.target.checked }))}
      />
    );
  }
  const from = field.flows.find((one) => one.id === flow.from);
  const pick = (id: string) => {
    const next = field.flows?.find((one) => one.id === id);
    onChange(next ? JSON.stringify({ from: id, dated: next.dated, steps: [] }) : '');
  };

  return (
    <div className="space-y-3">
      <SelectField
        label={moduleText(field.label)}
        hint={field.hint && moduleText(field.hint)}
        error={error}
        value={flow.from ?? ''}
        onChange={(event) => pick(event.target.value)}
      >
        <option value="">{t('core.flow.none')}</option>
        {field.flows.map((one) => (
          <option key={one.id} value={one.id}>
            {one.name}
          </option>
        ))}
      </SelectField>
      {from && flow.steps.length === 0 && <p className={`text-xs ${MUTED}`}>{t('core.flow.follows')}</p>}
      {from && flow.steps.length > 0 && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-md bg-[var(--surface-subtle)] p-3 text-sm">
          <span className="min-w-0 flex-1 basis-56">
            <strong className="font-medium">{t('core.flow.changed')}</strong>{' '}
            <span className={MUTED}>{t('core.flow.changed_help', { name: from.name })}</span>
          </span>
          <Button onClick={() => pick(from.id)}>{t('core.flow.restore')}</Button>
        </div>
      )}
    </div>
  );
}

/** The steps in their order. Those of a workflow that the template follows only change in what each one has. */
export function FlowSteps({ field, value, error, onChange }: FlowFieldProps) {
  const [text, setText] = useState('');
  const flow = flowOf(value);
  const from = field.flows?.find((one) => one.id === flow.from);
  if (field.flows && !from) return null;
  const steps = flow.steps.length || !from ? flow.steps : from.steps;
  const { dated } = from ?? flow;
  const set = (next: FlowStep[]) =>
    onChange(JSON.stringify({ ...flow, dated, steps: from && same(next, from.steps) ? [] : next }));
  const put = (at: number, part: Partial<FlowStep>) =>
    set(steps.map((one, index) => (index === at ? { ...one, ...part } : one)));
  const add = (titles: string[]) => {
    const fresh = titles.map((title) => ({ title: title.slice(0, 160), person: '', minutes: 60, days: 1 }));
    set([...steps, ...fresh].slice(0, MAX_STEPS));
    setText('');
  };
  const wide = dated
    ? 'sm:grid-cols-[1.5rem_minmax(0,1fr)_11rem_4.5rem_4.5rem_2.5rem]'
    : 'sm:grid-cols-[1.5rem_minmax(0,1fr)_11rem_4.5rem_2.5rem]';
  const phone = dated ? 'grid-cols-[1.5rem_minmax(0,1fr)_4rem_4rem]' : 'grid-cols-[1.5rem_minmax(0,1fr)_4rem]';
  const sum = steps.reduce((all, one) => all + one.minutes, 0);
  const days = steps.reduce((all, one) => all + one.days, 0);
  const actions = (step: FlowStep, at: number) => {
    const drop = () => set(steps.filter((_, index) => index !== at));
    if (from) {
      return (
        steps.length > 1 && (
          <IconButton label={t('core.flow.leave_out', { name: step.title })} onClick={drop}>
            <IconX />
          </IconButton>
        )
      );
    }

    return (
      <Menu
        label={t('core.flow.actions', { name: step.title })}
        icon={<IconMore />}
        choices={[
          ...(at > 0
            ? [
                {
                  id: 'up',
                  label: t('core.checklist.move_up'),
                  icon: <IconChevronUp />,
                  onSelect: () => set(swap(steps, at, -1)),
                },
              ]
            : []),
          ...(at < steps.length - 1
            ? [
                {
                  id: 'down',
                  label: t('core.checklist.move_down'),
                  icon: <IconChevronDown />,
                  onSelect: () => set(swap(steps, at, 1)),
                },
              ]
            : []),
          { id: 'delete', label: t('core.flow.delete'), icon: <IconTrash />, onSelect: drop },
        ]}
      />
    );
  };

  return (
    <section aria-label={t('core.flow.steps')} className="space-y-3 text-start">
      <h3 className={H2}>{from ? t('core.flow.steps_here') : t('core.flow.steps_in_order')}</h3>
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      <div className={CARD}>
        {steps.length > 0 && (
          <div aria-hidden="true" className={`hidden gap-2 px-4 pt-3 text-xs sm:grid ${wide} ${MUTED}`}>
            <span />
            <span>{t('core.flow.step')}</span>
            <span>{t('core.templates.person')}</span>
            <span className="text-center">{t('core.templates.hours')}</span>
            {dated && <span className="text-center">{t('core.flow.days')}</span>}
          </div>
        )}
        <ol>
          {steps.map((step, at) => (
            <li
              key={at}
              className={`grid items-start gap-2 px-4 py-2 max-sm:border-b max-sm:border-[var(--border-subtle)] max-sm:py-3 ${phone} ${wide}`}
            >
              <span className={`pt-2.5 text-sm tabular-nums ${MUTED}`}>{at + 1}</span>
              <span className={`flex min-w-0 gap-1 ${dated ? 'max-sm:col-span-3' : 'max-sm:col-span-2'}`}>
                {from ? (
                  <bdi className="min-w-0 flex-1 pt-2.5 text-sm font-medium break-words">{step.title}</bdi>
                ) : (
                  <input
                    aria-label={t('core.flow.name', { number: at + 1 })}
                    aria-invalid={!step.title.trim()}
                    autoComplete="off"
                    maxLength={160}
                    value={step.title}
                    onChange={(event) => put(at, { title: event.target.value })}
                    className={`h-10 w-full max-md:h-11 ${INPUT}`}
                  />
                )}
                <span className="sm:hidden">{actions(step, at)}</span>
              </span>
              <span className="min-w-0 max-sm:col-start-2">
                <Labeled name={t('core.templates.person')}>
                  <select
                    aria-label={t('core.templates.person_of', { name: step.title })}
                    value={step.person}
                    onChange={(event) => put(at, { person: event.target.value })}
                    className={`h-10 w-full max-md:h-11 ${INPUT}`}
                  >
                    <Options options={field.options ?? ([] as Option[])} />
                  </select>
                </Labeled>
              </span>
              <Labeled name={t('core.templates.hours')}>
                <Hours
                  // Another workflow, or the original one again, has other hours.
                  key={`${flow.from}-${flow.steps.length > 0}-${steps.length}-${step.title}`}
                  label={t('core.templates.hours_of', { name: step.title })}
                  minutes={step.minutes}
                  set={(minutes) => put(at, { minutes })}
                />
              </Labeled>
              {dated && (
                <Labeled name={t('core.flow.days')}>
                  <input
                    type="number"
                    min={1}
                    max={MAX_DAYS}
                    aria-label={t('core.flow.days_of', { name: step.title })}
                    value={step.days || ''}
                    onChange={(event) =>
                      put(at, { days: Math.min(MAX_DAYS, Math.max(0, Math.round(Number(event.target.value)))) })
                    }
                    className={NUMBER}
                  />
                </Labeled>
              )}
              <span className="flex justify-end max-sm:hidden">{actions(step, at)}</span>
            </li>
          ))}
        </ol>
        {!from && steps.length < MAX_STEPS && (
          <div className="flex gap-2 p-3">
            <input
              aria-label={t('core.flow.new')}
              placeholder={t('core.flow.new')}
              autoComplete="off"
              maxLength={160}
              value={text}
              onChange={(event) => setText(event.target.value)}
              onKeyDown={(event) => {
                if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
                event.preventDefault();
                add(linesOf(text));
              }}
              onPaste={(event) => {
                const lines = linesOf(event.clipboardData.getData('text'));
                if (lines.length < 2) return;
                event.preventDefault();
                add(lines);
              }}
              className={`h-10 min-w-0 flex-1 max-md:h-11 ${INPUT}`}
            />
            <Button disabled={!text.trim()} onClick={() => add(linesOf(text))}>
              {t('core.form.add_tag')}
            </Button>
          </div>
        )}
        {steps.length > 0 && (
          <p className={`border-t border-[var(--border-subtle)] px-4 py-3 text-xs tabular-nums ${MUTED}`}>
            {t(dated ? 'core.flow.total_dated' : 'core.flow.total', { hours: formatNumber(sum / 60), days })}
          </p>
        )}
      </div>
      {!from && steps.length < 2 && <p className={`text-xs ${MUTED}`}>{t('core.flow.few')}</p>}
    </section>
  );
}
