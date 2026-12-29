import { useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconButton,
  IconMegaphone,
  IconX,
  RichText,
  formatDate,
  formatDateTime,
  t,
} from '../../../web/ui-kit';
import { useLive } from '../live';
import { CARD, H2, MUTED } from '../records/look';
import { inTurn } from '../records/queue';

/** An announcement for whoever reads it: announcements.Item. */
export interface Item {
  id: string;
  title: string;
  html: string;
  /** Empty for a contact, and when that person left the team. */
  by: string;
  /** An instant. */
  at: string;
  /** The last day, or empty. */
  until: string;
  loud: boolean;
  confirms: boolean;
  /** The instant when the person read or confirmed it, or empty. */
  read: string;
}

/** What stands out above a page, and how many more wait. */
export type Strip = Item & { more: number };

interface Reading {
  /** Where the announcements of this side are. */
  base: string;
  timeZone: string;
  /** Who announces, for a contact. */
  from?: string;
  /** The portal in a preview, where nobody reads for the client. */
  looking?: boolean;
}

/** These pages have the announcements in them, so nothing goes above. */
export const hasList = (path = '') => /^\/(app|portal)(\/announcements(\/.*)?)?$/.test(path);

/** At the end of the screen, wherever its list is, so that nothing moves. */
const SAID =
  'fixed inset-x-4 bottom-4 z-30 mx-auto flex w-fit max-w-lg flex-wrap items-center gap-2 rounded-lg border border-[var(--border-strong)] bg-[var(--surface-elevated)] p-1.5 ps-4 text-sm shadow-[var(--shadow-lg)]';

const about = ({ by, at, until }: Item, { timeZone, from }: Reading) => {
  const day = formatDate(new Intl.DateTimeFormat('en-CA', { timeZone }).format(new Date(at)));

  return [from ?? by, day, until && t('core.announcements.until', { date: formatDate(until) })]
    .filter(Boolean)
    .join(' · ');
};

/** Marks one as read, and says so with a button to take it back. */
function useReader({ base }: Reading): { done: (one: Item) => void; said: ReactNode } {
  const [last, setLast] = useState<Item>();
  const send = (address: string, then: () => void) =>
    inTurn((done) =>
      router.post(address, {}, { preserveScroll: true, preserveState: true, onSuccess: then, onFinish: done }),
    );

  return {
    done: (one) => send(`${base}/${one.id}/read`, () => setLast(one)),
    said: (
      <div role="status" className={last && SAID}>
        {last && (
          <>
            <span className="min-w-0 flex-1 py-1 text-start max-md:basis-full">
              {t(last.confirms ? 'core.announcements.confirmed_done' : 'core.announcements.read_done')}
            </span>
            {!last.confirms && (
              <Button onClick={() => send(`${base}/${last.id}/read/undo`, () => setLast(undefined))}>
                {t('core.comments.undo')}
              </Button>
            )}
            <IconButton label={t('core.board.close')} onClick={() => setLast(undefined)}>
              <IconX />
            </IconButton>
          </>
        )}
      </div>
    ),
  };
}

const verb = (one: Item) => t(one.confirms ? 'core.announcements.confirm' : 'core.announcements.read');

type ListProps = Reading & { list: Item[]; level?: 2 | 3 };

/** Announcements, each one with its text. */
export function Items({ list, level = 3, ...reading }: ListProps) {
  const { done, said } = useReader(reading);
  const look = 'flex items-start gap-2 text-sm font-medium';
  const title = (one: Item) => (
    <>
      {one.loud && !one.read && <IconMegaphone className="mt-0.5 size-4 shrink-0" />}
      <span className="min-w-0 break-words">{one.title}</span>
    </>
  );

  return (
    <>
      {list.length > 0 && (
        <ul className={`${CARD} max-w-3xl divide-y divide-[var(--border-subtle)]`}>
          {list.map((one) => (
            <li key={one.id} className="space-y-3 p-5">
              <div>
                {level === 2 ? <h2 className={look}>{title(one)}</h2> : <h3 className={look}>{title(one)}</h3>}
                <p className={`mt-0.5 text-xs ${MUTED}`}>{about(one, reading)}</p>
              </div>
              <RichText html={one.html} />
              {one.read ? (
                <p className={`text-xs ${MUTED}`}>
                  {one.confirms
                    ? t('core.announcements.you_confirmed', { when: formatDateTime(one.read, reading.timeZone) })
                    : t('core.announcements.you_read')}
                </p>
              ) : (
                !reading.looking && (
                  <Button
                    className="max-md:min-h-11"
                    aria-label={`${verb(one)}: ${one.title}`}
                    onClick={() => done(one)}
                  >
                    {verb(one)}
                  </Button>
                )
              )}
            </li>
          ))}
        </ul>
      )}
      {said}
    </>
  );
}

/** On the first page there is only what is new for the person. */
export function AtHome({ list, manages, ...reading }: ListProps & { manages?: boolean }) {
  const { base, from } = reading;
  const fresh = list.filter(({ read }) => !read);
  const all = 'underline underline-offset-4';
  if (list.length === 0) {
    return manages ? (
      <p className="text-start text-sm">
        <Link href={`${base}/all`} className={all}>
          {t('core.announcements.title')}
        </Link>
      </p>
    ) : null;
  }

  return (
    <section className="space-y-3 text-start">
      <h2 className={H2}>{t(from ? 'core.announcements.from_agency' : 'core.announcements.title')}</h2>
      {fresh.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.announcements.all_read')}</p>}
      <Items list={fresh} {...reading} />
      <p className="text-sm">
        <Link href={base} className={all}>
          {t('core.announcements.see_all')}
        </Link>
      </p>
    </section>
  );
}

/** What stands out, above every page, one at a time until the person closes or confirms it. */
export function Loud({ one: shown, ...reading }: Reading & { one: Strip | null }) {
  const { done, said } = useReader(reading);
  const [open, setOpen] = useState<Item>();
  useLive((topic) => {
    if (topic === 'core' && !document.querySelector('dialog[open]')) router.reload({ only: ['announcement'] });
  });

  return (
    <>
      {shown && (
        <div
          role="region"
          aria-label={t('core.announcements.loud_region')}
          className={`${CARD} mb-5 flex items-center gap-3 py-2 ps-4 pe-2 text-sm`}
        >
          <IconMegaphone className="size-4 shrink-0" />
          <p className="min-w-0 flex-1 max-sm:py-1">
            <span className="font-medium break-words">{shown.title}</span>
            {shown.more > 0 && (
              <span className={`block text-xs ${MUTED}`}>
                {t('core.announcements.more_loud', { count: shown.more })}
              </span>
            )}
          </p>
          <Button className="max-md:min-h-11" onClick={() => setOpen(shown)}>
            {t('core.announcements.open')}
          </Button>
          {!shown.confirms && !reading.looking && (
            <IconButton label={t('core.announcements.close', { title: shown.title })} onClick={() => done(shown)}>
              <IconX />
            </IconButton>
          )}
        </div>
      )}
      {open && (
        <Dialog title={open.title} onClose={() => setOpen(undefined)}>
          <div className="space-y-4 text-start">
            <p className={`text-xs ${MUTED}`}>{about(open, reading)}</p>
            <RichText html={open.html} />
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="ghost" onClick={() => setOpen(undefined)}>
                {t(reading.looking ? 'core.records.close' : 'core.announcements.not_now')}
              </Button>
              {!reading.looking && (
                <Button
                  variant="primary"
                  onClick={() => {
                    setOpen(undefined);
                    done(open);
                  }}
                >
                  {verb(open)}
                </Button>
              )}
            </div>
          </div>
        </Dialog>
      )}
      {said}
    </>
  );
}
