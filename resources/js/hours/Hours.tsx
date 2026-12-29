import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  BarButton,
  Button,
  IconButton,
  IconPlay,
  IconPlus,
  IconStop,
  IconTimer,
  IconX,
  t,
  type MenuChoice,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { FLOATING } from '../records/look';
import { inTurn } from '../records/queue';
import { EntryDialog } from './EntryDialog';
import { LongDialog } from './LongDialog';
import { ChooseDialog, PlaceDialog, type Place, type PlaceErrors } from './PlaceDialog';
import { LONG, clock } from './time';
import type { Clocked, Entry, GroupHoursOf, HoursOf, HourRights, Running, Subject } from './types';
import { ValueDialog } from './ValueDialog';

const TIMER = '/app/hours/timer';
const STAY = { preserveScroll: true, preserveState: true };

type Target = Pick<Subject, 'key' | 'id'> & { title?: string };
type Ask =
  | { what: 'entry'; entry?: Entry; subject?: Subject; day?: string }
  | { what: 'long'; next?: Target; error?: string }
  /** Where the time of a timer without a record goes, and what the record is while it runs. */
  | { what: 'place'; next?: Target; errors?: PlaceErrors }
  | { what: 'choose'; error?: string }
  | { what: 'value'; card?: HoursOf; group?: GroupHoursOf };

interface Hours {
  rights: HourRights;
  isOn: (target: Target) => boolean;
  start: (target: Target) => void;
  stop: () => void;
  /** Opens the dialog of an entry. Without a subject, the person looks for one. */
  log: (subject?: Subject, day?: string) => void;
  edit: (entry: Entry) => void;
  drop: (entry: Pick<Entry, 'id'>) => void;
  setValue: (of: { card?: HoursOf; group?: GroupHoursOf }) => void;
}

const Context = createContext<Hours | null>(null);

/** The timer and the dialogs of the hours, or null for whoever has nothing to spend hours on. */
export const useHours = () => useContext(Context);

interface Clock {
  /** When it began, by the clock of the browser. */
  began: number;
}

const ClockContext = createContext<Clock>({ began: 0 });
const passed = ({ began }: Clock) => Math.max(0, Math.floor((Date.now() - began) / 60_000));

/** How long the timer runs. */
export function RunningClock() {
  const timer = useContext(ClockContext);
  const [, tick] = useState(0);
  useEffect(() => {
    const id = setInterval(() => tick((count) => count + 1), 5_000);

    return () => clearInterval(id);
  }, []);

  return <span className="tabular-nums">{clock(passed(timer))}</span>;
}

export interface TimerParts {
  /** The timer while it runs, or the button that starts one. */
  timer: ReactNode;
  running: boolean;
  /** The message of the last change. */
  said: ReactNode;
}

/** The record of a page on which the person may start the timer. */
interface TimedPage {
  record?: { title?: string; status?: string };
  statuses?: { value: string; final?: boolean }[] | null;
  hours?: HoursOf | null;
  [key: string]: unknown;
}

/** Puts the hours around a page. The timer and the message of the last change go where the layout wants them. */
export function HoursProvider({ children }: { children: (parts: TimerParts) => ReactNode }) {
  const { component, props } = usePage<SharedProps & TimedPage>();
  const { hourRights: rights, timer, clocked } = props;
  const [ask, setAsk] = useState<Ask>();
  const [closed, setClosed] = useState<Clocked>();
  const running: Clock = useMemo(() => ({ began: Date.now() - (timer?.for ?? 0) * 1000 }), [timer]);
  // The button that somebody pressed goes away, so its place keeps the keyboard.
  const pressed = useRef(false);
  useEffect(() => {
    if (!pressed.current) return;
    pressed.current = false;
    if (document.activeElement !== document.body) return;
    const buttons = document.querySelectorAll<HTMLElement>('[data-timer] button');
    buttons[buttons.length - 1]?.focus();
  }, [!timer]);
  if (!rights) return children({ timer: null, running: false, said: null });

  const here = component === 'Record' ? props.hours : undefined;
  const finished = props.statuses?.find(({ value }) => value === props.record?.status)?.final;
  const at = here?.can && !finished ? { key: here.key, id: here.id, title: props.record?.title } : undefined;
  const loose = !!timer && !timer.key;
  const isOn = ({ key, id }: Target) => timer?.key === key && timer.id === id;
  const long = () => !!timer && passed(running) >= LONG;
  const send = (address: string, data: Record<string, string | number | Place>, next?: Target) =>
    inTurn((done) =>
      router.post(address, data, {
        ...STAY,
        onSuccess: () => setAsk(undefined),
        onError: (errors) =>
          loose
            ? setAsk({ what: 'place', next, errors })
            : errors.timer && setAsk({ what: 'long', next, error: errors.timer }),
        onFinish: done,
      }),
    );
  /** Without minutes, all the time was work. */
  const finish = (next?: Target, minutes?: number, place?: Place) => {
    const answer = { ...(minutes === undefined ? {} : { minutes }), ...(place && { place }) };
    if (next) send(TIMER, { key: next.key, id: next.id, ...answer }, next);
    else {
      pressed.current = true;
      send(`${TIMER}/stop`, answer);
    }
  };
  const start = (target?: Target) => {
    if (loose && target && passed(running) >= 1) return setAsk({ what: 'place', next: target });
    if (long() && target) return setAsk({ what: 'long', next: target });
    if (target) finish(target);
    else send(`${TIMER}/begin`, {});
  };
  const hours: Hours = {
    rights,
    isOn,
    start,
    stop: () => {
      if (loose && passed(running) >= 1) setAsk({ what: 'place' });
      else if (long()) setAsk({ what: 'long' });
      else finish();
    },
    log: (subject, day) => setAsk({ what: 'entry', subject, day }),
    edit: (entry) => setAsk({ what: 'entry', entry }),
    drop: ({ id }) => inTurn((done) => router.delete(`/app/hours/entries/${id}`, { ...STAY, onFinish: done })),
    setValue: (of) => setAsk({ what: 'value', ...of }),
  };
  const close = () => setAsk(undefined);
  const said = clocked && clocked !== closed && (
    <div role="status" className={`flex max-w-full flex-wrap items-center gap-2 ps-4 text-sm ${FLOATING}`}>
      <span className="min-w-0 flex-1 py-1 text-start break-words max-md:basis-full">{clocked.text}</span>
      {clocked.entry?.can && (
        <Button
          onClick={() => {
            setClosed(clocked);
            hours.edit(clocked.entry!);
          }}
        >
          {t(clocked.entry.note ? 'core.hours.edit' : 'core.hours.say_what')}
        </Button>
      )}
      {clocked.undo && (
        <Button
          onClick={() => {
            setClosed(clocked);
            inTurn((done) => router.post(clocked.undo!, {}, { ...STAY, onFinish: done }));
          }}
        >
          {t('core.hours.undo')}
        </Button>
      )}
      <IconButton label={t('core.board.close')} onClick={() => setClosed(clocked)}>
        <IconX />
      </IconButton>
    </div>
  );

  return (
    <Context.Provider value={hours}>
      <ClockContext.Provider value={running}>
        {children({
          timer: timer ? (
            <TimerBar timer={timer} onStop={hours.stop} onChoose={() => setAsk({ what: 'choose' })} />
          ) : (
            <StartButton
              name={at?.title}
              onStart={() => {
                pressed.current = true;
                start(at);
              }}
            />
          ),
          running: !!timer,
          said,
        })}
        {ask?.what === 'entry' && <EntryDialog {...ask} rights={rights} onDrop={hours.drop} onClose={close} />}
        {ask?.what === 'long' && timer && (
          <LongDialog
            timer={timer}
            minutes={passed(running)}
            error={ask.error}
            onSave={(minutes) => finish(ask.next, minutes)}
            onClose={close}
          />
        )}
        {ask?.what === 'place' && timer && (
          <PlaceDialog
            timer={timer}
            minutes={passed(running)}
            me={rights.me}
            next={ask.next?.title}
            errors={ask.errors}
            onSave={(minutes, place) => finish(ask.next, minutes, place)}
            onDrop={() => finish(ask.next, 0)}
            onClose={close}
          />
        )}
        {ask?.what === 'choose' && timer && (
          <ChooseDialog
            me={rights.me}
            error={ask.error}
            onChoose={({ key, id }) =>
              inTurn((done) =>
                router.post(
                  `${TIMER}/record`,
                  { key, id },
                  {
                    ...STAY,
                    onSuccess: close,
                    onError: ({ record: error }) => setAsk({ what: 'choose', error }),
                    onFinish: done,
                  },
                ),
              )
            }
            onClose={close}
          />
        )}
        {ask?.what === 'value' && <ValueDialog {...ask} onClose={close} />}
      </ClockContext.Provider>
    </Context.Provider>
  );
}

/** Starts the timer at once, on the record of the page if it has one. */
function StartButton({ name, onStart }: { name?: string; onStart: () => void }) {
  const label = name ? t('core.hours.timer_start_on', { name }) : t('core.hours.timer_start');

  return (
    <span data-timer className="inline-flex">
      <BarButton label={label} onClick={onStart}>
        <IconTimer className="size-[18px]" />
      </BarButton>
    </span>
  );
}

/** It exists only while the timer runs, on every page. */
function TimerBar({ timer, onStop, onChoose }: { timer: Running; onStop: () => void; onChoose: () => void }) {
  return (
    <span
      data-timer
      role="group"
      aria-label={t('core.hours.timer')}
      className="flex min-w-0 items-center gap-2 rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] ps-3 text-sm md:max-w-80"
    >
      <span className="font-medium">
        <RunningClock />
      </span>
      {timer.title ? (
        <Link href={timer.path} className="min-w-0 flex-1 truncate py-2 underline-offset-4 hover:underline">
          <bdi>{timer.title}</bdi>
        </Link>
      ) : !timer.key ? (
        <button
          type="button"
          onClick={onChoose}
          className="min-w-0 flex-1 truncate py-2 text-start underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
        >
          {t('core.hours.what')}
        </button>
      ) : (
        <span className="min-w-0 flex-1 truncate py-2">{t('core.hours.unseen')}</span>
      )}
      <IconButton label={t('core.hours.stop')} onClick={onStop}>
        <IconStop />
      </IconButton>
    </span>
  );
}

/** The main button of the pages of the hours. */
export function LogButton() {
  const hours = useHours();

  return (
    hours && (
      <Button variant="primary" onClick={() => hours.log()}>
        {t('core.hours.log')}
      </Button>
    )
  );
}

/** What a person does with the hours of a record, in its menus. */
export function hourChoices(hours: Hours | null, subject: Subject, finished?: boolean): MenuChoice[] {
  if (!hours) return [];
  const on = hours.isOn(subject);

  return [
    ...(finished && !on
      ? []
      : [
          {
            id: 'timer',
            label: on ? t('core.hours.timer_stop') : t('core.hours.timer_start'),
            icon: on ? <IconStop /> : <IconPlay />,
            onSelect: () => (on ? hours.stop() : hours.start(subject)),
          },
        ]),
    { id: 'log', label: t('core.hours.log'), icon: <IconPlus />, onSelect: () => hours.log(subject) },
  ];
}
