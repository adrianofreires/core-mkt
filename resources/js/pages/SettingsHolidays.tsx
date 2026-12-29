import { useState, type FormEvent } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Dialog,
  IconButton,
  IconPencil,
  IconTrash,
  SelectField,
  Switch,
  TextField,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { SharedProps } from '../layouts/AgencyLayout';
import { addDays, dayAs } from '../records/boards/days';
import { CARD, MUTED } from '../records/look';
import { todayIn } from '../records/repeat';
import { holidayOn, inYear, nextOf, spanOf, weekdayOf, type Holiday } from '../records/workdays';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/holidays';
// As long as the server takes: workdays.maxDays.
const MOST_DAYS = 60;

interface Kept extends Holiday {
  id: string;
  /** The module that brought it, or empty. */
  source: string;
}

/** A holiday that a Country Pack brings, in one year: modules.PackDay. */
interface PackDay {
  key: string;
  from: string;
  to: string;
  optional: boolean;
}

/** modules.PackHolidays. The texts are of the module. */
interface Pack {
  module: string;
  days: PackDay[];
  optional: { key: string; from: string; to: string; on: boolean; about: boolean }[];
  /** The holidays on which the agency works: in one year or, with 0, in all of them. */
  working: { key: string; year: number }[];
}

interface SettingsHolidaysProps {
  holidays: Kept[];
  packs: Pack[];
  /** The days of the week with work, from 0 on Monday. */
  week: number[];
  maxNameLength: number;
}

type Brought = PackDay & { module: string };

/** A line of the list: a holiday that somebody typed, with the one of a module that it covers, or one of a module. */
interface Line {
  from: string;
  to: string;
  typed?: Kept;
  brought?: Brought;
}

// As many as the server sends: modules.shownYears.
const SHOWN_YEARS = 3;

const weekday = (date: string) => dayAs(date, { weekday: 'short' }).replace('.', '');
const nameOf = (module: string, key: string) => moduleText(`${module}.holiday.${key}`);

const choose = (module: string, key: string, year: number, rests: boolean) =>
  router.put(`${PATH}/country/${module}`, { key, year, rests }, { preserveScroll: true });

function When({ from, to }: { from: string; to: string }) {
  return (
    <span className="w-28 shrink-0 tabular-nums max-md:w-20">
      <span className="block">{spanOf({ name: '', from, to, yearly: false })}</span>
      <span className={`block text-xs ${MUTED}`}>
        {from === to ? weekday(from) : t('core.filters.range', { from: weekday(from), to: weekday(to) })}
      </span>
    </span>
  );
}

export default function SettingsHolidays({ holidays, packs, week, maxNameLength }: SettingsHolidaysProps) {
  const { agency } = usePage<SharedProps>().props;
  const today = todayIn(agency.timeZone);
  const now = Number(today.slice(0, 4));
  // Null while there is nothing to edit, and without an ID for a new one.
  const [editing, setEditing] = useState<Partial<Kept> | null>(null);
  const [removing, setRemoving] = useState<Line | null>(null);
  const [working, setWorking] = useState<Brought | null>(null);
  const [past, setPast] = useState(false);
  const [until, setUntil] = useState(now + 1);

  const typedLine = (typed: Kept): Line => ({ from: typed.from, to: typed.to, typed });
  const all = holidays.map((one) => nextOf(one, today)).toSorted((a, b) => a.from.localeCompare(b.from));
  const gone = all
    .filter((one) => one.to < today)
    .toReversed()
    .map(typedLine);
  // With a module the list has whole years, so what happens every year is in each one.
  const shown = Array.from({ length: until - now + 1 }, (_, at) => now + at);
  const typed = packs.length
    ? holidays
        .flatMap((one) => {
          const next = nextOf(one, today);

          return one.yearly
            ? [next, ...shown.map((year) => inYear(one, year)).filter((other) => other && other.from > next.from)]
            : [one];
        })
        .filter((one) => one !== undefined)
    : all;
  const brought = packs
    .flatMap(({ module, days }) => days.map((day): Brought => ({ ...day, module })))
    .filter((day) => day.to >= today && Number(day.from.slice(0, 4)) <= until);
  const coming = [
    ...typed
      .filter((one) => one.to >= today)
      .map((one): Line => ({
        ...typedLine(one),
        brought: brought.find((day) => day.from <= one.to && day.to >= one.from),
      })),
    // What somebody typed counts, unless the one of the module has other days too.
    ...brought
      .filter((day) => !typed.some((one) => one.from <= day.from && day.to <= one.to))
      .map((day): Line => ({ from: day.from, to: day.to, brought: day })),
  ].toSorted((a, b) => a.from.localeCompare(b.from));
  const years = [...new Set(coming.map((one) => one.from.slice(0, 4)))];
  const resting = packs.flatMap(({ module, working: list }) => list.map((one) => ({ ...one, module })));

  const rows = (list: Line[]) => (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {list.map(({ from, to, typed: own, brought: other }) => {
        const free = from === to && !week.includes(weekdayOf(from));
        const name = own?.name ?? nameOf(other!.module, other!.key);
        const about = [
          own?.yearly && t('core.holidays.yearly'),
          own && other && t('core.holidays.also', { name: nameOf(other.module, other.key) }),
          !own &&
            (other!.optional ? moduleText(`${other!.module}.module.optional_holiday`) : t('core.holidays.national')),
          free && t('core.holidays.no_work'),
        ].filter(Boolean);

        return (
          <li
            key={`${own?.id ?? `${other!.module}.${other!.key}`} ${from}`}
            className="flex min-h-14 items-center gap-3 py-2 ps-4 pe-2 text-start text-sm"
          >
            <When from={from} to={to} />
            <span className="min-w-0 flex-1">
              <bdi className="block font-medium break-words">{name}</bdi>
              {about.length > 0 && <span className={`block text-xs ${MUTED}`}>{about.join(' · ')}</span>}
            </span>
            <span className="flex shrink-0">
              {own ? (
                <>
                  <IconButton
                    label={t('core.holidays.change_named', { name })}
                    // With the dates that somebody typed, and not the next ones.
                    onClick={() => setEditing(holidays.find((one) => one.id === own.id) ?? null)}
                  >
                    <IconPencil />
                  </IconButton>
                  <IconButton
                    label={t('core.holidays.delete_named', { name })}
                    onClick={() => setRemoving({ from, to, typed: own, brought: other })}
                  >
                    <IconTrash />
                  </IconButton>
                </>
              ) : (
                !free && (
                  <Button
                    variant="ghost"
                    aria-label={t('core.holidays.work_named', { name })}
                    onClick={() => setWorking(other!)}
                  >
                    {t('core.holidays.work')}
                  </Button>
                )
              )}
            </span>
          </li>
        );
      })}
    </ul>
  );

  return (
    <SettingsLayout
      help={t('core.holidays.help')}
      action={<Button onClick={() => setEditing({})}>{t('core.holidays.new')}</Button>}
    >
      {coming.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.holidays.none')}</p>}
      {years.map((year) => (
        <section key={year} aria-label={year} className="space-y-2 text-start">
          <h3 className={`text-xs font-medium tabular-nums ${MUTED}`}>{year}</h3>
          {rows(coming.filter((one) => one.from.startsWith(year)))}
        </section>
      ))}
      {packs.length > 0 && until < now + SHOWN_YEARS - 1 && (
        <Button variant="ghost" onClick={() => setUntil(until + 1)}>
          {t('core.holidays.see_year', { year: String(until + 1) })}
        </Button>
      )}
      {gone.length > 0 && (
        <section className="space-y-2 text-start">
          <Button variant="ghost" aria-expanded={past} onClick={() => setPast(!past)}>
            {past ? t('core.holidays.hide_past') : t('core.holidays.past', { count: gone.length })}
          </Button>
          {past && rows(gone)}
        </section>
      )}
      {packs
        .filter(({ optional }) => optional.length > 0)
        .map(({ module, optional }) => (
          <section key={module} className="space-y-2 text-start">
            <h3 className="text-sm font-medium">{moduleText(`${module}.module.optional_holidays`)}</h3>
            <p className={`text-[13px] ${MUTED}`}>{moduleText(`${module}.module.holidays_about`)}</p>
            <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
              {optional.map(({ key, from, to, on, about }) => (
                <li key={key} className="flex min-h-14 items-center gap-3 py-2 ps-4 pe-2 text-sm">
                  <When from={from} to={to} />
                  <span className="min-w-0 flex-1">
                    <span className="block font-medium">{nameOf(module, key)}</span>
                    {about && <span className={`block text-xs ${MUTED}`}>{nameOf(module, `${key}_about`)}</span>}
                  </span>
                  <Switch
                    on={on}
                    label={t('core.holidays.take', { name: nameOf(module, key) })}
                    onChange={(rests) => choose(module, key, 0, rests)}
                  />
                </li>
              ))}
            </ul>
            <p className={`text-[13px] ${MUTED}`}>{t('core.holidays.local')}</p>
          </section>
        ))}
      {resting.length > 0 && (
        <section className="space-y-2 text-start">
          <h3 className="text-sm font-medium">{t('core.holidays.working')}</h3>
          <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
            {resting.map(({ module, key, year }) => (
              <li
                key={`${module}.${key} ${year}`}
                className="flex min-h-14 items-center gap-3 py-2 ps-4 pe-2 text-start text-sm"
              >
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{nameOf(module, key)}</span>
                  <span className={`block text-xs ${MUTED}`}>
                    {year ? t('core.holidays.only_in', { year: String(year) }) : t('core.holidays.every_year')}
                  </span>
                </span>
                <Button
                  variant="ghost"
                  aria-label={t('core.holidays.rest_named', { name: nameOf(module, key) })}
                  onClick={() => choose(module, key, year, true)}
                >
                  {t('core.holidays.rest')}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
      {editing && (
        <HolidayDialog
          holiday={editing}
          others={holidays.filter((one) => one.id !== editing.id)}
          maxNameLength={maxNameLength}
          onClose={() => setEditing(null)}
        />
      )}
      {working && <WorkDialog day={working} onClose={() => setWorking(null)} />}
      {removing?.typed && (
        <ConfirmDialog
          title={t('core.holidays.delete_question', { name: removing.typed.name })}
          confirmLabel={t('core.holidays.delete')}
          onConfirm={() => router.delete(`${PATH}/${removing.typed!.id}`, { preserveScroll: true })}
          onClose={() => setRemoving(null)}
        >
          <p className="text-sm">
            {removing.brought
              ? t('core.holidays.stays', { name: nameOf(removing.brought.module, removing.brought.key) })
              : t('core.holidays.delete_help', {
                  days: removing.from === removing.to ? 1 : 2,
                  yearly: removing.typed.yearly ? 'yes' : 'no',
                })}
          </p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
  );
}

/** Asks in which years the agency works on a holiday that a module brings. */
function WorkDialog({ day: { module, key, from }, onClose }: { day: Brought; onClose: () => void }) {
  const [every, setEvery] = useState(false);
  const year = Number(from.slice(0, 4));

  return (
    <Dialog title={t('core.holidays.work_question', { name: nameOf(module, key) })} onClose={onClose}>
      <SelectField
        label={t('core.holidays.work_when')}
        value={every ? 'every' : 'one'}
        onChange={(event) => setEvery(event.target.value === 'every')}
      >
        <option value="one">{t('core.holidays.only_in', { year: String(year) })}</option>
        <option value="every">{t('core.holidays.every_year')}</option>
      </SelectField>
      <p className={`text-sm ${MUTED}`}>{t('core.holidays.work_help')}</p>
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button
          variant="primary"
          onClick={() => {
            onClose();
            choose(module, key, every ? 0 : year, false);
          }}
        >
          {t('core.holidays.work_do')}
        </Button>
      </div>
    </Dialog>
  );
}

interface HolidayDialogProps {
  holiday: Partial<Kept>;
  others: Kept[];
  maxNameLength: number;
  onClose: () => void;
}

function HolidayDialog({ holiday, others, maxNameLength, onClose }: HolidayDialogProps) {
  const { from: first = '', to: last = '' } = holiday;
  const [now, setNow] = useState({
    name: holiday.name ?? '',
    from: first,
    to: last,
    many: first !== last,
    yearly: holiday.yearly ?? false,
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const set = (part: Partial<typeof now>) => {
    setErrors({});
    setNow({ ...now, ...part });
  };
  const { name, from, many, yearly } = now;
  const to = many ? now.to : from;

  const backwards = !!from && !!to && to < from;
  const long = !!from && !!to && to >= addDays(from, MOST_DAYS);
  let twin: Kept | undefined;
  if (from && !backwards && !long) {
    for (let day = from; !twin && day <= (to || from); day = addDays(day, 1)) twin = holidayOn(others, day);
  }
  const ready = !!name.trim() && !!from && !!to && !backwards && !long && !twin;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!ready || busy) return;
    router[holiday.id ? 'put' : 'post'](
      holiday.id ? `${PATH}/${holiday.id}` : PATH,
      { name, from, to, yearly },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: onClose,
        onError: setErrors,
        onFinish: () => setBusy(false),
      },
    );
  };

  return (
    <Dialog title={holiday.id ? t('core.holidays.change') : t('core.holidays.new')} onClose={onClose}>
      <form noValidate onSubmit={submit} className="space-y-4">
        <TextField
          label={t('core.holidays.name')}
          autoFocus
          autoComplete="off"
          maxLength={maxNameLength}
          value={name}
          error={errors.name}
          onChange={(event) => set({ name: event.target.value })}
        />
        <div className={many ? 'grid items-start gap-3 sm:grid-cols-2' : ''}>
          <TextField
            label={many ? t('core.holidays.first_day') : t('core.holidays.day')}
            type="date"
            value={from}
            error={errors.from ?? (twin && t('core.holidays.taken_by', { name: twin.name }))}
            hint={from && !many ? dayAs(from, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }) : ''}
            onChange={(event) => set({ from: event.target.value })}
          />
          {many && (
            <TextField
              label={t('core.holidays.last_day')}
              type="date"
              min={from}
              value={to}
              error={
                errors.to ??
                (backwards ? t('core.holidays.last_before') : long ? t('core.holidays.too_long') : undefined)
              }
              onChange={(event) => set({ to: event.target.value })}
            />
          )}
        </div>
        <CheckboxField
          label={t('core.holidays.many')}
          hint={t('core.holidays.many_help')}
          checked={many}
          onChange={(event) => set({ many: event.target.checked, to: '' })}
        />
        <CheckboxField
          label={t('core.holidays.repeats')}
          hint={t('core.holidays.repeats_help')}
          checked={yearly}
          onChange={(event) => set({ yearly: event.target.checked })}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!ready || busy}>
            {holiday.id ? t('core.records.save') : t('core.holidays.create')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
