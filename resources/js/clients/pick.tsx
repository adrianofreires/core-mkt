import type { ReactNode } from 'react';
import { t } from '../../../web/ui-kit';
import { MUTED } from '../records/look';

// Small parts of the forms about accesses, of the team and of the portal.

/** What is wrong with a choice. */
export const Problem = ({ children }: { children?: string }) =>
  children ? (
    <p role="alert" className="text-start text-xs text-[var(--status-danger)]">
      {children}
    </p>
  ) : null;

/** Shows the password while the person writes it. */
export const Shown = ({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) => (
  <label className={`flex min-h-9 items-center gap-2 text-start text-sm max-md:min-h-11 ${MUTED}`}>
    <input type="checkbox" checked={on} onChange={(event) => onChange(event.target.checked)} />
    {t('core.auth.show_password')}
  </label>
);

export const Aside = ({ children }: { children: ReactNode }) => (
  <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-start text-xs">{children}</p>
);

export const Radios = ({ label, children }: { label: string; children: ReactNode }) => (
  <fieldset className="space-y-2 text-start">
    <legend className="mb-1.5 text-sm font-medium">{label}</legend>
    {children}
  </fieldset>
);

interface RadioProps {
  name: string;
  checked: boolean;
  label: ReactNode;
  help?: string;
  onPick: () => void;
}

export function Radio({ name, checked, label, help, onPick }: RadioProps) {
  return (
    <label className="flex min-h-9 items-start gap-2.5 text-sm">
      <input
        type="radio"
        name={name}
        checked={checked}
        onChange={onPick}
        className="mt-0.5 size-4 accent-[var(--accent-solid)]"
      />
      <span className="min-w-0 break-words">
        {label}
        {help && <span className={`block text-xs ${MUTED}`}>{help}</span>}
      </span>
    </label>
  );
}
