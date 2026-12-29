import { useState } from 'react';
import { usePage } from '@inertiajs/react';
import { Button, Dialog, TextField, currentLocale, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { Chosen, MAX_NOTE, Search } from './EntryDialog';
import { LONG, clock, readTime } from './time';
import type { Running, Subject } from './types';

/** Where the time of a timer goes, and what the person did. */
export type Place = { key: string; id: string; note: string };

export type PlaceErrors = Partial<Record<'record' | 'note' | 'timer', string>>;

interface PlaceDialogProps {
  timer: Running;
  /** How long it runs. */
  minutes: number;
  /** The membership of the person. */
  me: string;
  /** The name of what the timer goes to afterwards. */
  next?: string;
  errors?: PlaceErrors;
  onSave: (minutes: number, place: Place) => void;
  onDrop: () => void;
  onClose: () => void;
}

/** A timer that began without a record stops: where its time goes. */
export function PlaceDialog({ timer, minutes: all, me, next, errors = {}, onSave, onDrop, onClose }: PlaceDialogProps) {
  const { user } = usePage<SharedProps>().props;
  const long = all >= LONG;
  const [record, setRecord] = useState<Subject>();
  // After too many hours, the person writes how much was work.
  const [text, setText] = useState(long ? '' : clock(Math.max(1, all)));
  const [note, setNote] = useState('');
  const [tried, setTried] = useState(false);
  const minutes = readTime(text);
  const over = minutes > Math.max(1, all);
  const since = new Intl.DateTimeFormat(currentLocale(), {
    weekday: 'long',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: user.timeZone,
  }).format(new Date(timer.since));

  return (
    <Dialog title={t('core.hours.place_title')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4 text-start text-sm"
        onSubmit={(event) => {
          event.preventDefault();
          setTried(true);
          if (record && minutes && !over) onSave(minutes, { key: record.key, id: record.id, note });
        }}
      >
        {next && <p className="break-words">{t('core.hours.place_first', { name: next })}</p>}
        {long && <p className="break-words">{t('core.hours.place_long', { since, time: clock(all) })}</p>}
        {record ? (
          <Chosen record={record} error={errors.record} onSwap={() => setRecord(undefined)} />
        ) : (
          <Search person={me} error={tried ? t('core.hours.record_missing') : errors.record} onChoose={setRecord} />
        )}
        <div className="grid grid-cols-[7rem_minmax(0,1fr)] items-start gap-3">
          <TextField
            label={t('core.hours.time')}
            autoComplete="off"
            placeholder={clock(90)}
            value={text}
            error={
              over
                ? t('core.hours.long_over', { time: clock(all) })
                : tried && !minutes
                  ? t('core.hours.time_missing')
                  : errors.timer
            }
            onChange={(event) => setText(event.target.value)}
          />
          <TextField
            label={t('core.hours.note')}
            autoComplete="off"
            maxLength={MAX_NOTE}
            value={note}
            error={errors.note}
            onChange={(event) => setNote(event.target.value)}
          />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" variant="primary">
            {t('core.hours.log_short')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.hours.place_keep')}
          </Button>
          <Button variant="ghost" className="ms-auto text-[var(--status-danger)]" onClick={onDrop}>
            {t('core.hours.place_drop')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface ChooseDialogProps {
  me: string;
  error?: string;
  onChoose: (one: Subject) => void;
  onClose: () => void;
}

/** Says what the timer is about while it runs. */
export function ChooseDialog({ me, error, onChoose, onClose }: ChooseDialogProps) {
  return (
    <Dialog title={t('core.hours.choose_title')} onClose={onClose}>
      <div className="space-y-4 text-start">
        <Search person={me} error={error} onChoose={onChoose} />
        <div className="flex justify-end">
          <Button variant="ghost" onClick={onClose}>
            {t('core.hours.choose_later')}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
