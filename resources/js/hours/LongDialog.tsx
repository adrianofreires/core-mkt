import { useState } from 'react';
import { usePage } from '@inertiajs/react';
import { Button, Dialog, TextField, currentLocale, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { clock, isTooLong, readTime } from './time';
import type { Running } from './types';

interface LongDialogProps {
  timer: Running;
  /** How long it runs. */
  minutes: number;
  /** Why the server did not save the time. */
  error?: string;
  /** With 0, the time goes away. */
  onSave: (minutes: number) => void;
  onClose: () => void;
}

/** After too many hours, how much of them was work is a question. */
export function LongDialog({ timer, minutes: all, error, onSave, onClose }: LongDialogProps) {
  const { user } = usePage<SharedProps>().props;
  const [text, setText] = useState('');
  const minutes = readTime(text);
  const over = minutes > all;
  const since = new Intl.DateTimeFormat(currentLocale(), {
    weekday: 'long',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: user.timeZone,
  }).format(new Date(timer.since));

  return (
    <Dialog title={t('core.hours.long_title')} onClose={onClose}>
      <p className="text-sm break-words">
        {t('core.hours.long_help', { time: clock(all), name: timer.title || t('core.hours.unseen'), since })}
      </p>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (minutes > 0 && !over) onSave(minutes);
        }}
      >
        <TextField
          autoFocus
          autoComplete="off"
          label={t('core.hours.work_time')}
          placeholder={clock(90)}
          value={text}
          error={over ? t('core.hours.long_over', { time: clock(all) }) : text ? undefined : error}
          hint={minutes ? t('core.hours.long_saves', { time: clock(minutes) }) : t('core.hours.time_help')}
          onChange={(event) => setText(event.target.value)}
        />
        <div className="flex flex-col gap-2">
          <Button type="submit" variant="primary" disabled={!minutes || over}>
            {t('core.hours.long_save')}
          </Button>
          {!isTooLong(all) && (
            <Button onClick={() => onSave(all)}>{t('core.hours.long_all', { time: clock(all) })}</Button>
          )}
          <Button variant="ghost" className="text-[var(--status-danger)]" onClick={() => onSave(0)}>
            {t('core.hours.long_drop')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.hours.long_keep')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
