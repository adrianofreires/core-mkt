import { useCallback, useEffect, useRef, useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, IconBell, IconButton, IconSettings, IconX, t, useDismiss } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { useLive } from '../live';
import { PushOffer } from '../push/parts';
import { MarkAll, NoNotices, NoticeRows, Which, countText } from './NoticeRows';
import type { NoticeList } from './types';

const MUTED = 'text-[var(--text-secondary)]';

/** Keeps the count in the title of the tab. The server writes the title again when the page changes. */
function useTitleCount(unread: number) {
  useEffect(() => {
    const write = () => {
      const title = document.title.replace(/^\(\d+\+?\) /, '');
      const wanted = unread > 0 ? `(${countText(unread)}) ${title}` : title;
      if (document.title !== wanted) document.title = wanted;
    };
    write();
    const observer = new MutationObserver(write);
    observer.observe(document.head, { childList: true, subtree: true, characterData: true });

    return () => observer.disconnect();
  }, [unread]);
}

/** The bell and its panel. The number is neutral: a notice is never an alarm. */
export function Bell() {
  const { unread: first, status } = usePage<SharedProps>().props;
  const [unread, setUnread] = useState(first);
  const [open, setOpen] = useState(false);
  const [onlyUnread, setOnlyUnread] = useState(true);
  const [list, setList] = useState<NoticeList>();
  const [failed, setFailed] = useState(false);
  const [said, setSaid] = useState<string | null>();
  const box = useRef<HTMLSpanElement>(null);
  const asked = useRef(0);

  useEffect(() => setUnread(first), [first]);
  useTitleCount(unread);

  const load = useCallback(async (only: boolean) => {
    const turn = ++asked.current;
    try {
      const response = await fetch(`/app/notices/latest?unread=${only ? '1' : '0'}`, {
        headers: { Accept: 'application/json' },
      });
      if (!response.ok) throw new Error(`The notices answered ${response.status}`);
      const found = (await response.json()) as NoticeList;
      if (turn !== asked.current) return;
      setList(found);
      setUnread(found.unread);
      setFailed(false);
    } catch (error) {
      console.error(error);
      if (turn === asked.current) setFailed(true);
    }
  }, []);

  useLive((topic) => {
    if (topic === 'notices') void load(onlyUnread);
  });
  useEffect(() => {
    if (open) void load(onlyUnread);
  }, [open, onlyUnread, load]);
  useEffect(() => {
    if (open) setSaid(status);
  }, [status]);

  const close = () => setOpen(false);
  useDismiss(box, open, close);
  const go = (path: string) => {
    close();
    router.visit(path);
  };
  const shown = list?.onlyUnread === onlyUnread ? list : undefined;

  return (
    <span ref={box} className="relative inline-flex">
      <button
        type="button"
        aria-label={unread > 0 ? t('core.notices.bell_unread', { count: countText(unread) }) : t('core.notices.bell')}
        aria-expanded={open}
        onClick={() => {
          setOnlyUnread(true);
          setSaid(null);
          setOpen(!open);
        }}
        className={`inline-flex min-h-9 items-center gap-1.5 rounded-md px-2.5 text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-10 ${unread > 0 ? '' : MUTED}`}
      >
        <IconBell className="size-[18px]" />
        {unread > 0 && <span className="font-medium tabular-nums">{countText(unread)}</span>}
      </button>
      {open && (
        <div
          role="dialog"
          aria-label={t('core.notices.bell')}
          className="absolute end-0 top-full z-40 mt-2 flex max-h-[min(640px,calc(100dvh-9rem))] w-[420px] flex-col rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-elevated)] text-[var(--text-primary)] shadow-[var(--shadow-lg)] max-md:fixed max-md:inset-0 max-md:mt-0 max-md:max-h-none max-md:w-auto max-md:rounded-none max-md:border-0"
        >
          <div className="flex items-center gap-1 px-4 pt-3 pb-2">
            <h2 className="flex-1 text-start text-[15px] font-semibold">{t('core.notices.bell')}</h2>
            <IconButton label={t('core.notices.choose')} onClick={() => go('/app/notices/preferences')}>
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
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] px-4 pb-3">
            <Which onlyUnread={onlyUnread} unread={unread} onSelect={setOnlyUnread} />
            {unread > 0 && list && <MarkAll quiet until={list.until} onChange={() => void load(onlyUnread)} />}
          </div>
          {said && (
            <p role="status" className="bg-[var(--surface-subtle)] px-4 py-2 text-start text-xs">
              {said}
            </p>
          )}
          <PushOffer offers={list?.offer ?? false} />
          <div className="min-h-0 flex-1 overflow-y-auto pb-2">
            {failed && !shown ? (
              <div className="space-y-3 px-6 py-12 text-center text-sm">
                <p>{t('core.notices.failed')}</p>
                <Button onClick={() => void load(onlyUnread)}>{t('core.notices.retry')}</Button>
              </div>
            ) : !shown ? (
              <p className={`px-6 py-12 text-center text-sm ${MUTED}`}>{t('core.notices.loading')}</p>
            ) : shown.notices.length > 0 ? (
              <NoticeRows list={shown.notices} onLeave={close} onChange={() => void load(onlyUnread)} />
            ) : (
              <NoNotices any={onlyUnread} />
            )}
          </div>
          <div className="border-t border-[var(--border-subtle)] p-2 text-center">
            <Button variant="ghost" onClick={() => go('/app/notices')}>
              {t('core.notices.see_all')}
            </Button>
          </div>
        </div>
      )}
    </span>
  );
}
