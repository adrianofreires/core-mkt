import { weekdayName, weekdayOf } from './repeat';
import { weekGrid } from './boards/days';

interface DayTogglesProps {
  label: string;
  /** From 0 on Monday to 6 on Sunday. */
  value: number[];
  onChange: (days: number[]) => void;
}

/** Chooses days of the week, in the order of the language of the page. At least one stays. */
export function DayToggles({ label, value, onChange }: DayTogglesProps) {
  return (
    <fieldset>
      <legend className="mb-2 text-sm font-medium">{label}</legend>
      <div className="flex flex-wrap gap-1.5">
        {/* Any week has the order. */}
        {weekGrid('2030-01-09')
          .map(weekdayOf)
          .map((day) => {
            const on = value.includes(day);

            return (
              <button
                key={day}
                type="button"
                aria-pressed={on}
                aria-label={weekdayName(day)}
                onClick={() => {
                  const left = on ? value.filter((one) => one !== day) : [...value, day];
                  if (left.length > 0) onChange(left.sort((a, b) => a - b));
                }}
                className={`min-h-10 rounded-md border px-3 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${
                  on
                    ? 'border-[var(--accent-solid)] bg-[var(--accent-soft)] font-medium'
                    : 'border-[var(--border-strong)] text-[var(--text-secondary)]'
                }`}
              >
                {weekdayName(day, 'short')}
              </button>
            );
          })}
      </div>
    </fieldset>
  );
}
