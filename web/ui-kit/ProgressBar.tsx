export interface ProgressBarProps {
  /** From 0 to 100. */
  value: number;
  /** For screen readers. Leave it out when a text beside the bar says the same. */
  label?: string;
}

export function ProgressBar({ value, label }: ProgressBarProps) {
  const role = label
    ? {
        role: 'progressbar',
        'aria-label': label,
        'aria-valuenow': Math.round(value),
        'aria-valuemin': 0,
        'aria-valuemax': 100,
      }
    : { 'aria-hidden': true };

  return (
    <span {...role} className="block h-1.5 w-full overflow-hidden rounded-full bg-[var(--surface-subtle)]">
      <span
        className="block h-full rounded-full bg-[var(--accent-solid)]"
        style={{ width: `${Math.min(100, Math.max(0, value))}%` }}
      />
    </span>
  );
}
