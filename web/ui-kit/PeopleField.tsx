import { useId, useRef, useState } from 'react';
import { CheckboxField } from './CheckboxField';
import { t } from './i18n';
import { IconChevronDown } from './icons';
import { useDismiss } from './useDismiss';

export interface PeopleChoice {
  value: string;
  label: string;
  /** Their role, for example. The search also reads it. */
  hint?: string;
  /** Always chosen, and nobody removes it here. */
  fixed?: boolean;
}

export interface PeopleFieldProps {
  label: string;
  hint?: string;
  error?: string;
  choices: PeopleChoice[];
  value: string[];
  onChange: (value: string[]) => void;
  /** Runs when the list closes, for a page that saves without a button. */
  onClose?: () => void;
}

const SHOWN = 2;
const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

/** Chooses people from a list with a search. Closed, it takes the space of one field. */
export function PeopleField({ label, hint, error, choices, value, onChange, onClose }: PeopleFieldProps) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const box = useRef<HTMLDivElement>(null);
  const id = useId();
  const close = () => {
    setOpen(false);
    onClose?.();
  };
  useDismiss(box, open, close);

  const isChosen = (choice: PeopleChoice) => choice.fixed || value.includes(choice.value);
  const names = choices.filter(isChosen).map((choice) => choice.label);
  const more = names.length - SHOWN;
  const summary =
    more > 0
      ? t('core.form.and_more', { names: names.slice(0, SHOWN).join(', '), count: more })
      : names.join(', ') || t('core.form.none_chosen');

  const found = choices.filter((choice) =>
    plain(`${choice.label} ${choice.hint ?? ''}`).includes(plain(search.trim())),
  );
  const free = found.filter((choice) => !choice.fixed).map((choice) => choice.value);
  const others = value.filter((one) => !free.includes(one));

  return (
    <div ref={box} className="relative space-y-1.5 text-start">
      <span id={`${id}-label`} className="block text-sm font-medium">
        {label}
      </span>
      <button
        id={id}
        type="button"
        aria-expanded={open}
        aria-labelledby={`${id}-label ${id}`}
        aria-describedby={error ? `${id}-error` : hint ? `${id}-hint` : undefined}
        onClick={() => {
          if (open) return close();
          setSearch('');
          setOpen(true);
        }}
        className="flex w-full items-center gap-2 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-start text-sm focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)] max-md:text-base"
      >
        <span className="min-w-0 flex-1 truncate">{summary}</span>
        <IconChevronDown className="size-4 shrink-0 text-[var(--text-secondary)]" />
      </button>
      {open && (
        <div
          role="group"
          aria-label={label}
          className="absolute inset-x-0 top-full z-30 mt-1 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] shadow-[var(--shadow-sm)]"
        >
          <div className="space-y-2 border-b border-[var(--border-subtle)] p-3">
            <input
              type="search"
              autoFocus
              aria-label={t('core.form.search_people')}
              placeholder={t('core.form.search_people')}
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              // Enter would send the whole form.
              onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
              className="w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)]"
            />
            <div className="flex gap-4 text-sm text-[var(--text-secondary)]">
              <button type="button" className="min-h-8 underline" onClick={() => onChange([...others, ...free])}>
                {t('core.form.choose_all')}
              </button>
              <button type="button" className="min-h-8 underline" onClick={() => onChange(others)}>
                {t('core.form.choose_none')}
              </button>
            </div>
          </div>
          <div className="max-h-60 space-y-3 overflow-y-auto p-3">
            {found.map((choice) => (
              <CheckboxField
                key={choice.value}
                label={choice.label}
                hint={choice.hint}
                disabled={choice.fixed}
                checked={isChosen(choice)}
                onChange={(event) =>
                  onChange(
                    event.target.checked ? [...value, choice.value] : value.filter((one) => one !== choice.value),
                  )
                }
              />
            ))}
            {found.length === 0 && (
              <p className="text-sm text-[var(--text-secondary)]">{t('core.form.nothing_found')}</p>
            )}
          </div>
        </div>
      )}
      {hint && !error && (
        <p id={`${id}-hint`} className="text-xs text-[var(--text-secondary)]">
          {hint}
        </p>
      )}
      {error && (
        <p id={`${id}-error`} className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </div>
  );
}
