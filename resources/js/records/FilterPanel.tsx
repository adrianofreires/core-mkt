import { Fragment, useEffect, useRef, useState } from 'react';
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
  SelectField,
  TextField,
  currencyText,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { CHECK, CHOICE, Choices } from './Choices';
import { CONTAINS, DAYS, NO_VALUE, chosenText, dayText, rangeOf, sameChosen, usedOf, type Chosen } from './filters';
import { MUTED } from './look';
import { nameOf, type Filter, type SavedFilter } from './types';
import { decimalOf, decimalText } from './numbers';
import { byName } from './Options';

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
  const title = filter ? nameOf(filter) : t('core.filters.saved');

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
          {filters.map((one, at) => {
            const count = chosen[one.name]?.length ?? 0;
            const first = one.text && !filters[at - 1]?.text;

            return (
              <Fragment key={one.name}>
                {first && (
                  <p
                    className={`mt-1.5 border-t border-[var(--border-subtle)] px-2.5 pt-3 pb-1 text-xs font-medium ${MUTED}`}
                  >
                    {t('core.fields.title')}
                  </p>
                )}
                <button {...entry(one.name)}>
                  <span className="min-w-0 flex-1 break-words">{nameOf(one)}</span>
                  {count > 0 && (
                    <span className="text-xs font-medium tabular-nums">
                      <span className="sr-only">{t('core.filters.chosen')} </span>
                      {one.dates || one.kind ? <IconCheck className="size-4" /> : formatNumber(count)}
                    </span>
                  )}
                  {further}
                </button>
              </Fragment>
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
          ) : filter.kind ? (
            <Written
              key={filter.name}
              filter={filter}
              value={chosen[filter.name] ?? []}
              onChange={(values) => onChange({ ...chosen, [filter.name]: values })}
            />
          ) : (
            <Choices
              key={filter.name}
              label={title}
              options={byName(filter.options ?? [])}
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
                .map((filter) => `${nameOf(filter)}: ${chosenText(filter, one.values[filter.name])}`)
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

interface WrittenProps {
  filter: Filter;
  value: string[];
  onChange: (value: string[]) => void;
}

/** A range of numbers or of hours, or a part of a text, and those without any. The list waits for the person to stop. */
function Written({ filter, value, onChange }: WrittenProps) {
  const none = value.includes(NO_VALUE);
  const kept = value.find((one) => one !== NO_VALUE) ?? '';
  const [span, own] = kept.split(' ');
  const ends = rangeOf(filter.currencies ? span : kept);
  const [currency, setCurrency] = useState(own || filter.currencies?.[0]);
  const number = filter.kind === 'number';
  const [text, setText] = useState(kept.replace(CONTAINS, ''));
  const [from, setFrom] = useState(number ? decimalText(ends[0], false) : ends[0]);
  const [to, setTo] = useState(number ? decimalText(ends[1], false) : ends[1]);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const put = (now: string, without = none) => {
    clearTimeout(timer.current);
    onChange([...(now ? [now] : []), ...(without ? [NO_VALUE] : [])]);
  };
  const later = (now: string) => {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => put(now), 400);
  };
  const range = (start: string, end: string, code = currency) => {
    const read = (one: string) => (number && one.trim() ? decimalOf(one) : one.trim());
    const [first, last] = [read(start), read(end)];
    if (first !== null && last !== null) later(first || last ? `${first}..${last}${code ? ` ${code}` : ''}` : '');
  };
  const wrong = (one: string) =>
    number && one.trim() && decimalOf(one) === null ? t('core.fields.not_a_number') : undefined;
  const shared = number ? { inputMode: 'decimal' as const } : { type: 'time' };

  return (
    <>
      <label className={`${CHOICE} cursor-pointer`}>
        <input type="checkbox" className={CHECK} checked={none} onChange={(event) => put(kept, event.target.checked)} />
        {moduleText(filter.none ?? '')}
      </label>
      <div className="mt-2 border-t border-[var(--border-subtle)] px-2.5 pt-3">
        {filter.kind === 'text' ? (
          <TextField
            label={t('core.fields.contains')}
            autoComplete="off"
            maxLength={100}
            value={text}
            onChange={(event) => {
              setText(event.target.value);
              later(event.target.value.trim() && CONTAINS + event.target.value.trim());
            }}
          />
        ) : (
          <div className="grid grid-cols-2 gap-2">
            {(filter.currencies?.length ?? 0) > 1 && (
              <div className="col-span-2">
                <SelectField
                  label={t('core.money.currency')}
                  value={currency}
                  onChange={(event) => {
                    setCurrency(event.target.value);
                    range(from, to, event.target.value);
                  }}
                >
                  {filter.currencies?.map((one) => (
                    <option key={one} value={one}>
                      {currencyText(one)}
                    </option>
                  ))}
                </SelectField>
              </div>
            )}
            <TextField
              {...shared}
              label={t('core.filters.from')}
              value={from}
              error={wrong(from)}
              onChange={(event) => {
                setFrom(event.target.value);
                range(event.target.value, to);
              }}
            />
            <TextField
              {...shared}
              label={t('core.filters.to')}
              value={to}
              error={wrong(to)}
              onChange={(event) => {
                setTo(event.target.value);
                range(from, event.target.value);
              }}
            />
          </div>
        )}
      </div>
    </>
  );
}
