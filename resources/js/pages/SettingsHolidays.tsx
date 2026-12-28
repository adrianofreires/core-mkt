import { useState, type FormEvent } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, IconButton, IconPencil, IconTrash, TextField, t } from '../../../web/ui-kit';
import { ConfirmDialog } from '../components/ConfirmDialog';
import type { SharedProps } from '../layouts/AgencyLayout';
import { addDays, dayAs } from '../records/boards/days';
import { CARD, MUTED } from '../records/look';
import { todayIn } from '../records/repeat';
import { holidayOn, nextOf, spanOf, weekdayOf, type Holiday } from '../records/workdays';
import { SettingsLayout } from '../settings/SectionLayout';

const PATH = '/app/settings/holidays';
// As long as the server takes: workdays.maxDays.
const MOST_DAYS = 60;

interface Kept extends Holiday {
  id: string;
  /** The module that brought it, or empty. */
  source: string;
}

interface SettingsHolidaysProps {
  holidays: Kept[];
  /** The days of the week with work, from 0 on Monday. */
  week: number[];
  maxNameLength: number;
}

const weekday = (date: string) => dayAs(date, { weekday: 'short' }).replace('.', '');

export default function SettingsHolidays({ holidays, week, maxNameLength }: SettingsHolidaysProps) {
  const { agency } = usePage<SharedProps>().props;
  const today = todayIn(agency.timeZone);
  // Null while there is nothing to edit, and without an ID for a new one.
  const [editing, setEditing] = useState<Partial<Kept> | null>(null);
  const [removing, setRemoving] = useState<Kept | null>(null);
  const [past, setPast] = useState(false);
  const all = holidays.map((one) => nextOf(one, today)).toSorted((a, b) => a.from.localeCompare(b.from));
  const coming = all.filter((one) => one.to >= today);
  const gone = all.filter((one) => one.to < today).toReversed();
  const years = [...new Set(coming.map((one) => one.from.slice(0, 4)))];

  const rows = (list: Kept[]) => (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {list.map((one) => {
        const { id, name, from, to, yearly } = one;
        const about = [
          yearly && t('core.holidays.yearly'),
          from === to && !week.includes(weekdayOf(from)) && t('core.holidays.no_work'),
        ].filter(Boolean);

        return (
          <li key={id} className="flex min-h-14 items-center gap-3 py-2 ps-4 pe-2 text-start text-sm">
            <span className="w-28 shrink-0 tabular-nums max-md:w-20">
              <span className="block">{spanOf(one)}</span>
              <span className={`block text-xs ${MUTED}`}>
                {from === to ? weekday(from) : t('core.filters.range', { from: weekday(from), to: weekday(to) })}
              </span>
            </span>
            <span className="min-w-0 flex-1">
              <bdi className="block font-medium break-words">{name}</bdi>
              {about.length > 0 && <span className={`block text-xs ${MUTED}`}>{about.join(' · ')}</span>}
            </span>
            <span className="flex shrink-0">
              <IconButton
                label={t('core.holidays.change_named', { name })}
                // With the dates that somebody typed, and not the next ones.
                onClick={() => setEditing(holidays.find((other) => other.id === id) ?? null)}
              >
                <IconPencil />
              </IconButton>
              <IconButton label={t('core.holidays.delete_named', { name })} onClick={() => setRemoving(one)}>
                <IconTrash />
              </IconButton>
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
      {gone.length > 0 && (
        <section className="space-y-2 text-start">
          <Button variant="ghost" aria-expanded={past} onClick={() => setPast(!past)}>
            {past ? t('core.holidays.hide_past') : t('core.holidays.past', { count: gone.length })}
          </Button>
          {past && rows(gone)}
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
      {removing && (
        <ConfirmDialog
          title={t('core.holidays.delete_question', { name: removing.name })}
          confirmLabel={t('core.holidays.delete')}
          onConfirm={() => router.delete(`${PATH}/${removing.id}`, { preserveScroll: true })}
          onClose={() => setRemoving(null)}
        >
          <p className="text-sm">
            {t('core.holidays.delete_help', {
              days: removing.from === removing.to ? 1 : 2,
              yearly: removing.yearly ? 'yes' : 'no',
            })}
          </p>
        </ConfirmDialog>
      )}
    </SettingsLayout>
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
