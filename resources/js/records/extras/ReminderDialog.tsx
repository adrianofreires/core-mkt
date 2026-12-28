import { useEffect, useState, type FormEvent } from 'react';
import { useForm, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, SelectField, TextField, formatDate, t } from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { MUTED } from '../look';
import { addDays, todayIn, weekdayOf } from '../repeat';
import { beforeText, shortDate } from './reminders';

export interface Subject {
  /** The kind of the record, as the server knows it, and its ID. */
  key: string;
  id: string;
  texts: string;
  /** The date that a reminder may follow, or empty. */
  due: string;
}

const BEFORE = [0, 1, 3, 7, 15, 30];
const OTHER = 'other';

interface Colleague {
  id: string;
  name: string;
}

/** Creates a reminder, about a record or about nothing. */
export function ReminderDialog({ about, onClose }: { about?: Subject; onClose: () => void }) {
  const { agency, mailsOff } = usePage<SharedProps>().props;
  const [people, setPeople] = useState<Colleague[]>([]);
  const [failed, setFailed] = useState(false);
  const [when, setWhen] = useState('tomorrow');
  const form = useForm({ text: '', day: '', clock: '09:00', to: '', by_mail: false });

  useEffect(() => {
    if (!about) return;
    let gone = false;
    const find = async () => {
      const address = `/app/reminders/people?${new URLSearchParams({ key: about.key, id: about.id })}`;
      const response = await fetch(address, { headers: { Accept: 'application/json' } });
      if (!response.ok) throw new Error(`The people of a reminder answered ${response.status}`);
      const found = (await response.json()) as { people: Colleague[] };
      if (!gone) setPeople(found.people);
    };
    find().catch(() => !gone && setFailed(true));

    return () => {
      gone = true;
    };
  }, [about?.key, about?.id]);

  const mailOff = mailsOff.includes(form.data.to ? 'reminder_from' : 'reminder');
  const today = todayIn(agency.timeZone);
  const tomorrow = addDays(today, 1);
  const monday = addDays(today, 7 - weekdayOf(today));
  const choices: { id: string; label: string; day: string; before?: number }[] = [
    { id: 'tomorrow', label: t('core.reminders.tomorrow', { date: shortDate(tomorrow) }), day: tomorrow },
    { id: 'monday', label: t('core.reminders.monday', { date: shortDate(monday) }), day: monday },
    ...(about?.due
      ? BEFORE.map((before) => ({ before, day: addDays(about.due, -before) }))
          .filter(({ day }) => day > today)
          .map(({ before, day }) => ({ id: `before-${before}`, label: beforeText(about.texts, before), day, before }))
      : []),
  ];
  const chosen = choices.find((one) => one.id === when);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (form.processing) return;
    form.transform((data) => ({
      ...data,
      key: about?.key ?? '',
      id: about?.id ?? '',
      day: chosen ? chosen.day : data.day,
      before: chosen?.before ?? null,
    }));
    form.post('/app/reminders', { preserveScroll: true, preserveState: true, onSuccess: onClose });
  };

  return (
    <Dialog title={t('core.reminders.new')} onClose={onClose}>
      <form noValidate onSubmit={submit} className="space-y-4">
        <TextField
          label={t('core.reminders.text')}
          autoFocus
          maxLength={200}
          value={form.data.text}
          error={form.errors.text}
          onChange={(event) => form.setData('text', event.target.value)}
        />
        <div className="grid grid-cols-[minmax(0,1fr)_7rem] gap-3">
          <SelectField label={t('core.reminders.when')} value={when} onChange={(event) => setWhen(event.target.value)}>
            {choices.map((one) => (
              <option key={one.id} value={one.id}>
                {one.label}
              </option>
            ))}
            <option value={OTHER}>{t('core.reminders.other')}</option>
          </SelectField>
          <TextField
            label={t('core.reminders.clock')}
            type="time"
            value={form.data.clock}
            error={form.errors.clock}
            onChange={(event) => form.setData('clock', event.target.value)}
          />
        </div>
        {!chosen && (
          <TextField
            label={t('core.reminders.day')}
            type="date"
            min={today}
            value={form.data.day}
            error={form.errors.day}
            onChange={(event) => form.setData('day', event.target.value)}
          />
        )}
        {chosen && form.errors.day && <p className="text-xs text-[var(--status-danger)]">{form.errors.day}</p>}
        {chosen?.before !== undefined && (
          <p className={`-mt-2 text-xs ${MUTED}`}>{t('core.reminders.follows', { date: formatDate(chosen.day) })}</p>
        )}
        {people.length > 0 && (
          <SelectField
            label={t('core.reminders.to')}
            value={form.data.to}
            error={form.errors.to}
            onChange={(event) => form.setData('to', event.target.value)}
          >
            <option value="">{t('core.reminders.me')}</option>
            {people.map((one) => (
              <option key={one.id} value={one.id}>
                {one.name}
              </option>
            ))}
          </SelectField>
        )}
        {failed && <p className={`text-xs ${MUTED}`}>{t('core.reminders.people_failed')}</p>}
        <CheckboxField
          label={t('core.reminders.by_mail')}
          hint={mailOff ? t('core.notices.mail_off') : undefined}
          disabled={mailOff}
          checked={!mailOff && form.data.by_mail}
          onChange={(event) => form.setData('by_mail', event.target.checked)}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.repeat.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={form.processing}>
            {t('core.reminders.new')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
