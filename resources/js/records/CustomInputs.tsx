import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Link, usePage } from '@inertiajs/react';
import { IconChevronDown, TextField, NEUTRAL, currencyPlaces, isColor, t, typedColor, useDismiss } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { CHOICE } from './Choices';
import { INPUT, MUTED } from './look';
import { choicesOf, symbolled } from '../money/money';
import { decimalOf, decimalText } from './numbers';
import { optionText, type Field, type Option } from './types';

// The inputs that only a custom field has: numbers, periods, colors, and other records.

/** The title above the custom fields of a form, which names their group. */
export const CUSTOM = 'core.fields.title';

/** Where the settings have the fields of a kind of record, such as projects.task. */
export const fieldsOf = (kind: string) => `/app/settings/fields?of=${encodeURIComponent(kind)}`;

interface InputProps {
  field: Field;
  label: string;
  hint?: string;
  error?: string;
  value: string[];
  onChange: (value: string[]) => void;
  onDone?: () => void;
}

/** Keeps what the person writes, and sends the number as 1500.5. What is not one goes as it is, to be refused. */
export function DecimalInput({ field, label, hint, error, value, onChange, onDone }: InputProps) {
  const now = value[0] ?? '';
  const money = !!field.unit && field.unit !== 'h' && field.unit !== '%';
  const written = (number: string) => decimalText(number, false, undefined, money ? field.decimals : 0);
  const [text, setText] = useState(() => written(now));
  const sent = (typed: string) => (typed.trim() ? (decimalOf(typed) ?? typed) : '');
  useEffect(() => {
    // A template, or someone else, changed it.
    if (sent(text) !== now) setText(written(now));
  }, [now]);
  const unit = field.unit === 'h' ? t('core.fields.in_hours') : field.unit;

  return (
    <TextField
      name={field.name}
      label={unit ? `${label} (${unit})` : label}
      hint={hint}
      error={error}
      required={field.required}
      inputMode="decimal"
      autoComplete="off"
      value={text}
      onBlur={onDone}
      onChange={(event) => {
        setText(event.target.value);
        const next = sent(event.target.value);
        onChange(next ? [next] : []);
      }}
    />
  );
}

/**
 * An amount with its currency, sent as "1500.5 EUR": sdk.FieldMoney (EM-109). It keeps every digit, and nothing is not 0.
 * With only one currency, the question does not appear.
 */
export function AmountInput({ field, label, hint, error, value, onChange, onDone }: InputProps) {
  const id = useId();
  const now = value[0] ?? '';
  const [number, own] = now.split(' ');
  const offered = field.currencies ?? [];
  const [currency, setCurrency] = useState(own || offered[0]);
  const written = (one: string, code: string) => decimalText(one, false, undefined, currencyPlaces(code));
  const [text, setText] = useState(() => written(number, currency));
  const sent = (typed: string, code: string) => (typed.trim() ? `${decimalOf(typed) ?? typed.trim()} ${code}` : '');
  useEffect(() => {
    if (sent(text, currency) === now) return;
    setText(written(number, own || currency)); // A template, or someone else, changed it.
    if (own) setCurrency(own);
  }, [now]);
  const put = (typed: string, code: string) => {
    setText(typed);
    setCurrency(code);
    const next = sent(typed, code);
    onChange(next ? [next] : []);
  };
  const input = {
    name: field.name,
    error,
    required: field.required,
    inputMode: 'decimal' as const,
    autoComplete: 'off',
    value: text,
    onChange: (event: { target: { value: string } }) => put(event.target.value, currency),
  };
  if (offered.length < 2 && (!own || own === offered[0]))
    return <TextField {...input} label={`${label} (${currency})`} hint={hint} onBlur={onDone} />;

  return (
    <fieldset
      className="min-w-0 text-start"
      aria-describedby={hint ? id : undefined}
      onBlur={(event) => !event.currentTarget.contains(event.relatedTarget) && onDone?.()}
    >
      <legend className="mb-1.5 text-sm font-medium">{label}</legend>
      <div className="flex items-start gap-2">
        <select
          aria-label={t('core.money.currency_of', { name: label })}
          className={`w-28 shrink-0 ${INPUT}`}
          value={currency}
          onChange={(event) => put(text, event.target.value)}
        >
          {choicesOf(offered, currency).map((one) => (
            <option key={one} value={one}>
              {symbolled(one)}
            </option>
          ))}
        </select>
        <div className="min-w-0 flex-1">
          <TextField {...input} label={t('core.money.amount_of', { name: label })} hideLabel />
        </div>
      </div>
      {hint && (
        <p id={id} className={`mt-1.5 text-xs ${MUTED}`}>
          {hint}
        </p>
      )}
    </fieldset>
  );
}

/** A title above inputs that belong together, with the words that a field has below. */
export function Group({
  label,
  hint,
  error,
  children,
}: Omit<InputProps, 'field' | 'value' | 'onChange'> & { children: ReactNode }) {
  const id = useId();

  return (
    <fieldset className="min-w-0 space-y-1.5 text-start" aria-describedby={hint || error ? id : undefined}>
      <legend className="mb-1.5 text-sm font-medium">{label}</legend>
      {children}
      {(error || hint) && (
        <p id={id} className={`text-xs ${error ? 'text-[var(--status-danger)]' : MUTED}`}>
          {error || hint}
        </p>
      )}
    </fieldset>
  );
}

export function PeriodInput({ value, onChange, onDone, ...about }: InputProps) {
  const [from = '', to = ''] = (value[0] ?? '').split('..');
  const put = (start: string, end: string) => onChange(start || end ? [`${start}..${end}`] : []);

  return (
    <Group {...about}>
      <div className="grid grid-cols-2 gap-3">
        <TextField
          label={t('core.fields.start')}
          type="date"
          value={from}
          onBlur={onDone}
          onChange={(event) => put(event.target.value, to)}
        />
        <TextField
          label={t('core.fields.end')}
          type="date"
          min={from || undefined}
          value={to}
          onBlur={onDone}
          onChange={(event) => put(from, event.target.value)}
        />
      </div>
    </Group>
  );
}

export function ColorInput({ field, label, hint, error, value, onChange, onDone }: InputProps) {
  const now = value[0] ?? '';

  return (
    <div className="relative">
      <TextField
        name={field.name}
        label={label}
        hint={hint}
        error={error}
        required={field.required}
        dir="ltr"
        autoComplete="off"
        maxLength={7}
        placeholder={t('core.fields.color_example')}
        className="ps-14"
        value={now}
        onBlur={onDone}
        onChange={(event) => onChange(event.target.value ? [typedColor(event.target.value)] : [])}
      />
      <input
        type="color"
        aria-label={t('core.fields.pick_color', { field: label })}
        value={isColor(now) ? now : NEUTRAL.solid}
        onBlur={onDone}
        onChange={(event) => onChange([event.target.value.toUpperCase()])}
        className="absolute start-1.5 top-[31px] h-[28px] w-10 cursor-pointer rounded border-0 bg-transparent p-0"
      />
    </div>
  );
}

/** Another record, which the person looks for by its name. */
export function RecordInput({ field, label, hint, error, value, onChange }: InputProps) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState('');
  const [found, setFound] = useState<Option[]>();
  const [failed, setFailed] = useState(false);
  const [chosen, setChosen] = useState<Option | undefined>(field.options?.[0]);
  const box = useRef<HTMLDivElement>(null);
  const id = useId();
  useDismiss(box, open, () => setOpen(false));
  const now = value[0] ?? '';
  const known = [chosen, ...(field.options ?? []), ...(found ?? [])].find((one) => one?.value === now);

  useEffect(() => {
    if (!open) return;
    const stop = new AbortController();
    const timer = setTimeout(
      () => {
        fetch(`${field.source}?q=${encodeURIComponent(text.trim())}`, {
          headers: { Accept: 'application/json' },
          signal: stop.signal,
        })
          .then(async (response) => {
            if (!response.ok) throw new Error(`The records answered ${response.status}`);
            setFound(((await response.json()) as { options: Option[] }).options);
            setFailed(false);
          })
          .catch(() => !stop.signal.aborted && setFailed(true));
      },
      text ? 250 : 0,
    );

    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [open, text, field.source]);

  const pick = (option?: Option) => {
    setChosen(option);
    setOpen(false);
    setText('');
    onChange(option ? [option.value] : []);
  };

  return (
    <div className="space-y-1.5 text-start">
      <span id={`${id}-label`} className="block text-sm font-medium">
        {label}
      </span>
      <div ref={box} className="relative">
        <button
          id={id}
          type="button"
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-labelledby={`${id}-label ${id}`}
          aria-describedby={hint || error ? `${id}-hint` : undefined}
          onClick={() => setOpen(!open)}
          className={`flex w-full items-center gap-2 text-start ${INPUT}`}
        >
          <bdi className={`min-w-0 flex-1 truncate ${now ? '' : MUTED}`}>
            {now && known ? optionText(known) : t('core.fields.no_value')}
          </bdi>
          <IconChevronDown className={`size-4 shrink-0 ${MUTED}`} />
        </button>
        {open && (
          <div
            role="dialog"
            aria-label={label}
            className="absolute inset-x-0 top-full z-40 mt-1 max-h-72 overflow-y-auto rounded-md border border-[var(--border-strong)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-lg)]"
          >
            <input
              type="search"
              autoFocus
              aria-label={t('core.filters.find_in', { filter: label })}
              placeholder={t('core.fields.find_record')}
              maxLength={100}
              value={text}
              onChange={(event) => setText(event.target.value)}
              onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
              className={`mb-1 w-full placeholder:text-[var(--text-secondary)] ${INPUT}`}
            />
            {now && (
              <button type="button" className={`${CHOICE} ${MUTED}`} onClick={() => pick()}>
                {t('core.fields.no_value')}
              </button>
            )}
            {found?.map((option) => (
              <button
                key={option.value}
                type="button"
                aria-pressed={option.value === now}
                className={`${CHOICE} aria-pressed:font-medium`}
                onClick={() => pick(option)}
              >
                <span className="min-w-0">
                  <bdi className="block break-words">{optionText(option)}</bdi>
                  {option.detail && <bdi className={`block text-xs break-words ${MUTED}`}>{option.detail}</bdi>}
                </span>
              </button>
            ))}
            {(failed || found?.length === 0) && (
              <p role="status" className={`p-2.5 text-sm ${MUTED}`}>
                {failed ? t('core.fields.records_failed') : t('core.filters.nothing')}
              </p>
            )}
          </div>
        )}
      </div>
      {(error || hint) && (
        <p id={`${id}-hint`} className={`text-xs ${error ? 'text-[var(--status-danger)]' : MUTED}`}>
          {error || hint}
        </p>
      )}
    </div>
  );
}

/** For whoever may create custom fields: where to change those of a form, or to create the first one. */
export function FieldsLink({ kind, fields }: { kind: string; fields: Field[] }) {
  const { user } = usePage<SharedProps>().props;
  if (!user.changesFields) return null;
  const some = fields.some((field) => field.text);
  const link = (
    <Link href={fieldsOf(kind)} className="underline underline-offset-4">
      {t(some ? 'core.fields.change_these' : 'core.fields.create_one')}
    </Link>
  );

  return (
    <p className={`text-start text-xs ${MUTED}`}>
      {!some && `${t('core.fields.missing_something')} `}
      {link}
    </p>
  );
}
