import { useState } from 'react';
import { Link, usePage } from '@inertiajs/react';
import { Button, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { NoticesLayout } from '../notices/NoticesLayout';
import { ReminderDialog } from '../records/extras/ReminderDialog';
import { DeleteReminder } from '../records/extras/Reminders';
import { reminderLine, type Reminder } from '../records/extras/reminders';
import { CARD, MUTED } from '../records/look';
import { addDays, todayIn } from '../records/repeat';

export default function RemindersPage({ reminders }: { reminders: Reminder[] }) {
  const { agency, status } = usePage<SharedProps>().props;
  const [open, setOpen] = useState(false);
  const today = todayIn(agency.timeZone);
  const week = addDays(today, 7);
  const groups = [
    { name: t('core.reminders.today'), rows: reminders.filter((one) => one.day <= today) },
    { name: t('core.reminders.week'), rows: reminders.filter((one) => one.day > today && one.day <= week) },
    { name: t('core.reminders.after'), rows: reminders.filter((one) => one.day > week) },
  ];

  return (
    <NoticesLayout tab="reminders" status={status}>
      <div className="flex flex-wrap items-center justify-between gap-3 text-start">
        <p className={`max-w-[50ch] text-sm ${MUTED}`}>{t('core.reminders.help')}</p>
        <Button onClick={() => setOpen(true)}>{t('core.reminders.new')}</Button>
      </div>
      {reminders.length === 0 && (
        <div className={`${CARD} px-6 py-12 text-sm`}>
          <p className="text-center font-medium">{t('core.reminders.none')}</p>
          <p className={`mt-1 text-center ${MUTED}`}>{t('core.reminders.none_help')}</p>
        </div>
      )}
      {groups
        .filter(({ rows }) => rows.length > 0)
        .map(({ name, rows }) => (
          <section key={name} aria-label={name} className="space-y-2 text-start">
            <h2 className={`text-xs font-medium ${MUTED}`}>{name}</h2>
            <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
              {rows.map((one) => (
                <li key={one.id} className="flex items-start gap-3 px-5 py-3 text-sm">
                  <div className="min-w-0 flex-1">
                    <bdi className="block font-medium break-words">{one.text}</bdi>
                    {one.path && (
                      <p className="mt-0.5 break-words">
                        <Link href={one.path} className="underline underline-offset-4">
                          {one.title}
                        </Link>
                        {one.place && <span className={MUTED}>, {one.place}</span>}
                      </p>
                    )}
                    <p className={`mt-0.5 text-xs tabular-nums ${MUTED}`}>{reminderLine(one)}</p>
                  </div>
                  <DeleteReminder reminder={one} />
                </li>
              ))}
            </ul>
          </section>
        ))}
      {open && <ReminderDialog onClose={() => setOpen(false)} />}
    </NoticesLayout>
  );
}
