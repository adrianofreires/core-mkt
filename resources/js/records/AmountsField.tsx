import { useState } from 'react';
import { IconButton, IconX, formatNumber, moduleText, t } from '../../../web/ui-kit';
import { encodeRow, rowOf } from './fields';
import { IconName } from './IconName';
import { INPUT, MUTED } from './look';
import { Options } from './Options';
import { optionText, type Field } from './types';

interface AmountsFieldProps {
  field: Field;
  /** Rows of an option and how many of it. */
  value: string[];
  error?: string;
  onChange: (value: string[]) => void;
  /** The person finished with a number. */
  onDone?: () => void;
}

const ROW =
  'grid grid-cols-[minmax(0,1fr)_6.5rem_2.25rem] items-center gap-2 max-md:grid-cols-[minmax(0,1fr)_6.5rem_2.75rem]';

/** Some options, each with how many of it: the channels of a task, and the pieces for each one. */
export function AmountsField({ field, value, error, onChange, onDone }: AmountsFieldProps) {
  // A number that someone is typing is not always one that the field accepts, such as an empty one.
  const [typing, setTyping] = useState<{ option: string; text: string }>();
  const options = field.options ?? [];
  const [what, many] = field.columns ?? [];
  const most = field.max ?? 999;
  const rows = value.map(rowOf);
  const find = (option: string) => options.find((other) => other.value === option);
  const nameOf = (option: string) => {
    const one = find(option);

    return one ? optionText(one) : '';
  };
  const rest = options.filter((one) => !rows.some(([option]) => option === one.value));
  const total = rows.reduce((sum, [, count]) => sum + Number(count), 0);
  const label = moduleText(field.label);

  return (
    <fieldset className="min-w-0 space-y-2 text-start">
      <legend className="mb-1.5 text-sm font-medium">{label}</legend>
      {rows.length > 0 && (
        <div aria-hidden="true" className={`${ROW} text-xs ${MUTED}`}>
          <span>{moduleText(what.label)}</span>
          <span>{moduleText(many.label)}</span>
        </div>
      )}
      {rows.map(([option, count]) => (
        <div key={option} className={`${ROW} text-sm`}>
          <IconName icon={find(option)?.icon}>
            <bdi className="min-w-0 break-words">{nameOf(option)}</bdi>
          </IconName>
          <input
            type="number"
            inputMode="numeric"
            min={1}
            max={most}
            step={1}
            aria-label={t('core.form.amount_of', { field: moduleText(many.label), name: nameOf(option) })}
            value={typing?.option === option ? typing.text : count}
            onChange={(event) => {
              const text = event.target.value;
              setTyping({ option, text });
              const number = Number(text);
              if (Number.isInteger(number) && number >= 1 && number <= most)
                onChange(rows.map((row) => encodeRow(row[0] === option ? [option, String(number)] : row)));
            }}
            onBlur={() => {
              setTyping(undefined);
              onDone?.();
            }}
            className={`h-10 w-full tabular-nums max-md:h-11 ${INPUT}`}
          />
          <IconButton
            label={t('core.form.remove_amount', { name: nameOf(option) })}
            onClick={() => onChange(rows.filter((row) => row[0] !== option).map(encodeRow))}
          >
            <IconX />
          </IconButton>
        </div>
      ))}
      {rows.length > 1 && (
        <div className={`${ROW} border-t border-[var(--border-subtle)] pt-2 text-sm`}>
          <span className={MUTED}>{t('core.records.total')}</span>
          <span className="ps-3 font-medium tabular-nums">{formatNumber(total)}</span>
        </div>
      )}
      {rest.length > 0 && (
        <select
          aria-label={moduleText(what.hint ?? field.label)}
          value=""
          onChange={(event) =>
            event.target.value && onChange([...rows, [event.target.value, '1']].map((row) => encodeRow(row)))
          }
          className={`h-10 w-full max-md:h-11 ${INPUT}`}
        >
          <option value="">{moduleText(what.hint ?? field.label)}</option>
          <Options options={rest} />
        </select>
      )}
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </fieldset>
  );
}
