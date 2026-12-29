import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, CheckboxField, TextAreaField, t } from '../../../../web/ui-kit';
import { plain, type Comment } from '../comments/talk';
import { FormDrawer } from '../FormDrawer';
import { useHold } from '../fresh';
import { MUTED } from '../look';
import { ContentsFields } from './ContentsFields';
import type { Review, Tray, Version } from './review';
import { heldOf, useItems } from './useItems';

interface VersionDrawerProps {
  address: string;
  review: Review;
  tray: Tray;
  /** The last one that somebody sent. */
  last?: Version;
  open: Comment[];
  onClose: () => void;
}

/** Sends a version. It starts with what the last one has, or with the draft that somebody kept. */
export function VersionDrawer({ address, review, tray, last, open, onClose }: VersionDrawerProps) {
  const draft = review.versions.find((one) => one.draft);
  const start = draft ?? last;
  const [first] = useState(() => (start?.items ?? []).map(heldOf));
  const items = useItems(tray, first);
  const [caption, setCaption] = useState(start?.caption ?? '');
  const [note, setNote] = useState(draft?.note ?? '');
  const [resolves, setResolves] = useState<string[]>([]);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  useHold(true);
  const same = items.list.length === first.length && items.list.every((one, at) => one === first[at]);
  const number = review.version + 1;

  const send = (now: boolean) => {
    if (items.busy || items.failed)
      return setError(t(items.busy ? 'core.reviews.still_sending' : 'core.reviews.some_failed'));
    router.post(
      `${address}/versions`,
      { contents: { items: items.sent, caption, note, resolves, send: now, seen: review.version } },
      {
        preserveScroll: true,
        preserveState: true,
        onStart: () => setBusy(true),
        onSuccess: onClose,
        onError: (errors) => setError(errors.contents ?? errors.conflict ?? Object.values(errors)[0]),
        onFinish: () => setBusy(false),
      },
    );
  };

  return (
    <FormDrawer
      title={t(last ? 'core.reviews.send_version' : 'core.reviews.send_first', { version: number })}
      submitLabel={t(last ? 'core.reviews.send_version' : 'core.reviews.send_first', { version: number })}
      processing={busy}
      dirty={!same || caption !== (start?.caption ?? '') || note !== (draft?.note ?? '')}
      onClose={onClose}
      onSubmit={() => send(true)}
      extra={
        <Button disabled={busy} onClick={() => send(false)}>
          {t('core.reviews.keep_draft')}
        </Button>
      }
    >
      {last && (
        <p className={`text-start text-sm ${MUTED}`}>{t('core.reviews.starts_with', { version: last.number })}</p>
      )}
      {last && open.length > 0 && (
        <fieldset className="space-y-2.5 rounded-md bg-[var(--surface-subtle)] p-4 text-start">
          <legend className="float-start mb-2.5 text-sm font-medium">{t('core.reviews.what_resolved')}</legend>
          <div className="clear-both space-y-2.5">
            {open.map((one) => (
              <CheckboxField
                key={one.id}
                label={`${one.number}. ${plain(one.text)}`}
                checked={resolves.includes(one.id)}
                onChange={(event) =>
                  setResolves(event.target.checked ? [...resolves, one.id] : resolves.filter((id) => id !== one.id))
                }
              />
            ))}
          </div>
          <p className={`text-xs ${MUTED}`}>{t('core.reviews.stays_open', { version: number })}</p>
        </fieldset>
      )}
      <ContentsFields
        tray={tray}
        items={items}
        caption={caption}
        error={error}
        onCaption={(text) => {
          setCaption(text);
          setError(undefined);
        }}
      />
      {last && (
        <TextAreaField
          label={t('core.reviews.note_label')}
          rows={2}
          maxLength={2000}
          value={note}
          onChange={(event) => setNote(event.target.value)}
        />
      )}
    </FormDrawer>
  );
}
