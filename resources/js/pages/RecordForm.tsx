import { useId, useState, type FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, CheckboxField, SelectField, Tag, TextAreaField, TextField, moduleText, t } from '../../../web/ui-kit';
import { optionText, type Option, type RecordsProps } from '../components/RecordCell';
import { AgencyLayout } from '../layouts/AgencyLayout';

interface Field {
  name: string;
  kind: 'text' | 'textarea' | 'select' | 'date' | 'hours' | 'tags' | 'people';
  label: string;
  hint?: string;
  required?: boolean;
  max?: number;
  options?: Option[];
  value: string[] | null;
  leader?: string;
  half?: boolean;
}

interface RecordFormProps extends RecordsProps {
  operation: 'create' | 'edit' | 'copy';
  /** The record to change or to copy. Both are empty while creating one. */
  id: string;
  title: string;
  fields: Field[];
}

/** The form of a record. The module chooses the fields, and the server checks them again. */
export default function RecordForm({ path, texts, operation, id, title, fields }: RecordFormProps) {
  const form = useForm<Record<string, string[]>>(
    Object.fromEntries(fields.map((field) => [field.name, field.value ?? []])),
  );
  const address = id ? `${path}/${id}` : path;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.transform((values) => ({ values }));
    if (operation === 'edit') form.put(address);
    else form.post(operation === 'copy' ? `${address}/copy` : address);
  };

  return (
    <AgencyLayout title={moduleText(`${texts}${operation}`)} subtitle={title || undefined}>
      <div className="max-w-3xl space-y-4">
        <Link href={address} className="inline-block text-sm text-[var(--text-secondary)] underline">
          {id ? moduleText(`${texts}back_to_one`, { name: title }) : moduleText(`${texts}back`)}
        </Link>
        <form
          noValidate
          onSubmit={submit}
          className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]"
        >
          <div className="grid gap-5 p-5 sm:grid-cols-2">
            {fields.map((field) => (
              <div key={field.name} className={`min-w-0 ${field.half ? '' : 'sm:col-span-2'}`}>
                <FieldInput
                  field={field}
                  value={form.data[field.name] ?? []}
                  leader={field.leader ? form.data[field.leader]?.[0] : undefined}
                  error={form.errors[field.name]}
                  onChange={(value) => form.setData((data) => ({ ...data, [field.name]: value }))}
                />
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] px-5 py-4">
            <Button type="submit" variant="primary" disabled={form.processing}>
              {moduleText(`${texts}${operation === 'edit' ? 'save' : 'create_action'}`)}
            </Button>
            <Link
              href={address}
              className="rounded-md px-3 py-2 text-sm font-medium text-[var(--text-secondary)] hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)]"
            >
              {t('core.form.cancel')}
            </Link>
          </div>
        </form>
      </div>
    </AgencyLayout>
  );
}

interface FieldInputProps {
  field: Field;
  value: string[];
  leader?: string;
  error?: string;
  onChange: (value: string[]) => void;
}

function FieldInput({ field, value, leader, error, onChange }: FieldInputProps) {
  const hint = field.hint ? moduleText(field.hint) : undefined;
  const shared = {
    name: field.name,
    label: moduleText(field.label),
    required: field.required,
    error,
    value: value[0] ?? '',
    onChange: (event: { target: { value: string } }) => onChange([event.target.value]),
  };

  switch (field.kind) {
    case 'select':
      return (
        <SelectField {...shared}>
          {field.options?.map((option) => (
            <option key={option.value} value={option.value}>
              {optionText(option)}
            </option>
          ))}
        </SelectField>
      );
    case 'textarea':
      return <TextAreaField {...shared} hint={hint} maxLength={field.max || undefined} />;
    case 'date':
      return <TextField {...shared} hint={hint} type="date" />;
    case 'hours':
      return <TextField {...shared} hint={hint} type="number" min={0} step="any" inputMode="decimal" />;
    case 'tags':
      return (
        <TagsInput label={shared.label} options={field.options ?? []} value={value} error={error} onChange={onChange} />
      );
    case 'people':
      return (
        <fieldset>
          <legend className="mb-3 text-sm font-medium">{shared.label}</legend>
          <div className="grid gap-3 sm:grid-cols-2">
            {field.options?.map((option) => (
              <CheckboxField
                key={option.value}
                label={optionText(option)}
                hint={option.value === leader ? t('core.form.leader_stays') : option.hint && moduleText(option.hint)}
                disabled={option.value === leader}
                checked={option.value === leader || value.includes(option.value)}
                onChange={(event) =>
                  onChange(
                    event.target.checked ? [...value, option.value] : value.filter((person) => person !== option.value),
                  )
                }
              />
            ))}
          </div>
          {error && <p className="mt-2 text-xs text-[var(--status-danger)]">{error}</p>}
        </fieldset>
      );
    default:
      return <TextField {...shared} hint={hint} autoComplete="off" maxLength={field.max || undefined} />;
  }
}

function TagsInput({
  label,
  options,
  value,
  error,
  onChange,
}: Omit<FieldInputProps, 'field'> & { label: string; options: Option[] }) {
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
              removeLabel={t('core.form.remove_tag', { name: tag })}
              onRemove={() => onChange(value.filter((other) => other !== tag))}
            />
          ))}
        </div>
      )}
    </div>
  );
}
