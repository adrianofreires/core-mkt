export interface SwitchProps {
  on: boolean;
  /** What it turns on. The switch itself says whether it is. */
  label: string;
  disabled?: boolean;
  onChange: (on: boolean) => void;
}

/** Turns something on or off at once. In a form that has to be saved, use a CheckboxField. */
export function Switch({ on, label, disabled, onChange }: SwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!on)}
      className="relative z-10 inline-flex size-11 shrink-0 items-center justify-center rounded-md focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)] disabled:opacity-50"
    >
      <span
        className={`flex h-5 w-9 items-center rounded-full border px-0.5 transition-colors motion-reduce:transition-none ${
          on
            ? 'justify-end border-[var(--accent-solid)] bg-[var(--accent-solid)]'
            : 'border-[var(--text-secondary)] bg-[var(--surface-base)]'
        }`}
      >
        <span
          className={`size-3.5 rounded-full ${on ? 'bg-[var(--accent-on-solid)]' : 'bg-[var(--text-secondary)]'}`}
        />
      </span>
    </button>
  );
}
