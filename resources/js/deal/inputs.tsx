import { useEffect, useState } from 'react';
import { TextAreaField, TextField, t, type Scope } from '../../../web/ui-kit';
import { WRONG, readAmount, readPercent, writeAmount, writePercent } from './deal';

interface NumberInputProps {
  label: string;
  hint?: string;
  error?: string;
  /** Only screen readers get the label, because a title above already says it. */
  hidden?: boolean;
  value: number;
  onChange: (value: number) => void;
}

interface TypedProps extends NumberInputProps {
  read: (text: string) => number;
  write: (value: number) => string;
  wrong: string;
  /** What changes how a number is written. */
  way: string;
}

/** Keeps what the person types, and says when it is not a number. */
function Typed({ label, hint, error, hidden, value, onChange, read, write, wrong, way }: TypedProps) {
  const [text, setText] = useState(() => write(value));
  useEffect(() => {
    if (read(text) !== value) setText(value === WRONG ? text : write(value)); // Something else changed it.
  }, [value, way]);

  return (
    <TextField
      label={label}
      hint={hint}
      error={read(text) === WRONG ? wrong : error}
      hideLabel={hidden}
      inputMode="decimal"
      autoComplete="off"
      value={text}
      onChange={(event) => {
        setText(event.target.value);
        onChange(read(event.target.value));
      }}
    />
  );
}

export function MoneyInput({ currency, ...props }: NumberInputProps & { currency: string }) {
  return (
    <Typed
      {...props}
      way={currency}
      read={(text) => readAmount(text, currency)}
      write={(value) => writeAmount(value, currency)}
      wrong={t('core.deal.not_an_amount')}
    />
  );
}

export function PercentInput(props: NumberInputProps) {
  return (
    <Typed
      {...props}
      way=""
      read={readPercent}
      write={(value) => writePercent(value)}
      wrong={t('core.deal.percent_wrong', { line: 0 })}
    />
  );
}

/** A whole number. An empty one is 0, which the server refuses where it makes no sense. */
export function CountInput({ label, hint, value, max, onChange }: NumberInputProps & { max: number }) {
  return (
    <TextField
      label={label}
      hint={hint}
      type="number"
      inputMode="numeric"
      min={1}
      max={max}
      step={1}
      value={value || ''}
      onChange={(event) => onChange(Math.max(0, Math.trunc(Number(event.target.value) || 0)))}
    />
  );
}

/** What somebody gets for the price. All of it is optional. */
export function ScopeFields({ scope, onChange }: { scope: Scope; onChange: (change: Partial<Scope>) => void }) {
  return (
    <>
      <TextAreaField
        label={t('core.deal.includes')}
        hint={t('core.deal.includes_help')}
        rows={3}
        maxLength={2000}
        value={scope.includes}
        onChange={(event) => onChange({ includes: event.target.value })}
      />
      <TextAreaField
        label={t('core.deal.excludes')}
        hint={t('core.deal.excludes_help')}
        rows={3}
        maxLength={2000}
        value={scope.excludes}
        onChange={(event) => onChange({ excludes: event.target.value })}
      />
      <TextField
        label={t('core.deal.term')}
        hint={t('core.deal.term_help')}
        autoComplete="off"
        maxLength={160}
        value={scope.term}
        onChange={(event) => onChange({ term: event.target.value })}
      />
      <TextAreaField
        label={t('core.deal.needs')}
        hint={t('core.deal.needs_help')}
        rows={2}
        maxLength={2000}
        value={scope.needs}
        onChange={(event) => onChange({ needs: event.target.value })}
      />
    </>
  );
}
