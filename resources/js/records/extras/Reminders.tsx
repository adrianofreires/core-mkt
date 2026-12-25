import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, IconAlarm, IconButton, IconX, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { inTurn } from '../queue';
import { Box } from './Box';
import { ReminderDialog, type Subject } from './ReminderDialog';
import { reminderLine, type Reminder } from './reminders';

/** The reminders of a record that the person wrote or receives. */
export function Reminders({ about, list }: { about: Subject; list: Reminder[] }) {
  const [open, setOpen] = useState(false);

  return (
    <Box title={t('core.reminders.title')} icon={<IconAlarm />}>
      {list.length === 0 ? (
        <p className={`text-xs ${MUTED}`}>{t('core.reminders.private')}</p>
      ) : (
        <ul className="space-y-1.5 text-sm">
          {list.map((one) => (
            <li key={one.id} className="flex items-start gap-1">
              <span className="min-w-0 flex-1 py-1">
                <bdi className="block break-words">{one.text}</bdi>
                <span className={`block text-xs tabular-nums ${MUTED}`}>{reminderLine(one, about.texts)}</span>
              </span>
              <DeleteReminder reminder={one} />
            </li>
          ))}
        </ul>
      )}
      <Button onClick={() => setOpen(true)}>{t('core.reminders.new')}</Button>
      {open && <ReminderDialog about={about} onClose={() => setOpen(false)} />}
    </Box>
  );
}

export function DeleteReminder({ reminder }: { reminder: Reminder }) {
  return (
    <IconButton
      label={t('core.reminders.delete', { text: reminder.text })}
      onClick={() =>
        inTurn((done) =>
          router.delete(`/app/reminders/${reminder.id}`, {
            preserveScroll: true,
            preserveState: true,
            onFinish: done,
          }),
        )
      }
    >
      <IconX />
    </IconButton>
  );
}
