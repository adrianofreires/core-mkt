import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, IconButton, IconPlay, IconStop, IconX, IconPlus, t, type MenuChoice } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { FLOATING } from '../records/look';
import { inTurn } from '../records/queue';
import { EntryDialog } from './EntryDialog';
import { LongDialog } from './LongDialog';
import { LONG, clock } from './time';
import type { Clocked, Entry, GroupHoursOf, HoursOf, HourRights, Running, Subject } from './types';
import { ValueDialog } from './ValueDialog';

const TIMER = '/app/hours/timer';
const STAY = { preserveScroll: true, preserveState: true };

type Target = Pick<Subject, 'key' | 'id'>;
type Ask =
  | { what: 'entry'; entry?: Entry; subject?: Subject; day?: string }
  | { what: 'long'; next?: Target; error?: string }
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

/** Puts the hours around a page. The timer and the message of the last change go where the layout wants them. */
export function HoursProvider({ children }: { children: (timer: ReactNode, said: ReactNode) => ReactNode }) {
  const { hourRights: rights, timer, clocked } = usePage<SharedProps>().props;
  const [ask, setAsk] = useState<Ask>();
  const [closed, setClosed] = useState<Clocked>();
  const running: Clock = useMemo(() => ({ began: Date.now() - (timer?.for ?? 0) * 1000 }), [timer]);
  if (!rights) return children(null, null);

  const isOn = ({ key, id }: Target) => timer?.key === key && timer.id === id;
  const long = () => !!timer && passed(running) >= LONG;
  const send = (address: string, data: Record<string, string | number>, next?: Target) =>
    inTurn((done) =>
      router.post(address, data, {
        ...STAY,
        onSuccess: () => setAsk(undefined),
        onError: ({ timer: error }) => error && setAsk({ what: 'long', next, error }),
        onFinish: done,
      }),
    );
  /** Without minutes, all the time was work. */
  const finish = (next?: Target, minutes?: number) => {
    const answer: Record<string, number> = minutes === undefined ? {} : { minutes };
    if (next) send(TIMER, { ...next, ...answer }, next);
    else send(`${TIMER}/stop`, answer);
  };
  const hours: Hours = {
    rights,
    isOn,
    start: ({ key, id }) => (long() ? setAsk({ what: 'long', next: { key, id } }) : finish({ key, id })),
    stop: () => (long() ? setAsk({ what: 'long' }) : finish()),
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
          {t('core.hours.say_what')}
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
        {children(timer && <TimerBar timer={timer} onStop={hours.stop} />, said)}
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
        {ask?.what === 'value' && <ValueDialog {...ask} onClose={close} />}
      </ClockContext.Provider>
    </Context.Provider>
  );
}

/** It exists only while the timer runs, on every page. */
function TimerBar({ timer, onStop }: { timer: Running; onStop: () => void }) {
  return (
    <span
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
