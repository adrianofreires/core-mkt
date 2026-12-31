import { Avatar, IconArrow, formatDateTime, formatList, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { RecordCell } from '../RecordCell';
import type { Entry } from '../types';
import { eventsOf, type Review } from './review';

/** What happened to a record and to its versions, the newest first. */
export function Past({ review, entries, timeZone }: { review: Review; entries: Entry[]; timeZone: string }) {
  const videos = new Set(
    review.versions.filter(({ items }) => items.some(({ kind }) => kind === 'link')).map(({ number }) => number),
  );
  const all = [
    ...eventsOf(review).map((one, index) => ({ at: one.at, key: `v${index}`, one, entry: undefined })),
    ...entries.map((entry) => ({ at: entry.at, key: entry.id, one: undefined, entry })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  if (all.length === 0) return <p className={`px-4 py-6 text-sm ${MUTED}`}>{t('core.reviews.no_past')}</p>;

  return (
    <ol className="space-y-4 p-4 text-sm">
      {all.map(({ key, at, one, entry }) => {
        const who = one?.by ?? entry?.person ?? '';

        return (
          <li key={key} className="flex gap-2.5">
            <Avatar name={who} team={!(one && 'via' in one)} />
            <div className="min-w-0 flex-1">
              <p className="break-words">
                <bdi className="font-medium">{who}</bdi>{' '}
                {one ? t(`core.reviews.did_${one.kind}`, { version: one.version }) : moduleText(entry?.label ?? '')}
              </p>
              <p className={`text-xs tabular-nums ${MUTED}`}>{formatDateTime(new Date(at), timeZone)}</p>
              {entry?.from && entry.to && (
                <p className="mt-1 flex flex-wrap items-center gap-2">
                  <RecordCell cell={entry.from} statuses={[]} />
                  <IconArrow className={`size-3.5 rtl:rotate-180 ${MUTED}`} />
                  <RecordCell cell={entry.to} statuses={[]} />
                </p>
              )}
              {one?.kind === 'sent' && one.note && <p className="mt-1 break-words whitespace-pre-line">{one.note}</p>}
              {one?.kind === 'out_sent' && (
                <>
                  <p className="mt-1">{t('core.reviews.out_for', { names: formatList(one.to) })}</p>
                  {one.message && <p className="mt-1 break-words whitespace-pre-line">{one.message}</p>}
                </>
              )}
              {one && 'reasons' in one && (
                <>
                  {'via' in one && (
                    <p className="mt-1">{t(`core.reviews.past_${one.via}`, { name: one.written ?? '' })}</p>
                  )}
                  {one.reasons.length > 0 && <p className="mt-1">{formatList(one.reasons)}</p>}
                  {one.message && <p className="mt-1 break-words whitespace-pre-line">{one.message}</p>}
                  {one.kind !== 'reopen' && (
                    <details className="mt-1 text-xs">
                      <summary className={`cursor-pointer py-1 ${MUTED}`}>{t('core.reviews.record')}</summary>
                      <div className="mt-1 space-y-1.5 rounded-md bg-[var(--surface-subtle)] p-2.5">
                        <p>{t('core.reviews.record_help')}</p>
                        <p dir="ltr" className="font-mono break-all">
                          {one.fingerprint}
                        </p>
                        {videos.has(one.version) && <p>{t('core.reviews.record_video')}</p>}
                      </div>
                    </details>
                  )}
                </>
              )}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
