import type { ReactNode } from 'react';
import { IconCheck, t } from '../../../../web/ui-kit';
import { CARD, H2, MUTED } from '../look';

/** A link in the middle of a text that is a button. */
export const TEXT_BUTTON = 'min-h-8 text-start text-sm underline underline-offset-4';

export function Section({ title, about, children }: { title: string; about?: ReactNode; children?: ReactNode }) {
  return (
    <section className={CARD}>
      <div className={`px-4 py-3 ${children ? 'border-b border-[var(--border-subtle)]' : ''}`}>
        <h2 className={H2}>{title}</h2>
        {about && <div className={`mt-0.5 max-w-[70ch] text-sm ${MUTED}`}>{about}</div>}
      </div>
      {children}
    </section>
  );
}

export function Steps({ at }: { at: number }) {
  const names = [t('core.import.step_send'), t('core.import.step_columns'), t('core.import.step_review')];

  return (
    <ol className="flex flex-wrap gap-x-5 gap-y-1 text-sm">
      {names.map((name, index) => (
        <li
          key={name}
          aria-current={index === at ? 'step' : undefined}
          className={`inline-flex items-center gap-2 ${index === at ? 'font-medium' : `max-sm:hidden ${MUTED}`}`}
        >
          <span
            className={`inline-flex size-6 items-center justify-center rounded-full border text-xs tabular-nums ${
              index === at
                ? 'border-[var(--accent-solid)] bg-[var(--accent-solid)] text-[var(--accent-on-solid)]'
                : 'border-[var(--border-strong)]'
            }`}
          >
            {index < at ? <IconCheck className="size-3.5" /> : index + 1}
          </span>
          {name}
        </li>
      ))}
    </ol>
  );
}

export function Check({
  checked,
  onChange,
  children,
}: {
  checked: boolean;
  onChange: (on: boolean) => void;
  children: ReactNode;
}) {
  return (
    <label className="flex min-h-10 cursor-pointer items-center gap-2.5 rounded px-1 text-sm max-md:min-h-11">
      <input
        type="checkbox"
        className="size-4 shrink-0 accent-[var(--accent-solid)]"
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
      />
      {children}
    </label>
  );
}
