import { useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  IconArrow,
  IconButton,
  IconCheck,
  IconChevronRight,
  IconStar,
  IconTrash,
  IconX,
  TextField,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { CHECK, CHOICE, Choices } from './Choices';
import { DAYS, chosenText, dayText, rangeOf, sameChosen, usedOf, type Chosen } from './filters';
import { MUTED } from './look';
import type { Filter, SavedFilter } from './types';

/** The part of the panel with the filters that the person saved. */
export const SAVED = '*';

interface FilterPanelProps {
  filters: Filter[];
  chosen: Chosen;
  onChange: (chosen: Chosen) => void;
  saved: SavedFilter[];
  /** The name of the list, which the saved filters belong to. */
  listKey: string;
  /** How many records there are now, such as "42 tasks". */
  records: string;
  /** The filter that is open, or empty for the list of them, which only a phone shows alone. */
  at: string;
  onOpen: (name: string) => void;
  onClose: () => void;
}

/** Every filter of a list. On a phone it fills the screen, with one filter at a time. */
export function FilterPanel(props: FilterPanelProps) {
  const { filters, chosen, onChange, saved, listKey, records, at, onOpen, onClose } = props;
  const [name, setName] = useState<string>();
  const [error, setError] = useState<string>();
  const now = at === SAVED && saved.length === 0 ? '' : at || filters[0].name;
  const filter = filters.find((one) => one.name === now) ?? (now === SAVED ? undefined : filters[0]);
  const used = usedOf(filters, chosen);
  const title = filter ? moduleText(filter.label) : t('core.filters.saved');

  const save = () => {
    if (!name?.trim()) return;
    const values = Object.fromEntries(used.map((one) => [one.name, chosen[one.name]]));
    router.post(
      '/app/filters',
      { list: listKey, name: name.trim(), values },
      {
        preserveState: true,
        preserveScroll: true,
        onError: (errors) => setError(Object.values(errors)[0]),
        onSuccess: () => {
          setName(undefined);
          onOpen(SAVED);
        },
      },
    );
  };

  const entry = (id: string) => ({
    type: 'button' as const,
    'aria-pressed': id === (filter?.name ?? SAVED),
    onClick: () => onOpen(id),
    className: `${CHOICE} aria-pressed:md:bg-[var(--surface-subtle)] aria-pressed:md:font-medium`,
  });
  const further = <IconChevronRight className={`size-4 shrink-0 md:hidden rtl:-scale-x-100 ${MUTED}`} />;

  return (
    <div
      role="dialog"
      aria-label={t('core.records.filters')}
      className="absolute end-0 top-full z-40 mt-2 flex h-[31rem] w-[36rem] max-w-[calc(100vw-2rem)] flex-col rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-elevated)] text-start shadow-[var(--shadow-lg)] max-md:fixed max-md:inset-0 max-md:mt-0 max-md:h-dvh max-md:w-full max-md:max-w-none max-md:rounded-none max-md:border-0"
    >
      <div className="flex min-h-14 items-center gap-2 border-b border-[var(--border-subtle)] px-3 md:hidden">
        {at && (
          <IconButton label={t('core.filters.back')} onClick={() => onOpen('')}>
            <IconArrow className="size-4 ltr:-scale-x-100" />
          </IconButton>
        )}
        <h2 className="flex-1 px-1 text-base font-semibold">{at ? title : t('core.records.filters')}</h2>
        <IconButton label={t('core.records.close')} onClick={onClose}>
          <IconX />
        </IconButton>
      </div>

      <div className="flex min-h-0 flex-1">
        <div
          className={`w-52 shrink-0 space-y-0.5 overflow-y-auto border-e border-[var(--border-subtle)] p-2 max-md:w-full max-md:border-e-0 ${at ? 'max-md:hidden' : ''}`}
        >
          {saved.length > 0 && (
            <>
              <button {...entry(SAVED)}>
                <IconStar className={`size-4 shrink-0 ${MUTED}`} />
                <span className="flex-1">{t('core.filters.saved')}</span>
                {further}
              </button>
              <hr className="my-1.5 border-[var(--border-subtle)]" />
            </>
          )}
          {filters.map((one) => {
            const count = chosen[one.name]?.length ?? 0;

            return (
              <button key={one.name} {...entry(one.name)}>
                <span className="flex-1">{moduleText(one.label)}</span>
                {count > 0 && (
                  <span className="text-xs font-medium tabular-nums">
                    <span className="sr-only">{t('core.filters.chosen')} </span>
                    {one.dates ? <IconCheck className="size-4" /> : formatNumber(count)}
                  </span>
                )}
                {further}
              </button>
            );
          })}
        </div>

        <div className={`min-w-0 flex-1 overflow-y-auto p-2 ${at ? '' : 'max-md:hidden'}`}>
          {!filter ? (
            <Saved
              filters={filters}
              chosen={chosen}
              saved={saved}
              onChoose={(values) => {
                onChange(values);
                onClose();
              }}
            />
          ) : filter.dates ? (
            <Days
              key={filter.name}
              filter={filter}
              choice={chosen[filter.name]?.[0]}
              onChange={(choice) => onChange({ ...chosen, [filter.name]: choice ? [choice] : [] })}
            />
          ) : (
            <Choices
              key={filter.name}
              label={title}
              options={filter.options ?? []}
              value={chosen[filter.name] ?? []}
              onChange={(values) => onChange({ ...chosen, [filter.name]: values })}
            />
          )}
        </div>
      </div>

      {name === undefined ? (
        <div className="flex items-center gap-1 border-t border-[var(--border-subtle)] p-2">
          <Button variant="ghost" disabled={used.length === 0} onClick={() => onChange({})}>
            {t('core.filters.clear')}
          </Button>
          <Button
            variant="ghost"
            disabled={used.length === 0 || saved.some((one) => sameChosen(filters, one.values, chosen))}
            onClick={() => setName('')}
          >
            {t('core.filters.save')}
          </Button>
          <Button className="ms-auto" onClick={onClose}>
            {t('core.filters.see', { records })}
          </Button>
        </div>
      ) : (
        <form
          noValidate
          className="border-t border-[var(--border-subtle)] p-2"
          onSubmit={(event) => {
            event.preventDefault();
            save();
          }}
        >
          <div className="flex items-center gap-2">
            <input
              autoFocus
              aria-label={t('core.filters.name')}
              aria-invalid={error ? true : undefined}
              placeholder={t('core.filters.name_example')}
              maxLength={60}
              value={name}
              onChange={(event) => {
                setName(event.target.value);
                setError(undefined);
              }}
              className="min-h-9 min-w-0 flex-1 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 text-sm placeholder:text-[var(--text-secondary)]"
            />
            <Button type="submit" disabled={!name.trim()}>
              {t('core.records.save')}
            </Button>
            <Button variant="ghost" onClick={() => setName(undefined)}>
              {t('core.form.cancel')}
            </Button>
          </div>
          {error && (
            <p role="alert" className="px-1 pt-1.5 text-xs text-[var(--status-danger)]">
              {error}
            </p>
          )}
        </form>
      )}
    </div>
  );
}

interface SavedProps {
  filters: Filter[];
  chosen: Chosen;
  saved: SavedFilter[];
  onChoose: (values: Chosen) => void;
}

function Saved({ filters, chosen, saved, onChoose }: SavedProps) {
  return saved.map((one) => {
    const current = sameChosen(filters, one.values, chosen);

    return (
      <div key={one.id} className="flex items-center">
        <button
          type="button"
          aria-pressed={current}
          onClick={() => onChoose(one.values)}
          className={`${CHOICE} ${current ? 'font-medium' : ''}`}
        >
          <span className="min-w-0 flex-1">
            <bdi className="block break-words">{one.name}</bdi>
            <span className={`block text-xs font-normal break-words ${MUTED}`}>
              {usedOf(filters, one.values)
                .map((filter) => `${moduleText(filter.label)}: ${chosenText(filter, one.values[filter.name])}`)
                .join(' · ')}
            </span>
          </span>
        </button>
        <IconButton
          label={t('core.filters.delete_saved', { name: one.name })}
          onClick={() => router.delete(`/app/filters/${one.id}`, { preserveState: true, preserveScroll: true })}
        >
          <IconTrash />
        </IconButton>
      </div>
    );
  });
}

function Days({ filter, choice, onChange }: { filter: Filter; choice?: string; onChange: (choice: string) => void }) {
  const [from, to] = rangeOf(choice);
  const range = (start: string, end: string) => onChange(start || end ? `${start}..${end}` : '');

  return (
    <>
      {DAYS.filter((day) => day !== 'late' || filter.late).map((day) => (
        <label key={day} className={`${CHOICE} cursor-pointer`}>
          <input
            type="radio"
            name={`day-${filter.name}`}
            className={CHECK}
            checked={choice === day}
            // Once more on the same one takes it away.
            onClick={() => choice === day && onChange('')}
            onChange={() => onChange(day)}
          />
          {dayText(filter, day)}
        </label>
      ))}
      <div className="mt-2 grid grid-cols-2 gap-2 border-t border-[var(--border-subtle)] px-2.5 pt-3">
        <TextField
          label={t('core.filters.from')}
          type="date"
          value={from}
          max={to || undefined}
          onChange={(event) => range(event.target.value, to)}
        />
        <TextField
          label={t('core.filters.to')}
          type="date"
          value={to}
          min={from || undefined}
          onChange={(event) => range(from, event.target.value)}
        />
      </div>
    </>
  );
}
