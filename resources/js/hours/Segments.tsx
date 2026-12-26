import { MUTED } from '../records/look';

interface SegmentsProps<T extends string> {
  name: string;
  options: { id: T; name: string }[];
  value: T;
  onChange: (value: T) => void;
}

/** Ways to see the same thing, side by side. */
export function Segments<T extends string>({ name, options, value, onChange }: SegmentsProps<T>) {
  return (
    <div
      role="group"
      aria-label={name}
      className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5 max-md:flex-1"
    >
      {options.map((option) => (
        <button
          key={option.id}
          type="button"
          aria-pressed={value === option.id}
          onClick={() => onChange(option.id)}
          className={`min-h-8 rounded px-2.5 text-[13px] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 max-md:flex-1 ${
            value === option.id ? 'bg-[var(--surface-subtle)] font-medium' : MUTED
          }`}
        >
          {option.name}
        </button>
      ))}
    </div>
  );
}
