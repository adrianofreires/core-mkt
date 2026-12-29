import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, IconButton, IconTrash, currentLocale, moduleText, t } from '../../../web/ui-kit';
import { stamp } from '../records/comments/talk';
import { useHold } from '../records/fresh';
import { MUTED } from '../records/look';
import { Wrong } from '../records/reviews/dialogs';
import { FOCUS, PLAIN_LINK } from '../records/reviews/Picture';
import { aboutPlace, type ClientNote, type Place, type Version } from '../records/reviews/review';
import { Num } from '../records/reviews/Stage';

interface TheirNotesProps {
  notes: ClientNote[];
  version: Version;
  texts: string;
  agency: string;
  timeZone: string;
  active: string;
  onPick: (one: ClientNote) => void;
  onErase?: (one: ClientNote) => void;
}

/** What the client says about a version, and what the agency answered. */
export function TheirNotes({ notes, version, texts, agency, timeZone, active, onPick, onErase }: TheirNotesProps) {
  const who = (one: ClientNote) => (
    <p>
      <bdi className="font-medium">
        {one.mine ? t('core.reviews.you') : one.name || t('core.showing.team', { agency })}
      </bdi>{' '}
      <time dateTime={one.at} className={`text-xs tabular-nums ${MUTED}`}>
        {stamp(one.at, timeZone, currentLocale())}
      </time>
    </p>
  );
  const where = ({ place }: ClientNote) =>
    place?.caption
      ? t('core.reviews.on_caption')
      : place?.slide !== undefined && version.items.length > 1
        ? t('core.reviews.on_item', { number: place.slide + 1 })
        : place?.x !== undefined
          ? ''
          : moduleText(`${texts}portal_whole`);

  return (
    <ul>
      {notes.map((one) => (
        <li
          key={one.id}
          className={`flex gap-2.5 border-t border-[var(--border-subtle)] px-4 py-3.5 text-sm ${active === one.id ? 'bg-[var(--surface-subtle)]' : ''}`}
        >
          <button
            type="button"
            aria-label={t('core.reviews.see_place', { number: one.number ?? 0 })}
            onClick={() => onPick(one)}
            className={`self-start rounded-full ${FOCUS}`}
          >
            <Num number={one.number} done={one.resolved} on={active === one.id} />
          </button>
          <div className="min-w-0 flex-1">
            {who(one)}
            <p className={`text-xs ${MUTED}`}>
              {[where(one), one.resolved && t('core.reviews.resolved')].filter(Boolean).join(' · ')}
            </p>
            <p className="mt-1 break-words whitespace-pre-line">{one.text}</p>
            {one.replies?.map((reply) => (
              <div key={reply.id} className="mt-2.5 border-s-2 border-[var(--border-subtle)] ps-3">
                {who(reply)}
                <p className="mt-0.5 break-words whitespace-pre-line">{reply.text}</p>
              </div>
            ))}
          </div>
          {onErase && one.mine && !one.resolved && !one.replies?.length && (
            <IconButton label={t('core.reviews.erase_comment')} onClick={() => onErase(one)}>
              <IconTrash />
            </IconButton>
          )}
        </li>
      ))}
    </ul>
  );
}

interface WriteNoteProps {
  address: string;
  sending: string;
  /** Where somebody pointed, and where the comment goes without that. */
  place?: Place;
  target?: Place;
  ready: boolean;
  max: number;
  onDrop: () => void;
}

/** Writes a comment. On a phone it stays over the page while somebody points at an image. */
export function WriteNote({ address, sending, place, target, ready, max, onDrop }: WriteNoteProps) {
  const field = useRef<HTMLTextAreaElement>(null);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useHold(text !== '');
  useEffect(() => {
    if (ready) field.current?.focus({ preventScroll: true });
  }, [ready, place]);

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (busy || !text.trim()) return;
        setBusy(true);
        setError('');
        router.post(
          address,
          { sending, text, place: (target ?? null) as never },
          {
            preserveScroll: true,
            preserveState: true,
            onSuccess: () => {
              setText('');
              onDrop();
            },
            onError: (errors) => setError(errors.text ?? Object.values(errors)[0] ?? ''),
            onFinish: () => setBusy(false),
          },
        );
      }}
      className={`space-y-2 border-t border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 ${place ? 'max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-20 max-lg:shadow-[var(--shadow-lg)]' : ''}`}
    >
      {place && (
        <p className="flex items-center justify-between gap-2 text-xs">
          <span>{aboutPlace(place)}</span>
          <button type="button" className={`min-h-6 max-md:min-h-10 ${PLAIN_LINK}`} onClick={onDrop}>
            {t('core.form.cancel')}
          </button>
        </p>
      )}
      <textarea
        ref={field}
        aria-label={t('core.comments.new_label')}
        rows={2}
        maxLength={max}
        value={text}
        placeholder={t('core.reviews.write_comment')}
        onChange={(event) => setText(event.target.value)}
        className={`w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm ${FOCUS}`}
      />
      <Wrong text={error} />
      <Button type="submit" disabled={busy || !text.trim()}>
        {t('core.comments.send')}
      </Button>
    </form>
  );
}
