import { useEffect, useRef, useState } from 'react';
import { Avatar, Button, TalkField, t } from '../../../../web/ui-kit';
import { ACTION, Entry } from '../comments/Entry';
import { Answers, PATH, type Talking } from '../comments/Comments';
import type { Comment, Talk } from '../comments/talk';
import { MUTED } from '../look';
import { TONES } from '../RecordCell';
import { FOCUS, PLAIN_LINK } from './Picture';
import { threads, type Place, type Review, type Version } from './review';
import { Num } from './Stage';

interface NotesProps {
  talk: Talk;
  talking: Talking;
  review: Review;
  version: Version;
  active: string;
  /** Shows where a comment points. */
  onPick: (one: Comment) => void;
  showDone: boolean;
  onShowDone: (show: boolean) => void;
}

/** The comments about a version, and those that earlier ones left open. */
export function Notes({ talk, talking, review, version, active, onPick, showDone, onShowDone }: NotesProps) {
  const { roots, shared, send, setError, answer, lit, error, held, show, said } = talking;
  const locked = review.state === 'approved' || !!review.closed;
  const { here, before } = threads(roots, version.number);
  const done = here.filter(({ resolved }) => resolved);
  const shown = here.filter((one) => !one.resolved || showDone || one.id === active);
  const where = ({ place, version: from }: Comment) => {
    const at =
      place?.caption === true
        ? t('core.reviews.on_caption')
        : place?.slide !== undefined
          ? t('core.reviews.on_item', { number: place.slide + 1 })
          : t('core.reviews.on_whole');

    return from === review.version ? at : t('core.reviews.on_version', { place: at, version: from ?? 0 });
  };

  const line = (one: Comment) => (
    <li
      key={one.id}
      aria-current={active === one.id || undefined}
      className={`space-y-1 border-b border-[var(--border-subtle)] px-4 py-3 last:border-0 ${active === one.id ? 'bg-[var(--surface-subtle)]' : ''}`}
    >
      <Entry
        {...shared}
        one={one}
        lit={lit.includes(one.id)}
        locked={locked}
        badge={
          <button
            type="button"
            aria-label={t('core.reviews.see_place', { number: one.number ?? 0 })}
            onClick={() => onPick(one)}
            className={`rounded-full ${FOCUS}`}
          >
            <Num number={one.number} done={!!one.resolved} on={active === one.id} />
          </button>
        }
        about={where(one)}
        onAnswer={locked || one.resolved ? undefined : () => answer(one.id)}
        acts={
          <>
            {one.resolved && (
              <span className={`text-xs ${MUTED}`}>
                {t('core.reviews.resolved_by', { name: one.resolvedBy?.split(' ')[0] ?? '' })}
              </span>
            )}
            {!locked && (talk.resolves || one.author === talk.me) && (
              <button
                type="button"
                className={ACTION}
                onClick={() =>
                  void send('put', `${PATH}/${one.id}/resolved`, { resolved: !one.resolved }).then(setError)
                }
              >
                {t(one.resolved ? 'core.reviews.open_again' : 'core.reviews.resolve')}
              </button>
            )}
          </>
        }
      />
      <Answers talk={talk} talking={talking} root={one} locked={locked || !!one.resolved} />
    </li>
  );

  return (
    <>
      <p aria-live="polite" className="sr-only">
        {said}
      </p>
      {error && (
        <p role="alert" className={`px-4 pt-3 text-sm ${TONES.danger}`}>
          {error}
        </p>
      )}
      {talk.earlier > 0 && (
        <button
          type="button"
          onClick={talking.more}
          className={`min-h-11 w-full px-4 text-start text-sm hover:text-[var(--text-primary)] ${MUTED} ${FOCUS}`}
        >
          {t('core.comments.earlier', { count: talk.earlier })}
        </button>
      )}
      {before.length > 0 && (
        <>
          <h3 className="bg-[var(--surface-subtle)] px-4 py-2 text-xs font-medium">{t('core.reviews.still_open')}</h3>
          <ul>{before.map(line)}</ul>
        </>
      )}
      {before.length > 0 && here.length > 0 && (
        <h3 className="bg-[var(--surface-subtle)] px-4 py-2 text-xs font-medium">{t('core.reviews.in_this')}</h3>
      )}
      <ul>{shown.map(line)}</ul>
      {done.length > 0 && (
        <button
          type="button"
          onClick={() => onShowDone(!showDone)}
          className={`min-h-11 w-full px-4 text-start text-sm hover:text-[var(--text-primary)] ${MUTED} ${FOCUS}`}
        >
          {showDone ? t('core.reviews.hide_resolved') : t('core.reviews.show_resolved', { count: done.length })}
        </button>
      )}
      {before.length + here.length === 0 && (
        <p className={`px-4 py-6 text-sm ${MUTED}`}>{t('core.reviews.no_comments')}</p>
      )}
      {held.length > 0 && (
        <div className="p-4">
          <Button onClick={show}>
            {held.length === 1
              ? t('core.comments.new_from', { name: held[0].name.split(' ')[0] })
              : t('core.comments.new_many', { count: held.length })}
          </Button>
        </div>
      )}
    </>
  );
}

interface ComposerProps {
  talk: Talk;
  talking: Talking;
  version: number;
  place?: Place;
  /** The person chose the place, so they write next. */
  ready: boolean;
  onCancel: () => void;
  onSent: () => void;
}

/** Writes a comment about a version. On a phone it stays over the page while somebody points at an image. */
export function Composer({ talk, talking, version, place, ready, onCancel, onSent }: ComposerProps) {
  const { user, field, send, setBusy } = talking;
  const points = !!place?.caption || place?.x !== undefined;
  const box = useRef<HTMLDivElement>(null);
  const [times, setTimes] = useState(0);
  useEffect(() => {
    if (ready) setTimes((now) => now + 1);
  }, [ready]);

  return (
    <div
      ref={box}
      className={`space-y-2 border-t border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 ${points ? 'max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-20 max-lg:shadow-[var(--shadow-lg)]' : ''}`}
    >
      {points && (
        <p className="flex items-center justify-between gap-2 text-xs">
          <span>
            {place.caption
              ? t('core.reviews.about_caption')
              : t(
                  place.marks
                    ? 'core.reviews.about_drawing'
                    : place.w
                      ? 'core.reviews.about_area'
                      : 'core.reviews.about_point',
                  { number: (place.slide ?? 0) + 1 },
                )}
          </span>
          <button type="button" className={`min-h-6 max-md:min-h-10 ${PLAIN_LINK}`} onClick={onCancel}>
            {t('core.form.cancel')}
          </button>
        </p>
      )}
      <div className="flex items-start gap-3">
        <span className="pt-1.5 max-lg:hidden">
          <Avatar name={user.name} />
        </span>
        <div className="min-w-0 flex-1">
          <TalkField
            key={ready ? times : 0}
            {...field}
            id={`${talk.me}/${talk.key}/${talk.id}`}
            label={t('core.comments.new_label')}
            hint={t('core.comments.hint')}
            send={t('core.comments.send')}
            autoFocus={ready}
            onWriting={(now) => setBusy('new', now)}
            onSend={async (text) => {
              const wrong = await send('post', PATH, {
                key: talk.key,
                id: talk.id,
                root: '',
                text,
                at: { version, place: (place ?? null) as never },
              });
              if (!wrong) onSent();

              return wrong;
            }}
          />
        </div>
      </div>
    </div>
  );
}
