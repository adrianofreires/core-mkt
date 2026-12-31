import { useCallback, useEffect, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconAlarm,
  IconBell,
  IconButton,
  IconEye,
  IconFolder,
  IconLock,
  IconFileText,
  IconMegaphone,
  IconMessage,
  IconSettings,
  IconX,
  formatDate,
  t,
  useDismiss,
} from '../../../web/ui-kit';
import type { PortalProps } from '../layouts/PortalLayout';
import { stampOf } from '../notices/stamp';
import { MUTED } from '../records/look';
import { PushOffer, useKinds } from '../push/parts';
import type { Browsers } from '../push/push';
import { inTurn } from '../records/queue';
import { PORTAL_ACCOUNT } from './look';

export const PORTAL_NOTICES = '/portal/notices';
const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
/** The server counts up to here. */
const MOST = 10;

/** A notice of a contact: internal/core/heard. */
export interface Told {
  id: string;
  kind: MailKind;
  says:
    | 'sent'
    | 'answered'
    | 'waits'
    | 'replied'
    | 'wrote'
    | 'shown'
    | 'done'
    | 'files'
    | 'asked_send'
    | 'asked_change'
    | 'given'
    | 'signs'
    | 'amount'
    | 'ending'
    | 'checked';
  title: string;
  /** The project of a task. */
  within?: string;
  version?: number;
  due?: string;
  count?: number;
  at: string;
  read: boolean;
}

export type MailKind =
  | 'pieces'
  | 'reminder'
  | 'talk'
  | 'news'
  | 'access'
  | 'announcement'
  | 'document'
  | 'amount'
  | 'ending';

export interface MailChoice {
  kind: MailKind;
  /** The person refused it themselves, and only they take that back. */
  state: 'on' | 'off' | 'refused';
  /** The agency sends it to nobody. */
  off: boolean;
}

const ICON = {
  pieces: IconEye,
  reminder: IconAlarm,
  talk: IconMessage,
  news: IconFolder,
  access: IconLock,
  announcement: IconMegaphone,
  document: IconFileText,
  amount: IconFileText,
  ending: IconAlarm,
};
/** Stands for the title in a text, so that it can be shown in another weight wherever the language puts it. */
const MARK = '\u0001';

function sentence(one: Told, days: { today: string; tomorrow: string }): string {
  if (one.says === 'waits' && one.due === days.tomorrow) return t('core.heard.says_waits_tomorrow', { title: MARK });
  if (one.says === 'waits' && one.due === days.today) return t('core.heard.says_waits_today', { title: MARK });

  return t(`core.heard.says_${one.says}`, { title: MARK, count: one.count ?? 0 });
}

function detail(one: Told): string {
  const version = one.version ?? 0;
  const said = [
    one.says === 'sent' &&
      version > 0 &&
      (version > 1 ? t('core.heard.version', { version }) : t('core.heard.first_version')),
    one.says === 'sent' && one.due && t('core.heard.until', { date: formatDate(one.due) }),
    one.within,
  ];

  return said.filter(Boolean).join(' · ');
}

interface RowsProps {
  list: Told[];
  onLeave?: () => void;
}

/** Notices by day, the latest first. */
export function Rows({ list, onLeave }: RowsProps) {
  const { user } = usePage<PortalProps>().props;
  const dayOf = (at: number) => new Intl.DateTimeFormat('en-CA', { timeZone: user.timeZone }).format(at);
  const now = Date.now();
  const DAY = 24 * 60 * 60_000;
  const days = { today: dayOf(now), yesterday: dayOf(now - DAY), tomorrow: dayOf(now + DAY) };
  const on = (one: Told) => dayOf(new Date(one.at).getTime());
  const groups = [
    { name: t('core.notices.today'), before: false, rows: list.filter((one) => on(one) >= days.today) },
    { name: t('core.notices.yesterday'), before: false, rows: list.filter((one) => on(one) === days.yesterday) },
    { name: t('core.notices.before'), before: true, rows: list.filter((one) => on(one) < days.yesterday) },
  ];

  return groups
    .filter(({ rows }) => rows.length > 0)
    .map(({ name, before, rows }) => (
      <section key={name} aria-label={name}>
        <h3 className={`px-4 pt-4 pb-1 text-start text-xs font-medium ${MUTED}`}>{name}</h3>
        <ul>
          {rows.map((one) => {
            const Icon = ICON[one.kind];
            const [start, end = ''] = sentence(one, days).split(MARK);

            return (
              <li
                key={one.id}
                className="relative flex items-start gap-3 px-4 py-3 text-start hover:bg-[var(--surface-subtle)]"
              >
                <Icon className={`mt-0.5 size-4 shrink-0 ${MUTED}`} />
                <button
                  type="button"
                  onClick={() => {
                    onLeave?.();
                    router.post(`${PORTAL_NOTICES}/${one.id}/open`);
                  }}
                  className="min-w-0 flex-1 text-start text-sm after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-[var(--accent-solid)]"
                >
                  <span className="block break-words">
                    {start}
                    <bdi className="font-medium">{one.title}</bdi>
                    {end}
                  </span>
                  <span className={`mt-0.5 block text-xs break-words tabular-nums ${MUTED}`}>
                    {[detail(one), stampOf(new Date(one.at), user.timeZone, before)].filter(Boolean).join(' · ')}
                  </span>
                </button>
                {!one.read && (
                  <span className="mt-1.5 size-2 shrink-0 rounded-full bg-[var(--accent-solid)]">
                    <span className="sr-only">{t('core.heard.unread')}</span>
                  </span>
                )}
              </li>
            );
          })}
        </ul>
      </section>
    ));
}

export const NoNotices = () => <p className={`px-6 py-12 text-center text-sm ${MUTED}`}>{t('core.heard.none')}</p>;

/** Marks every notice as read. An e-mail about them that still waits does not go. */
export const markRead = (done?: () => void) =>
  router.post(
    `${PORTAL_NOTICES}/read`,
    {},
    { only: ['unread', 'notices'], preserveScroll: true, preserveState: true, onSuccess: done },
  );

/** The bell of the portal and its panel. The number is neutral, as for the team. */
export function PortalBell() {
  const { unread: first } = usePage<PortalProps>().props;
  const [unread, setUnread] = useState(first);
  const [open, setOpen] = useState(false);
  const [list, setList] = useState<Told[]>();
  const [failed, setFailed] = useState(false);
  const [offers, setOffers] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  useEffect(() => setUnread(first), [first]);

  const load = useCallback(async () => {
    try {
      const response = await fetch(`${PORTAL_NOTICES}/latest`, { headers: { Accept: 'application/json' } });
      if (!response.ok) throw new Error(`The notices answered ${response.status}`);
      const found = (await response.json()) as { notices: Told[]; unread: number; offer: boolean };
      setList(found.notices);
      setOffers(found.offer);
      setUnread(found.unread);
      setFailed(false);
    } catch (error) {
      console.error(error);
      setFailed(true);
    }
  }, []);
  const close = () => setOpen(false);
  useDismiss(box, open, close);
  useEffect(() => {
    if (!open) return;
    panel.current?.focus({ preventScroll: true });
    void load();
  }, [open, first, load]);
  const go = (path: string) => {
    close();
    router.visit(path);
  };
  const count = unread < MOST ? String(unread) : `${MOST - 1}+`;

  return (
    <span ref={box} className="relative inline-flex">
      <button
        type="button"
        aria-label={
          unread === 0
            ? t('core.heard.title')
            : unread < MOST
              ? t('core.heard.bell_unread', { count: unread })
              : t('core.heard.bell_many')
        }
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={`inline-flex min-h-9 items-center gap-1.5 rounded-md px-2.5 text-sm hover:bg-[var(--surface-subtle)] max-md:min-h-11 ${FOCUS} ${unread > 0 ? '' : MUTED}`}
      >
        <IconBell className="size-[18px]" />
        {unread > 0 && <span className="font-medium tabular-nums">{count}</span>}
      </button>
      {open && (
        <div
          ref={panel}
          tabIndex={-1}
          role="dialog"
          aria-label={t('core.heard.title')}
          className="absolute end-0 top-full z-40 mt-2 flex max-h-[min(600px,calc(100dvh-9rem))] w-[400px] flex-col rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-elevated)] text-[var(--text-primary)] shadow-[var(--shadow-lg)] outline-none max-md:fixed max-md:inset-x-2 max-md:top-28 max-md:w-auto"
        >
          <div className="flex items-center gap-1 border-b border-[var(--border-subtle)] py-2 ps-4 pe-2">
            <h2 className="flex-1 text-start text-[15px] font-semibold">{t('core.heard.title')}</h2>
            {unread > 0 && (
              <Button variant="ghost" onClick={() => markRead(() => void load())}>
                {t('core.heard.mark')}
              </Button>
            )}
            <IconButton label={t('core.heard.choose')} onClick={() => go(PORTAL_ACCOUNT)}>
              <IconSettings />
            </IconButton>
            <IconButton
              label={t('core.notices.close')}
              onClick={() => {
                close();
                box.current?.querySelector('button')?.focus();
              }}
            >
              <IconX />
            </IconButton>
          </div>
          <PushOffer offers={offers} />
          <div className="min-h-0 flex-1 overflow-y-auto pb-2">
            {failed && !list ? (
              <div className="space-y-3 px-6 py-12 text-center text-sm">
                <p>{t('core.notices.failed')}</p>
                <Button onClick={() => void load()}>{t('core.notices.retry')}</Button>
              </div>
            ) : !list ? (
              <p className={`px-6 py-12 text-center text-sm ${MUTED}`}>{t('core.notices.loading')}</p>
            ) : list.length > 0 ? (
              <Rows list={list} onLeave={close} />
            ) : (
              <NoNotices />
            )}
          </div>
          <div className="border-t border-[var(--border-subtle)] p-2 text-center">
            <Button variant="ghost" onClick={() => go(PORTAL_NOTICES)}>
              {t('core.notices.see_all')}
            </Button>
          </div>
        </div>
      )}
    </span>
  );
}

interface ChoicesProps {
  choices: MailChoice[];
  /** Where a choice goes. */
  path: string;
}

const chooseMail = (path: string, kind: MailKind, on: boolean) =>
  inTurn((done) =>
    router.put(path, { kind, on }, { preserveScroll: true, preserveState: true, onFinish: () => done() }),
  );

/** What somebody receives by e-mail, which the page of the account and that of the link in an e-mail share. */
export function MailChoices({ choices, path }: ChoicesProps) {
  return (
    <div className="space-y-4">
      {choices.map(({ kind, state, off }) => (
        <CheckboxField
          key={kind}
          label={t(`core.heard.kind_${kind}`)}
          hint={t(off ? 'core.heard.agency_off' : `core.heard.kind_${kind}_about`)}
          disabled={off}
          checked={!off && state === 'on'}
          onChange={(event) => chooseMail(path, kind, event.target.checked)}
        />
      ))}
    </div>
  );
}

/** The same with the browsers beside it, for whoever has an account. */
export function WhatToReceive({ choices, browsers, path }: ChoicesProps & { browsers: Browsers }) {
  const kinds = useKinds(browsers);
  const columns = 'sm:grid-cols-[minmax(0,1fr)_5rem_5.5rem]';

  return (
    <>
      <div
        aria-hidden="true"
        className={`mt-4 hidden ${columns} gap-2 text-center text-xs font-medium sm:grid ${MUTED}`}
      >
        <span />
        <span>{t('core.push.column_mail')}</span>
        <span>{t('core.push.column')}</span>
      </div>
      <div className="divide-y divide-[var(--border-subtle)] max-sm:mt-2">
        {choices.map(({ kind, state, off }) => (
          <div
            key={kind}
            role="group"
            aria-label={t(`core.heard.kind_${kind}`)}
            className={`grid grid-cols-2 items-center gap-x-2 py-3 ${columns}`}
          >
            <div className="max-sm:col-span-2">
              <p className="text-sm font-medium">{t(`core.heard.kind_${kind}`)}</p>
              <p className={`text-xs ${MUTED}`}>
                {t(kind === 'announcement' ? 'core.push.announcement_about' : `core.heard.kind_${kind}_about`)}
                {off && ` ${t('core.heard.agency_off')}`}
              </p>
            </div>
            <Tick
              label={t('core.push.column_mail')}
              checked={!off && state === 'on'}
              disabled={off}
              onChange={(on) => chooseMail(path, kind, on)}
            />
            <Tick
              label={t('core.push.column')}
              checked={kinds.has(kind)}
              disabled={!kinds.any}
              onChange={(on) => kinds.choose(kind, on)}
            />
          </div>
        ))}
      </div>
    </>
  );
}

interface TickProps {
  label: string;
  checked: boolean;
  disabled: boolean;
  onChange: (on: boolean) => void;
}

/** On a phone the label is beside it. Elsewhere the head of the column says it. */
const Tick = ({ label, checked, disabled, onChange }: TickProps) => (
  <label className="flex min-h-9 items-center gap-2 text-sm max-md:min-h-11 sm:justify-center">
    <input
      type="checkbox"
      className={`size-4 accent-[var(--accent-solid)] disabled:opacity-50 ${FOCUS}`}
      checked={checked}
      disabled={disabled}
      onChange={(event) => onChange(event.target.checked)}
    />
    <span className="sm:sr-only">{label}</span>
  </label>
);
