import { useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconButton,
  IconX,
  SelectField,
  currentLocale,
  formatDate,
  t,
} from '../../../web/ui-kit';
import { LINK, MUTED } from '../records/look';
import { inTurn } from '../records/queue';
import { Refused, placeOf, send, turnOff, turnOn, useHere, useSide, type Browsers, type Device } from './push';

const SAID = 'flex flex-wrap items-center gap-2 rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm';
const Steps = ({ children }: { children: string[] }) => (
  <ol className="list-decimal space-y-1.5 ps-5 text-sm">
    {children.map((one) => (
      <li key={one}>{one}</li>
    ))}
  </ol>
);

const problem = (error: unknown) => {
  if (error instanceof Refused) return error.message;
  console.error(error);

  return t('core.push.failed');
};

/** Turning them on takes a moment, and the person may refuse. The button of the page and that of the bell do the same. */
function useTurning(onDone: () => void) {
  const side = useSide();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState('');
  const turn = async () => {
    setBusy(true);
    setFailed('');
    try {
      if (await turnOn(side)) onDone();
      else setFailed(placeOf() === 'blocked' ? '' : t('core.push.asked'));
    } catch (error) {
      setFailed(problem(error));
    }
    setBusy(false);
  };

  return { busy, failed, turn };
}

interface CardProps {
  browsers: Browsers;
  /** The props of the page that have the browsers. */
  only: string[];
  /** What comes also outside of the hours. */
  always?: string;
}

/** Where they are on, and at which hours. The page of the team and that of the portal have the same. */
export function BrowserNotices({ browsers, only, always }: CardProps) {
  const side = useSide();
  const { id, look } = useHere(side);
  const [said, setSaid] = useState<{ text: string; undo?: () => void }>();
  const [busy, setBusy] = useState(false);
  const fresh = () => router.reload({ only });
  const {
    busy: turning,
    failed,
    turn,
  } = useTurning(() => {
    setSaid(undefined);
    fresh();
  });
  const place = { place: side.portal ? 'portal' : 'erp' };
  const { timeZone } = usePage<{ user: { timeZone: string } }>().props.user;
  const dayOf = (at: string) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date(at));
  const others = browsers.devices.filter((device) => device.id !== id);

  const run = async (task: () => Promise<{ text: string; undo?: () => void } | undefined>) => {
    setBusy(true);
    try {
      setSaid(await task());
    } catch (error) {
      look(); // The browser may have lost them.
      setSaid({ text: problem(error) });
    }
    setBusy(false);
  };
  const stop = (device: Device, undo: boolean) =>
    inTurn((done) =>
      router.post(
        `${side.base}/devices/${device.id}/stop${undo ? '/undo' : ''}`,
        {},
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: () =>
            setSaid(
              undo
                ? undefined
                : { text: t('core.push.off_there', { device: nameOf(device) }), undo: () => stop(device, true) },
            ),
          onFinish: done,
        },
      ),
    );

  const state = placeOf();
  let content: ReactNode;
  if (state === 'blocked')
    content = (
      <>
        <p className="text-sm font-medium">{t('core.push.blocked')}</p>
        <p className={`text-sm ${MUTED}`}>{t('core.push.blocked_about')}</p>
        <Steps>{[t('core.push.blocked_1'), t('core.push.blocked_2'), t('core.push.blocked_3')]}</Steps>
      </>
    );
  else if (state === 'iphone')
    content = (
      <>
        <p className="text-sm font-medium">{t('core.push.iphone', place)}</p>
        <p className={`text-sm ${MUTED}`}>{t('core.push.iphone_about')}</p>
        <Steps>
          {[t('core.push.iphone_1'), t('core.push.iphone_2'), t('core.push.iphone_3', place), t('core.push.iphone_4')]}
        </Steps>
      </>
    );
  else if (state === 'old')
    content = (
      <>
        <p className="text-sm font-medium">{t('core.push.old')}</p>
        <p className={`text-sm ${MUTED}`}>{t('core.push.old_about', place)}</p>
      </>
    );
  else if (!id)
    content = (
      <>
        <p className="text-sm">{t('core.push.invite', place)}</p>
        <Button disabled={turning || id === undefined} onClick={() => void turn()}>
          {t(turning ? 'core.push.turning' : 'core.push.turn_on')}
        </Button>
        <p className={`text-xs ${MUTED}`}>{t('core.push.only_yours')}</p>
      </>
    );
  else
    content = (
      <>
        <p className="text-sm font-medium">{t('core.push.on')}</p>
        <div className="flex flex-wrap gap-2">
          <Button
            disabled={busy}
            onClick={() =>
              void run(async () => {
                await send(`${side.base}/devices/${id}/test`, {});

                return { text: t('core.push.test_sent') };
              })
            }
          >
            {t('core.push.test')}
          </Button>
          <Button
            variant="ghost"
            disabled={busy}
            onClick={() =>
              void run(async () => {
                await turnOff(side);
                fresh();

                return { text: t('core.push.off_here'), undo: () => void turn() };
              })
            }
          >
            {t('core.push.turn_off')}
          </Button>
        </div>
        <p className={`text-xs ${MUTED}`}>{t('core.push.stops')}</p>
      </>
    );

  return (
    <div className="space-y-4 text-start">
      <div className="space-y-3">{content}</div>
      <div role="status" className={failed || said ? SAID : undefined}>
        {failed || said ? (
          <>
            <span className="min-w-0 flex-1 py-1 break-words max-md:basis-full">{failed || said?.text}</span>
            {!failed && said?.undo && <Button onClick={said.undo}>{t('core.comments.undo')}</Button>}
            {!failed && (
              <IconButton label={t('core.board.close')} onClick={() => setSaid(undefined)}>
                <IconX />
              </IconButton>
            )}
          </>
        ) : null}
      </div>
      {id !== undefined && others.length > 0 && (
        <div>
          <p className="text-sm font-medium">{t('core.push.others')}</p>
          <ul className="mt-1 divide-y divide-[var(--border-subtle)]">
            {others.map((device) => (
              <li key={device.id} className="flex items-center justify-between gap-3 py-2">
                <span className="min-w-0 text-sm">
                  <span className="block break-words">{nameOf(device)}</span>
                  <span className={`block text-xs tabular-nums ${MUTED}`}>
                    {t('core.push.since', { date: formatDate(dayOf(device.since)) })}
                  </span>
                </span>
                <Button
                  aria-label={t('core.push.off_of', { device: nameOf(device) })}
                  onClick={() => stop(device, false)}
                >
                  {t('core.push.off')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
      {browsers.devices.length > 0 && <Hours browsers={browsers} always={always} />}
    </div>
  );
}

const nameOf = ({ browser, system }: Device) =>
  [browser, system].filter(Boolean).join(' · ') || t('core.sessions.unknown_device');

const hourText = (hour: number) =>
  new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2026, 0, 1, hour)),
  );
const HOURS = Array.from({ length: 24 }, (_, hour) => hour);

function Hours({ browsers, always }: Pick<CardProps, 'browsers' | 'always'>) {
  const { base } = useSide();
  const [chosen, setChosen] = useState({ in_hours: browsers.in_hours, from: browsers.from, until: browsers.until });
  const put = (part: Partial<typeof chosen>) => {
    const next = { ...chosen, ...part };
    setChosen(next);
    inTurn((done) =>
      router.put(`${base}/hours`, next, {
        preserveScroll: true,
        preserveState: true,
        onHttpException: () => setChosen(chosen),
        onNetworkError: () => setChosen(chosen),
        onFinish: done,
      }),
    );
  };

  return (
    <div className="space-y-3">
      <CheckboxField
        label={t('core.push.in_hours')}
        hint={[t('core.push.in_hours_about'), always].filter(Boolean).join(' ')}
        checked={chosen.in_hours}
        onChange={(event) => put({ in_hours: event.target.checked })}
      />
      {chosen.in_hours && (
        <div className="grid max-w-sm grid-cols-2 gap-3 ps-7">
          <SelectField
            label={t('core.push.from')}
            value={chosen.from}
            onChange={(event) => put({ from: Number(event.target.value) })}
          >
            {HOURS.filter((hour) => hour < chosen.until).map((hour) => (
              <option key={hour} value={hour}>
                {hourText(hour)}
              </option>
            ))}
          </SelectField>
          <SelectField
            label={t('core.push.until')}
            value={chosen.until}
            onChange={(event) => put({ until: Number(event.target.value) })}
          >
            {HOURS.map((hour) => hour + 1)
              .filter((hour) => hour > chosen.from)
              .map((hour) => (
                <option key={hour} value={hour}>
                  {hourText(hour)}
                </option>
              ))}
          </SelectField>
          <p className={`col-span-2 text-xs ${MUTED}`}>{t('core.push.work_days')}</p>
        </div>
      )}
    </div>
  );
}

/** What goes to the browsers of the person, saved at each tick. */
export function useKinds(browsers: Browsers) {
  const { base } = useSide();
  const [kinds, setKinds] = useState(browsers.kinds);
  const any = browsers.devices.length > 0;

  return {
    any,
    has: (kind: string) => any && kinds.includes(kind),
    choose: (kind: string, on: boolean) => {
      setKinds((now) => [...now.filter((one) => one !== kind), ...(on ? [kind] : [])]);
      const back = () => setKinds((now) => [...now.filter((one) => one !== kind), ...(on ? [] : [kind])]);
      inTurn((done) =>
        router.put(
          `${base}/kinds`,
          { kind, on },
          {
            preserveScroll: true,
            preserveState: true,
            onHttpException: back,
            onNetworkError: back,
            onFinish: done,
          },
        ),
      );
    },
  };
}

/** In the bell, for who has never turned them on. Nothing opens by itself: the browser asks only after the click. */
export function PushOffer({ offers }: { offers: boolean }) {
  const side = useSide();
  const [gone, setGone] = useState(false);
  const { busy, failed, turn } = useTurning(() => setGone(true));
  if (!offers || gone || placeOf() !== 'ready') return null;
  const dismiss = () => {
    setGone(true);
    send(`${side.base}/dismiss`, {}).catch((error: unknown) => console.error(error));
  };

  return (
    <div className="flex items-start gap-3 border-b border-[var(--border-subtle)] bg-[var(--surface-subtle)] px-4 py-3 text-start text-sm">
      <div className="min-w-0 flex-1">
        <p>{t('core.push.offer', { place: side.portal ? 'portal' : 'erp' })}</p>
        <button
          type="button"
          disabled={busy}
          className={`mt-2 min-h-8 max-md:min-h-11 ${LINK}`}
          onClick={() => void turn()}
        >
          {t(busy ? 'core.push.turning' : 'core.push.turn_on')}
        </button>
        {failed && (
          <p role="alert" className="text-[var(--status-danger)]">
            {failed}
          </p>
        )}
      </div>
      <IconButton label={t('core.push.never')} onClick={dismiss}>
        <IconX />
      </IconButton>
    </div>
  );
}
