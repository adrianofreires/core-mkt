import { useEffect, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, SelectField, TextField, formatMoney, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { inTurn } from '../records/queue';
import { clock, isTooLong, readTime, todayIn } from './time';
import type { Entry, HourRights, Rate, Subject } from './types';

const ENTRIES = '/app/hours/entries';
export const MAX_NOTE = 200;

interface EntryDialogProps {
  entry?: Entry;
  /** The record of a new entry, when the person began from its page. */
  subject?: Subject;
  day?: string;
  rights: HourRights;
  onDrop: (entry: Entry) => void;
  onClose: () => void;
}

/** What the server says of a record: hours.Offer. */
interface Offer {
  people: { id: string; name: string }[];
  charged: boolean;
  rate?: Rate;
}

type Errors = Partial<Record<'record' | 'day' | 'minutes' | 'note' | 'form' | 'long_day', string>>;

const ask = async <T,>(address: string, query: Record<string, string>, signal: AbortSignal): Promise<T> => {
  const response = await fetch(`${address}?${new URLSearchParams(query)}`, {
    headers: { Accept: 'application/json' },
    signal,
  });
  if (!response.ok) throw new Error(`The hours answered ${response.status}`);

  return (await response.json()) as T;
};

/** Logs time that someone worked, or changes it. */
export function EntryDialog({ entry, subject, day, rights, onDrop, onClose }: EntryDialogProps) {
  const { agency } = usePage<SharedProps>().props;
  const today = todayIn(agency.timeZone);
  const [record, setRecord] = useState<Subject | undefined>(
    subject ??
      (entry && { key: entry.key, id: entry.record, title: entry.title, place: entry.place, whole: entry.whole }),
  );
  const [now, setNow] = useState({
    person: entry?.member ?? rights.me,
    day: entry?.day ?? day ?? today,
    text: entry ? clock(entry.minutes) : '',
    note: entry?.note ?? '',
    billable: entry?.billable ?? true,
  });
  const set = (part: Partial<typeof now>) => {
    setNow({ ...now, ...part });
    setErrors({});
  };
  const [errors, setErrors] = useState<Errors>({});
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const time = useRef<HTMLDivElement>(null);

  const same = !!entry && record?.key === entry.key && record.id === entry.record;
  const offer = useOffer(record, now.person, same || (!record && !rights.manage));
  const charged = same ? entry.charged : !!record && !!offer?.charged;
  const minutes = readTime(now.text);
  const wrong: Errors = {
    record: record ? undefined : t('core.hours.record_missing'),
    day: !now.day ? t('core.hours.day_missing') : now.day > today ? t('core.hours.day_ahead') : undefined,
    minutes: !minutes ? t('core.hours.time_missing') : isTooLong(minutes) ? t('core.hours.time_long') : undefined,
  };
  const shown = (name: keyof Errors) => errors[name] ?? (tried ? wrong[name] : undefined);
  const people = offer?.people ?? [];

  const save = (sure = false) => {
    setTried(true);
    if (busy || !record || wrong.day || wrong.minutes) return;
    const data = {
      key: record.key,
      id: record.id,
      person: now.person,
      day: now.day,
      minutes,
      note: now.note,
      billable: now.billable,
      sure,
    };
    setBusy(true);
    inTurn((done) =>
      router[entry ? 'put' : 'post'](entry ? `${ENTRIES}/${entry.id}` : ENTRIES, data, {
        preserveScroll: true,
        preserveState: true,
        onSuccess: onClose,
        onError: setErrors,
        onFinish: () => {
          setBusy(false);
          done();
        },
      }),
    );
  };

  return (
    <Dialog title={entry ? t('core.hours.change') : t('core.hours.log')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!errors.long_day) save();
        }}
      >
        {record ? (
          <Chosen
            record={record}
            error={errors.record}
            onSwap={!subject && record.title ? () => setRecord(undefined) : undefined}
          />
        ) : (
          <Search
            person={now.person}
            error={shown('record')}
            onChoose={(chosen) => {
              setRecord(chosen);
              setErrors({});
            }}
          />
        )}
        {!entry && people.length > 1 && (
          <SelectField
            label={t('core.hours.person')}
            value={now.person}
            onChange={(event) => set({ person: event.target.value })}
          >
            {people.map(({ id, name }) => (
              <option key={id} value={id}>
                {id === rights.me ? t('core.hours.person_you', { name }) : name}
              </option>
            ))}
          </SelectField>
        )}
        <div className="grid grid-cols-2 items-start gap-3">
          <div ref={time}>
            <TextField
              label={t('core.hours.time')}
              autoFocus={!!record}
              autoComplete="off"
              placeholder={clock(90)}
              value={now.text}
              error={shown('minutes')}
              hint={minutes ? `= ${clock(minutes)}` : t('core.hours.time_help')}
              onChange={(event) => set({ text: event.target.value })}
            />
          </div>
          <TextField
            label={t('core.hours.day')}
            type="date"
            max={today}
            value={now.day}
            error={shown('day')}
            onChange={(event) => set({ day: event.target.value })}
          />
        </div>
        <TextField
          label={t('core.hours.note')}
          maxLength={MAX_NOTE}
          autoComplete="off"
          value={now.note}
          error={errors.note}
          onChange={(event) => set({ note: event.target.value })}
        />
        {charged && now.billable && offer?.rate && (
          <Worth
            rate={offer.rate}
            minutes={minutes}
            part={!!record?.whole}
            name={people.find(({ id }) => id === now.person)?.name ?? ''}
          />
        )}
        {charged && (
          <CheckboxField
            label={t('core.hours.billable')}
            hint={t('core.hours.billable_help')}
            checked={now.billable}
            onChange={(event) => set({ billable: event.target.checked })}
          />
        )}
        {entry && entry.member !== rights.me && (
          <p className={`text-xs ${MUTED}`}>{t('core.hours.of_other', { person: entry.name })}</p>
        )}
        {errors.form && (
          <p role="alert" className="text-sm text-[var(--status-danger)]">
            {errors.form}
          </p>
        )}
        {errors.long_day ? (
          <div role="alert" className="space-y-3 rounded-md bg-[var(--status-warning-soft)] p-3 text-start text-sm">
            <p className="font-medium break-words">{errors.long_day}</p>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="primary"
                autoFocus
                onClick={() => {
                  setErrors({});
                  const input = time.current?.querySelector('input');
                  input?.focus();
                  input?.select();
                }}
              >
                {t('core.hours.long_day_fix')}
              </Button>
              <Button disabled={busy} onClick={() => save(true)}>
                {t('core.hours.long_day_save')}
              </Button>
            </div>
          </div>
        ) : (
          <div className="flex flex-wrap gap-2">
            <Button type="submit" variant="primary" disabled={busy}>
              {entry ? t('core.records.save') : t('core.hours.log_short')}
            </Button>
            <Button variant="ghost" onClick={onClose}>
              {t('core.form.cancel')}
            </Button>
            {entry && (
              <Button
                variant="ghost"
                className="ms-auto text-[var(--status-danger)]"
                onClick={() => {
                  onClose();
                  onDrop(entry);
                }}
              >
                {t('core.hours.delete')}
              </Button>
            )}
          </div>
        )}
      </form>
    </Dialog>
  );
}

/** What the time goes to. */
export function Chosen({ record, error, onSwap }: { record: Subject; error?: string; onSwap?: () => void }) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-start gap-2 rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-start text-sm">
        <span className="min-w-0 flex-1">
          <bdi className="block font-medium break-words">{record.title || t('core.hours.unseen')}</bdi>
          <About of={record} />
        </span>
        {onSwap && (
          <button
            type="button"
            className="min-h-8 shrink-0 text-xs underline underline-offset-4 max-md:min-h-11"
            onClick={onSwap}
          >
            {t('core.hours.swap')}
          </button>
        )}
      </div>
      {error && (
        <p role="alert" className="text-start text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </div>
  );
}

/** Asks who may log time on a record, and what an hour of it is worth. */
function useOffer(record: Subject | undefined, person: string, off: boolean): Offer | undefined {
  const [offer, setOffer] = useState<Offer>();
  const { key = '', id = '' } = record ?? {};
  useEffect(() => {
    if (off) return setOffer(undefined);
    const stop = new AbortController();
    ask<Offer>('/app/hours/offer', { key, id, person }, stop.signal)
      .then(setOffer)
      // Without it, the person still logs their own time.
      .catch(() => !stop.signal.aborted && setOffer(undefined));

    return () => stop.abort();
  }, [key, id, person, off]);

  return offer;
}

function About({ of: { place, whole } }: { of: Subject }) {
  const about = whole ? t('core.hours.part_of', { name: whole }) : place;

  return about ? <bdi className={`block text-xs break-words ${MUTED}`}>{about}</bdi> : null;
}

/** What the time is worth, for whoever sees values. */
function Worth({ rate, minutes, part, name }: { rate: Rate; minutes: number; part: boolean; name: string }) {
  const { currency } = usePage<SharedProps>().props.agency;

  return (
    <p role="status" className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm break-words tabular-nums">
      {rate.minor === 0 ? (
        t('core.hours.rate_missing')
      ) : (
        <>
          {minutes > 0 && (
            <span className="font-medium">{`${formatMoney(Math.round((minutes * rate.minor) / 60), currency)} · `}</span>
          )}
          {rateText(rate.from, formatMoney(rate.minor, currency), part, name)}
        </>
      )}
    </p>
  );
}

/** An hour, and whose value it is. */
export function rateText(from: Rate['from'] | undefined, rate: string, part: boolean, person = ''): string {
  if (from === 'record') return t(part ? 'core.hours.rate_whole' : 'core.hours.rate_record', { rate });
  if (from === 'group') return t('core.hours.rate_group', { rate });

  return person ? t('core.hours.rate_person', { rate, person }) : t('core.hours.rate_plain', { rate });
}

/** The answer of the search: hours.Found. */
interface Found {
  key: string;
  id: string;
  title: string;
  place: string;
  wholeTitle?: string;
}

interface SearchProps {
  person: string;
  error?: string;
  onChoose: (one: Subject) => void;
}

/** Looks for what the time goes to. What the person worked on last comes first. */
export function Search({ person, error, onChoose }: SearchProps) {
  const [text, setText] = useState('');
  const [found, setFound] = useState<Found[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const stop = new AbortController();
    const wait = setTimeout(
      () =>
        ask<{ records: Found[] }>('/app/hours/records', { search: text.trim(), person }, stop.signal)
          .then(({ records }) => {
            setFound(records);
            setFailed(false);
          })
          .catch(() => !stop.signal.aborted && setFailed(true)),
      text ? 250 : 0,
    );

    return () => {
      clearTimeout(wait);
      stop.abort();
    };
  }, [text, person]);

  return (
    <div className="space-y-1.5">
      <TextField
        label={t('core.hours.record')}
        type="search"
        autoFocus
        autoComplete="off"
        maxLength={100}
        placeholder={t('core.hours.record_help')}
        value={text}
        error={failed ? t('core.hours.search_failed') : error}
        onChange={(event) => setText(event.target.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Enter') return;
          event.preventDefault();
          if (found?.length === 1) onChoose(subjectOf(found[0]));
        }}
      />
      <div className="max-h-44 min-h-12 overflow-y-auto rounded-md border border-[var(--border-subtle)] p-1">
        {found?.map((one) => (
          <button
            key={one.id}
            type="button"
            onClick={() => onChoose(subjectOf(one))}
            className="block min-h-11 w-full rounded px-2 py-1 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
          >
            <bdi className="block break-words">{one.title}</bdi>
            <About of={subjectOf(one)} />
          </button>
        ))}
        {found?.length === 0 && <p className={`p-3 text-sm ${MUTED}`}>{t('core.hours.record_none')}</p>}
      </div>
    </div>
  );
}

const subjectOf = ({ key, id, title, place, wholeTitle: whole }: Found): Subject => ({ key, id, title, place, whole });
