import { useId, useState, type ComponentProps } from 'react';
import {
  Button,
  CheckboxField,
  FormatField,
  IconButton,
  IconX,
  PeopleField,
  RichField,
  SelectField,
  Tag,
  TextAreaField,
  TextField,
  formatDate,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { DealField } from '../deal/DealField';
import { IndexField, type FoundIndex } from './asks/IndexField';
import { AmountsField } from './AmountsField';
import { Checklists } from './Checklists';
import { Choices } from './Choices';
import { CUSTOM, AmountInput, ColorInput, DecimalInput, Group, PeriodInput, RecordInput } from './CustomInputs';
import { apply, linesOf, type Checklist } from './checklists';
import { choicesOf, encodeRow, rowOf, shown, split, type Values } from './fields';
import { FlowHead } from './flow/FlowField';
import { StepList } from './flow/Waiting';
import { H2, INPUT, MUTED, WEB } from './look';
import { Options } from './Options';
import { WaysField } from './paying/WaysField';
import { PaperInput } from './paper/PaperInput';
import { PlanField } from './PlanField';
import { nameOf, optionText, type Field, type Option } from './types';

interface FieldsProps {
  /** Every field of the form, because some limit the choices of others. */
  form: Field[];
  /** Those to show. */
  fields: Field[];
  values: Values;
  errors: Partial<Record<string, string>>;
  onChange: (name: string, value: string[]) => void;
  /** Searches the price indices of the form. */
  search?: () => Promise<FoundIndex[]>;
}

// The 12 columns of the custom fields. On a phone each one takes the whole line.
const SPANS: Record<number, string> = {
  3: 'sm:col-span-3',
  4: 'sm:col-span-4',
  6: 'sm:col-span-6',
  8: 'sm:col-span-8',
  9: 'sm:col-span-9',
};

/** Fields side by side, under the titles of their groups. */
export function FormFields({ form, fields, values, errors, onChange, search }: FieldsProps) {
  const exist = shown(form, values);

  return split(
    fields.filter((field) => field.kind !== 'hidden' && exist.includes(field)),
    'group',
  ).map((group) => {
    const twelve = group.name === CUSTOM;
    const span = (field: Field) =>
      twelve ? (SPANS[field.width ?? 12] ?? 'sm:col-span-12') : field.half ? '' : 'sm:col-span-2';
    const inputs = group.fields.map((field) => (
      <div key={field.name} className={`min-w-0 ${span(field)}`}>
        {field.kind === 'index' ? (
          !!search &&
          !!field.spans?.length && (
            <IndexField
              spans={field.spans}
              value={values[field.name]?.[0] ?? ''}
              percent={form.some(({ name }) => name === 'percent') ? (values.percent?.[0] ?? '') : undefined}
              search={search}
              onChange={(value) => onChange(field.name, value)}
              onUse={(run) => {
                onChange('percent', [run.value]);
                onChange('source', [run.source]);
              }}
            />
          )
        ) : (
          <FieldInput
            form={form}
            field={field}
            values={values}
            error={errors[field.name]}
            onChange={(value) => onChange(field.name, value)}
          />
        )}
        <Below field={field} />
      </div>
    ));

    return group.name ? (
      <fieldset
        key={group.name}
        className={`grid items-start gap-x-5 gap-y-4 border-t border-[var(--border-subtle)] pt-5 first:border-0 first:pt-0 sm:col-span-2 ${twelve ? 'sm:grid-cols-12' : 'sm:grid-cols-2'}`}
      >
        <legend className={`float-start ${twelve ? 'sm:col-span-12' : 'sm:col-span-2'} ${H2}`}>
          {moduleText(group.name)}
        </legend>
        {inputs}
      </fieldset>
    ) : (
      inputs
    );
  });
}

/** What the server says about the value: what a template brings, and its stages. */
function Below({ field: { below, stages = [], steps } }: { field: Field }) {
  if (!below) return null;

  return (
    <div className="mt-2 space-y-2 rounded-md bg-[var(--surface-subtle)] p-3 text-start text-sm">
      <p>{moduleText(below.key, below.values)}</p>
      {steps && <StepList steps={steps} />}
      {stages.length > 0 && (
        <ul className="space-y-1 text-xs">
          {stages.map((stage) => (
            <li key={stage.id} className="flex items-center gap-2">
              <span
                aria-hidden="true"
                className="size-2.5 shrink-0 rounded-full"
                style={{ backgroundColor: stage.color }}
              />
              <bdi className="min-w-0 flex-1 truncate">{stage.name}</bdi>
              {stage.start && stage.due && (
                <span className={`tabular-nums ${MUTED}`}>
                  {t('core.templates.span', {
                    from: formatDate(stage.start),
                    to: formatDate(stage.due),
                  })}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export interface FieldInputProps {
  form: Field[];
  field: Field;
  values: Values;
  error?: string;
  /** For a page that saves by itself: when the person finishes with the field. */
  onDone?: () => void;
  onChange: (value: string[]) => void;
}

export function FieldInput({ form, field, values, error, onDone, onChange }: FieldInputProps) {
  const value = values[field.name] ?? [];
  const label = nameOf(field);
  const hint = [field.about, field.hint && moduleText(field.hint)].filter(Boolean).join(' ') || undefined;
  const custom = { field, label, hint, error, value, onChange, onDone };
  const shared = {
    name: field.name,
    label,
    hint,
    error,
    required: field.required,
    value: value[0] ?? '',
    onBlur: onDone,
    onChange: (event: { target: { value: string } }) => onChange([event.target.value]),
  };

  switch (field.kind) {
    case 'select':
      return (
        <SelectField {...shared}>
          <Options options={choicesOf(form, values, field)} />
        </SelectField>
      );
    case 'textarea':
      return <TextAreaField {...shared} maxLength={field.max || undefined} />;
    case 'date':
      return <TextField {...shared} type="date" />;
    case 'moment':
      return <TextField {...shared} type="datetime-local" max="9999-12-31T23:59" />;
    case 'time':
      return <TextField {...shared} type="time" />;
    case 'email':
      return <TextField {...shared} type="email" dir="ltr" autoComplete="off" maxLength={field.max || undefined} />;
    case 'phone':
      return <TextField {...shared} type="tel" dir="ltr" autoComplete="off" maxLength={field.max || undefined} />;
    case 'link':
      return (
        <TextField
          {...shared}
          type="url"
          dir="ltr"
          autoComplete="off"
          placeholder={WEB}
          maxLength={field.max || undefined}
        />
      );
    case 'format':
      return <FormatField {...shared} format={field.format!} onChange={(text) => onChange(text ? [text] : [])} />;
    case 'decimal':
      return <DecimalInput {...custom} />;
    case 'money':
      return <AmountInput {...custom} />;
    case 'period':
      return <PeriodInput {...custom} />;
    case 'color':
      return <ColorInput {...custom} />;
    case 'record':
      return <RecordInput {...custom} />;
    case 'plan':
      return <PlanField field={field} value={value[0]} error={error} onChange={(plan) => onChange([plan])} />;
    case 'flow': // Its steps are below the other fields: Template.tsx.
      return (
        <FlowHead field={field} value={value[0]} error={error} onChange={(flow) => onChange(flow ? [flow] : [])} />
      );
    case 'deal':
      return <DealField field={field} values={values} error={error} onChange={onChange} />;
    case 'paper':
      return <PaperInput field={field} error={error} onChange={(text) => onChange([text])} />;
    case 'pay_ways':
      return (
        <WaysField
          label={label}
          hint={hint}
          error={error}
          offers={field.pays ?? []}
          value={value[0] ?? ''}
          saved={field.value?.[0] ?? ''}
          place={field.within ? (values[field.within]?.[0] ?? '') : ''}
          onChange={(ways) => onChange([ways])}
        />
      );
    case 'amounts':
      return <AmountsField field={field} value={value} error={error} onChange={onChange} onDone={onDone} />;
    case 'hours':
      return <TextField {...shared} type="number" min={0} step="any" inputMode="decimal" />;
    case 'number':
      return <TextField {...shared} type="number" min={field.min} max={field.max} step={1} inputMode="numeric" />;
    case 'choices':
      return (
        <Group label={label} hint={hint} error={error}>
          <div className="max-h-56 overflow-y-auto rounded-md border border-[var(--border-strong)] p-1">
            <Choices label={label} options={field.options ?? []} value={value} onChange={onChange} />
          </div>
        </Group>
      );
    case 'check':
      return (
        <CheckboxField
          name={field.name}
          label={label}
          hint={error ?? hint}
          checked={value[0] === '1'}
          onChange={(event) => onChange(event.target.checked ? ['1'] : [])}
        />
      );
    case 'rich':
      return (
        <RichField
          // Another template brings another text.
          key={field.value?.[0]}
          label={label}
          hint={hint}
          error={error}
          value={field.value?.[0] ?? ''}
          onChange={(html) => onChange([html])}
        />
      );
    case 'tags':
      return <TagsInput label={label} options={field.options ?? []} value={value} error={error} onChange={onChange} />;
    case 'people': {
      const leader = field.leader ? values[field.leader]?.[0] : undefined;

      return (
        <PeopleField
          label={label}
          hint={hint}
          error={error}
          choices={choicesOf(form, values, field).map((option) => ({
            value: option.value,
            label: optionText(option),
            hint: [
              option.detail,
              option.value === leader ? t('core.form.leader_stays') : option.hint && moduleText(option.hint),
            ]
              .filter(Boolean)
              .join(' · '),
            fixed: option.value === leader,
          }))}
          value={value}
          onChange={onChange}
          onClose={onDone}
        />
      );
    }
    case 'checklists': {
      const lists = value[0] ? (JSON.parse(value[0]) as Checklist[]) : [];

      return (
        <Checklists
          lists={lists}
          error={error}
          canEdit
          canCheck={false}
          onChange={(change) => {
            const next = apply(lists, change, '');
            onChange(next.length ? [JSON.stringify(next)] : []);
          }}
        />
      );
    }
    case 'rows':
      return <RowsInput form={form} field={field} values={values} error={error} onChange={onChange} />;
    case 'index': // Only a form that searches has it: FormFields.
    case 'hidden':
    case 'shown': // Only the page of a record has them: InlineFields.
      return null;
    default:
      return field.options?.length ? (
        <SuggestInput {...shared} maxLength={field.max || undefined} options={field.options} />
      ) : (
        <TextField {...shared} autoComplete="off" maxLength={field.max || undefined} />
      );
  }
}

/** A text with suggestions, which accepts any other. */
function SuggestInput({ options, ...shared }: ComponentProps<typeof TextField> & { options: Option[] }) {
  const list = useId();

  return (
    <>
      <TextField {...shared} autoComplete="off" list={list} />
      <datalist id={list}>
        {options.map(({ value }) => (
          <option key={value} value={value} />
        ))}
      </datalist>
    </>
  );
}

const widthOf = (column: Field) =>
  ({
    select: 'md:w-44 max-md:order-2 max-md:flex-1',
    date: 'md:w-40 max-md:order-2 max-md:flex-1',
    hours: 'w-20 md:w-24',
  })[column.kind as string] ?? 'md:flex-1 max-md:w-[calc(100%-3.5rem)]';

/** Small records that the form creates together with its own, one per line. */
function RowsInput({ form, field, values, error, onChange }: FieldInputProps) {
  const rows = (values[field.name] ?? []).map(rowOf);
  const columns = field.columns ?? [];
  const set = (next: string[][]) => onChange(next.map(encodeRow));
  const add = () => set([...rows, columns.map(() => '')]);

  return (
    <div className="space-y-4">
      {field.hint && <p className={`text-sm ${MUTED}`}>{moduleText(field.hint)}</p>}
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      {rows.length > 0 && (
        <ul className="space-y-3">
          {rows.map((row, index) => (
            <li
              key={index}
              className="flex flex-wrap items-center gap-2 max-md:border-b max-md:border-[var(--border-subtle)] max-md:pb-3"
            >
              {columns.map((column, at) => {
                if (column.kind === 'hidden') return null;
                const shared = {
                  'aria-label': t('core.form.row_field', {
                    field: moduleText(column.label),
                    number: index + 1,
                  }),
                  value: row[at],
                  onChange: (event: { target: { value: string } }) =>
                    set(rows.map((one, other) => (other === index ? one.with(at, event.target.value) : one))),
                  className: `${INPUT} ${widthOf(column)}`,
                };
                if (column.kind === 'select') {
                  return (
                    <select key={column.name} {...shared}>
                      <Options options={choicesOf(form, values, column)} />
                    </select>
                  );
                }

                return (
                  <input
                    key={column.name}
                    {...shared}
                    type={column.kind === 'date' ? 'date' : column.kind === 'hours' ? 'number' : 'text'}
                    {...(column.kind === 'hours' && {
                      min: 0,
                      step: 'any',
                      inputMode: 'decimal' as const,
                    })}
                    autoComplete="off"
                    autoFocus={at === 0 && index === rows.length - 1 && row.every((cell) => cell === '')}
                    placeholder={moduleText(column.label)}
                    maxLength={column.max || undefined}
                    // Pasting many lines makes a row of each.
                    onPaste={(event) => {
                      const lines = linesOf(event.clipboardData.getData('text'));
                      if (at > 0 || column.kind !== 'text' || lines.length < 2) return;
                      event.preventDefault();
                      const more = lines.map((line) => columns.map((_, cell) => (cell ? '' : line)));
                      set([...rows.slice(0, row[0] ? index + 1 : index), ...more, ...rows.slice(index + 1)]);
                    }}
                    onKeyDown={(event) => {
                      if (event.key !== 'Enter') return;
                      event.preventDefault();
                      if (row[0]) add();
                    }}
                  />
                );
              })}
              <IconButton
                label={t('core.form.remove_row', { number: index + 1 })}
                onClick={() => set(rows.filter((_, other) => other !== index))}
              >
                <IconX />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      {rows.length < (field.max || Infinity) && <Button onClick={add}>{moduleText(field.label)}</Button>}
    </div>
  );
}

interface TagsInputProps {
  label: string;
  options: Option[];
  value: string[];
  error?: string;
  onChange: (value: string[]) => void;
}

export function TagsInput({ label, options, value, error, onChange }: TagsInputProps) {
  const [text, setText] = useState('');
  const list = useId();
  const has = (name: string) => value.some((tag) => tag.toLowerCase() === name.toLowerCase());
  const add = () => {
    const name = text.trim();
    if (name && !has(name)) onChange([...value, name]);
    setText('');
  };

  return (
    <div className="space-y-2">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <TextField
            label={label}
            hint={t('core.form.tags_help')}
            error={error}
            list={list}
            autoComplete="off"
            maxLength={30}
            value={text}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || !text.trim()) return;
              event.preventDefault();
              add();
            }}
            // A tag that someone typed and did not add would be lost with the form.
            onBlur={add}
          />
        </div>
        <Button className="mt-[26px]" onClick={add} disabled={!text.trim()}>
          {t('core.form.add_tag')}
        </Button>
      </div>
      <datalist id={list}>
        {options
          .filter((option) => !has(option.value))
          .map((option) => (
            <option key={option.value} value={option.value} />
          ))}
      </datalist>
      {value.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {value.map((tag) => (
            <Tag
              key={tag}
              name={tag}
              color={options.find((option) => option.value.toLowerCase() === tag.toLowerCase())?.color}
              removeLabel={t('core.form.remove_tag', { name: tag })}
              onRemove={() => onChange(value.filter((other) => other !== tag))}
            />
          ))}
        </div>
      )}
    </div>
  );
}
