import { IconArrow, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { RecordCell, TONES } from '../RecordCell';
import type { Note, Outlook, Shift } from './asks';

/** What changes, one line for each thing, with its value now and after. */
export function Shifts({ list }: { list: Shift[] }) {
  return (
    <dl className="divide-y divide-[var(--border-subtle)] text-sm">
      {list.map((shift, at) => (
        <div
          key={at}
          className={`flex flex-wrap items-start justify-between gap-x-4 gap-y-0.5 py-2 first:pt-0 last:pb-0 ${shift.strong ? 'font-semibold' : ''}`}
        >
          <dt className="min-w-0 break-words">
            <bdi>{shift.text || moduleText(shift.label ?? '')}</bdi>
            {shift.text && shift.label && (
              <span className={`block text-xs font-normal ${MUTED}`}>{moduleText(shift.label)}</span>
            )}
            {shift.about && <span className={`block text-xs font-normal ${MUTED}`}>{shift.about}</span>}
          </dt>
          <dd className="ms-auto flex flex-wrap items-start justify-end gap-x-2 text-end">
            {shift.from && (
              <>
                <span className={`font-normal ${MUTED}`}>
                  <RecordCell cell={shift.from} statuses={[]} />
                </span>
                <IconArrow className={`mt-0.5 size-3.5 shrink-0 rtl:rotate-180 ${MUTED}`} />
                <span className="sr-only">{t('core.records.changed_to')}</span>
              </>
            )}
            {shift.to && <RecordCell cell={shift.to} statuses={[]} />}
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function NoteLine({ note }: { note: Note }) {
  return <p className={`text-sm ${TONES[note.tone ?? '']}`}>{moduleText(note.key, note.values)}</p>;
}

/** What some answers would do. Screen readers hear it again when it changes. */
export function OutlookView({ seen, failed }: { seen?: Outlook; failed?: boolean }) {
  return (
    <div role="status" className="space-y-3 text-start">
      {failed && <p className={`text-sm ${TONES.danger}`}>{t('core.asks.failed')}</p>}
      {!!seen?.shifts?.length && <Shifts list={seen.shifts} />}
      {!seen?.shifts?.length && seen?.empty && <p className={`text-sm ${MUTED}`}>{moduleText(seen.empty)}</p>}
      {seen?.notes?.map((note) => (
        <NoteLine key={note.key} note={note} />
      ))}
    </div>
  );
}
