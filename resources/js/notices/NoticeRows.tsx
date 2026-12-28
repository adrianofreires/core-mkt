import { Link, router, usePage } from '@inertiajs/react';
import {
  Avatar,
  Button,
  IconAlarm,
  IconBellOff,
  IconCalendar,
  IconCheck,
  IconClock,
  IconMail,
  IconMore,
  IconRepeat,
  IconX,
  IconZap,
  Menu,
  currentLocale,
  formatDateTime,
  formatList,
  moduleText,
  t,
  type MessageKey,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { inTurn } from '../records/queue';
import type { NoticeKind, Told } from './types';
import { itemText, noticeText, ruleItemText, saidText } from './words';

const MUTED = 'text-[var(--text-secondary)]';
/** What a change to the notices brings back, whatever page is open. */
export const FRESH = {
  only: ['unread', 'status', 'offer', 'errors', 'notices', 'more', 'until', 'about', 'reminders'],
  preserveScroll: true,
  preserveState: true,
};
/** The kinds that someone may turn off. */
const OFF: Partial<Record<NoticeKind, MessageKey>> = {
  status: 'core.notices.off_status',
  due: 'core.notices.off_due',
  done: 'core.notices.off_done',
  repeat: 'core.notices.off_repeat',
  morning: 'core.notices.off_morning',
  reply: 'core.notices.off_reply',
  comment: 'core.notices.off_comment',
};
const LINES = 3;

type Run = (method: 'post' | 'put', path: string, data?: Record<string, string | boolean>) => void;

interface NoticeRowsProps {
  list: Told[];
  /** After a change that the list shows. */
  onChange?: () => void;
  /** Before going to a record. */
  onLeave?: () => void;
}

/** Notices by day, the latest first. */
export function NoticeRows({ list, onChange, onLeave }: NoticeRowsProps) {
  const { user } = usePage<SharedProps>().props;
  const dayOf = (at: Date) => new Intl.DateTimeFormat('en-CA', { timeZone: user.timeZone }).format(at);
  const today = dayOf(new Date());
  const yesterday = dayOf(new Date(Date.now() - 24 * 60 * 60_000));
  const groups = [
    { name: t('core.notices.today'), rows: list.filter((one) => dayOf(new Date(one.at)) >= today) },
    { name: t('core.notices.yesterday'), rows: list.filter((one) => dayOf(new Date(one.at)) === yesterday) },
    { name: t('core.notices.before'), rows: list.filter((one) => dayOf(new Date(one.at)) < yesterday) },
  ];
  const run: Run = (method, path, data = {}) =>
    inTurn((done) =>
      router[method](`/app/notices${path}`, data, {
        ...FRESH,
        onFinish: () => {
          done();
          onChange?.();
        },
      }),
    );

  return (
    <>
      {groups
        .filter(({ rows }) => rows.length > 0)
        .map(({ name, rows }) => (
          <section key={name} aria-label={name}>
            <h3 className={`px-4 pt-3 pb-1 text-start text-xs font-medium ${MUTED}`}>{name}</h3>
            <ul className="divide-y divide-[var(--border-subtle)]">
              {rows.map((one) => (
                <Row
                  key={one.id}
                  one={one}
                  when={ago(new Date(one.at), user.timeZone, name === groups[2].name)}
                  run={run}
                  onLeave={onLeave}
                />
              ))}
            </ul>
          </section>
        ))}
    </>
  );
}

function ago(at: Date, timeZone: string, withDay: boolean): string {
  const minutes = Math.floor((Date.now() - at.getTime()) / 60_000);
  if (minutes < 1) return t('core.notices.now');
  if (minutes < 60) return t('core.notices.minutes', { count: minutes });
  if (withDay) return formatDateTime(at, timeZone);

  return new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone }).format(at);
}

function Row({ one, when, run, onLeave }: { one: Told; when: string; run: Run; onLeave?: () => void }) {
  const names = one.kind === 'reminder' ? '' : formatList(one.who);
  const off = OFF[one.kind];
  const open = () => {
    if (!one.path) return !one.read && run('post', `/${one.id}/read`, { read: true });
    onLeave?.();
    router.post(`/app/notices/${one.id}/open`);
  };

  return (
    <li className="relative flex items-start gap-3 px-4 py-3 text-start hover:bg-[var(--surface-subtle)]">
      <span className="mt-0.5 shrink-0">
        {names ? <Avatar name={one.who[0]} /> : <Sign kind={one.kind} rule={one.rule?.name} />}
      </span>
      <div className="min-w-0 flex-1 text-sm">
        <button
          type="button"
          onClick={open}
          className="block w-full text-start after:absolute after:inset-0 focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-[var(--accent-solid)]"
        >
          {!one.read && <span className="sr-only">{t('core.notices.is_unread')} </span>}
          <span className={`block break-words ${one.read ? MUTED : ''}`}>
            {one.kind === 'reminder' && (
              <span className="font-medium">
                {one.who.length > 0
                  ? t('core.notices.reminder_from', { name: one.who[0] })
                  : t('core.notices.reminder')}{' '}
              </span>
            )}
            {names && <bdi className="font-medium">{names} </bdi>}
            <span className={one.kind === 'morning' || one.kind === 'automation' ? 'font-medium' : ''}>
              {noticeText(one)}
            </span>
          </span>
          {one.title && !one.rule && (
            <bdi className={`mt-0.5 block break-words ${one.read ? MUTED : 'font-medium'}`}>{one.title}</bdi>
          )}
          {one.quote && (
            <span dir="auto" className={`mt-0.5 line-clamp-2 break-words ${MUTED}`}>
              {one.quote}
            </span>
          )}
        </button>
        {one.lines.length > 1 && (
          <ul className={`mt-1 space-y-0.5 text-xs ${MUTED}`}>
            {one.lines.slice(-LINES).map((line, index) => (
              <li key={index} className="break-words">
                <bdi>{line.who}</bdi> {saidText(line)}
              </li>
            ))}
          </ul>
        )}
        {one.work?.map((pile) => (
          <ul key={pile.texts} className={`mt-1 space-y-0.5 text-xs ${MUTED}`}>
            {pile.items.map((item) => (
              <li key={item.path} className="break-words">
                <Link
                  href={item.path}
                  onClick={onLeave}
                  className="relative z-10 inline-flex items-center underline-offset-4 hover:underline max-md:min-h-9"
                >
                  {itemText(item, pile.on)}
                </Link>
              </li>
            ))}
          </ul>
        ))}
        {one.rule && one.rule.items.length > 0 && (
          <ul className={`mt-1 space-y-0.5 text-xs ${MUTED}`}>
            {one.rule.items.map((item) => (
              <li key={item.path} className="break-words">
                <Link
                  href={item.path}
                  onClick={onLeave}
                  className="relative z-10 inline-flex items-center underline-offset-4 hover:underline max-md:min-h-9"
                >
                  {ruleItemText(item, one.rule!)}
                </Link>
              </li>
            ))}
            {one.rule.count > one.rule.items.length && (
              <li>{t('core.notices.more_items', { count: one.rule.count - one.rule.items.length })}</li>
            )}
          </ul>
        )}
        <span className={`mt-1 block text-xs tabular-nums ${MUTED}`}>
          {[when, one.place, one.rule && t('core.notices.from_agency')].filter(Boolean).join(' · ')}
        </span>
        {one.kind === 'reminder' && !one.read && (
          <Menu
            label={t('core.notices.later_label')}
            text={t('core.notices.later')}
            className="z-10 mt-1 has-[[aria-expanded=true]]:z-20"
            choices={(['hour', 'tomorrow', 'monday'] as const).map((until) => ({
              id: until,
              label: t(`core.notices.later_${until}`),
              onSelect: () => run('post', `/${one.id}/later`, { until }),
            }))}
          />
        )}
      </div>
      <span className="relative z-10 flex shrink-0 items-center gap-1 has-[[aria-expanded=true]]:z-20">
        {!one.read && <span aria-hidden="true" className="size-1.5 rounded-full bg-[var(--accent-solid)]" />}
        <Menu
          label={t('core.notices.options')}
          icon={<IconMore />}
          choices={[
            {
              id: 'read',
              label: t(one.read ? 'core.notices.mark_unread' : 'core.notices.mark_read'),
              icon: one.read ? <IconMail /> : <IconCheck />,
              onSelect: () => run('post', `/${one.id}/read`, { read: !one.read }),
            },
            ...(one.mutes
              ? [
                  {
                    id: 'mute',
                    label: moduleText(`${one.texts}notice_mute`),
                    icon: <IconBellOff />,
                    onSelect: () => run('post', `/${one.id}/mute`),
                  },
                ]
              : []),
            ...(off
              ? [{ id: 'off', label: t(off), icon: <IconX />, onSelect: () => run('post', '/off', { kind: one.kind }) }]
              : []),
          ]}
        />
      </span>
    </li>
  );
}

function Sign({ kind, rule }: { kind: NoticeKind; rule?: string }) {
  const Icon =
    kind === 'timer' || rule === 'empty'
      ? IconClock
      : kind === 'automation'
        ? IconZap
        : kind === 'reminder'
          ? IconAlarm
          : kind === 'repeat'
            ? IconRepeat
            : IconCalendar;

  return (
    <span
      aria-hidden="true"
      className={`inline-flex size-7 items-center justify-center rounded-full border border-[var(--border-strong)] ${MUTED}`}
    >
      <Icon className="size-3.5" />
    </span>
  );
}

/** What a list without notices says. */
export function NoNotices({ any }: { any: boolean }) {
  return (
    <div className="px-6 py-12 text-center text-sm">
      <p className="font-medium">{t(any ? 'core.notices.all_read' : 'core.notices.none')}</p>
      <p className={`mt-1 ${MUTED}`}>{t(any ? 'core.notices.all_read_help' : 'core.notices.none_help')}</p>
    </div>
  );
}

interface WhichProps {
  onlyUnread: boolean;
  unread: number;
  onSelect: (onlyUnread: boolean) => void;
}

export const countText = (count: number) => (count > 99 ? '99+' : String(count));

export function Which({ onlyUnread, unread, onSelect }: WhichProps) {
  return (
    <span
      role="group"
      aria-label={t('core.notices.which')}
      className="inline-flex rounded-md bg-[var(--surface-subtle)] p-0.5"
    >
      {[true, false].map((only) => (
        <button
          key={String(only)}
          type="button"
          aria-pressed={only === onlyUnread}
          onClick={() => onSelect(only)}
          className={`min-h-8 rounded px-3 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${
            only === onlyUnread ? 'bg-[var(--surface-base)] font-medium shadow-[var(--shadow-sm)]' : MUTED
          }`}
        >
          {t(only ? 'core.notices.unread' : 'core.notices.all')}
          {only && unread > 0 && <span className="ms-1.5 tabular-nums">{countText(unread)}</span>}
        </button>
      ))}
    </span>
  );
}

/** Marks as read what was there at a moment. What arrived since stays. */
export function MarkAll({ until, quiet, onChange }: { until: string; quiet?: boolean; onChange?: () => void }) {
  return (
    <Button
      variant={quiet ? 'ghost' : 'secondary'}
      onClick={() =>
        inTurn((done) =>
          router.post(
            '/app/notices/read',
            { until },
            {
              ...FRESH,
              onFinish: () => {
                done();
                onChange?.();
              },
            },
          ),
        )
      }
    >
      {t('core.notices.mark_all')}
    </Button>
  );
}
