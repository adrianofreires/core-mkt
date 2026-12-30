import type { ReactNode } from 'react';
import { Button, t } from '../../../web/ui-kit';
import { CARD, MUTED } from '../records/look';

export function Rows({ children }: { children: ReactNode }) {
  return <div className={`${CARD} divide-y divide-[var(--border-subtle)]`}>{children}</div>;
}

export function Row({ title, about, children }: { title: string; about?: ReactNode; children: ReactNode }) {
  return (
    <section className="grid gap-4 p-5 md:grid-cols-[11rem_minmax(0,1fr)] md:gap-8">
      <div>
        <h3 className="text-sm font-medium break-words">{title}</h3>
        {about && <div className={`mt-1 text-xs ${MUTED}`}>{about}</div>}
      </div>
      <div className="min-w-0 space-y-4">{children}</div>
    </section>
  );
}

/** A line of a list: a name, what is said of it, and what can be done with it. */
export function Item({ title, children, actions }: { title: ReactNode; children?: ReactNode; actions?: ReactNode }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
      <div className="min-w-0 space-y-1 text-start">
        <p className="text-sm font-medium break-words">{title}</p>
        <div className={`space-y-1 text-xs break-words tabular-nums ${MUTED}`}>{children}</div>
      </div>
      {actions}
    </li>
  );
}

interface SaveBarProps {
  dirty: boolean;
  /** False while something is missing. */
  ready?: boolean;
  busy: boolean;
  /** The button of something new, which also exists before anything changed. */
  create?: string;
  onSave: () => void;
  onCancel: () => void;
}

/** Save and Cancel exist only while something changed. */
export function SaveBar({ dirty, ready = true, busy, create, onSave, onCancel }: SaveBarProps) {
  if (!dirty) return null;

  return (
    <div className="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-canvas)] px-4 py-3 md:mx-0 md:px-0">
      <Button variant="primary" disabled={!ready || busy} onClick={onSave}>
        {create ?? t('core.records.save')}
      </Button>
      <Button variant="ghost" disabled={busy} onClick={onCancel}>
        {t('core.form.cancel')}
      </Button>
      {!create && (
        <span role="status" className={`text-xs ${MUTED}`}>
          {t('core.settings.unsaved')}
        </span>
      )}
    </div>
  );
}
