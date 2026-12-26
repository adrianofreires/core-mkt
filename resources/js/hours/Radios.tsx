import { useId } from 'react';

interface RadiosProps<T extends string> {
  legend: string;
  /** The question shows beside its answers, on a surface of its own. */
  asks?: boolean;
  options: { id: T; name: string }[];
  value: T;
  onChange: (value: T) => void;
}

/** A question with few answers. */
export function Radios<T extends string>({ legend, asks, options, value, onChange }: RadiosProps<T>) {
  const group = useId();

  return (
    <fieldset className={`text-start text-sm ${asks ? 'rounded-md bg-[var(--surface-subtle)] px-3 py-2' : ''}`}>
      <legend className={asks ? 'sr-only' : 'mb-1 font-medium'}>{legend}</legend>
      {asks && (
        <p aria-hidden="true" className="pt-1 font-medium">
          {legend}
        </p>
      )}
      {options.map((option) => (
        <label key={option.id} className="flex min-h-9 items-center gap-2.5 max-md:min-h-11">
          <input
            type="radio"
            name={group}
            checked={value === option.id}
            onChange={() => onChange(option.id)}
            className="size-4 shrink-0 accent-[var(--accent-solid)]"
          />
          {option.name}
        </label>
      ))}
    </fieldset>
  );
}
