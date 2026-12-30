import { useState } from 'react';
import { FormatField, TextField, checkNumber, moduleText, numberKey, type Format } from '../../../../web/ui-kit';

interface DocumentFieldProps {
  /** The key of its name in the country. */
  label: string;
  format: Format | null;
  value: string;
  /** What was there, which may stay even when it does not check. */
  had: string;
  error?: string;
  hint?: string;
  onChange: (value: string) => void;
}

/** The document of a person or of a company, as its country writes it. */
export function DocumentField({ label, format, value, had, error, hint, onChange }: DocumentFieldProps) {
  const [left, setLeft] = useState(false);
  if (!format) {
    return (
      <TextField
        label={moduleText(label)}
        dir="ltr"
        autoComplete="off"
        maxLength={40}
        value={value}
        error={error}
        hint={hint}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }
  const wrong = !!numberKey(value) && checkNumber(format, value) === null && numberKey(value) !== numberKey(had);

  return (
    <FormatField
      label={moduleText(label)}
      format={format}
      value={value}
      error={wrong && left ? moduleText(`${format.label}_wrong`) : error}
      hint={hint}
      onBlur={() => setLeft(true)}
      onChange={(next) => {
        setLeft(false);
        onChange(next);
      }}
    />
  );
}
