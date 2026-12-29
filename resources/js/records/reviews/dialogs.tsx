import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Dialog, IconCheck, IconDownload, TextAreaField, t } from '../../../../web/ui-kit';
import { openPath } from '../../files/files';
import { plain, type Comment } from '../comments/talk';
import { MUTED } from '../look';
import { optionText, type Option } from '../types';
import { FOCUS, PLAIN_LINK } from './Picture';
import { nameOf, type Review, type Version } from './review';

export interface Asked {
  address: string;
  review: Review;
  onClose: () => void;
}

/** Sends a decision about the version that the person saw. */
export function decide(
  { address, review }: Pick<Asked, 'address' | 'review'>,
  body: { decision: 'approve' | 'change' | 'reopen'; reasons?: string[]; message?: string },
  then: { onError: (text: string) => void; onSuccess?: () => void; onFinish?: () => void },
) {
  router.post(
    `${address}/decisions`,
    { reasons: [], message: '', ...body, seen: review.version },
    {
      preserveScroll: true,
      preserveState: true,
      onSuccess: then.onSuccess,
      onError: (errors) => then.onError(Object.values(errors)[0] ?? ''),
      onFinish: then.onFinish,
    },
  );
}

export const Wrong = ({ text }: { text: string }) =>
  text && (
    <p role="alert" className="text-xs text-[var(--status-danger)]">
      {text}
    </p>
  );

/** Asks before an approval that leaves comments open. */
export function ApproveDialog({ open, ...asked }: Asked & { open: Comment[] }) {
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={t('core.reviews.approve_question')} onClose={asked.onClose}>
      <p className="text-sm">{t('core.reviews.approve_open', { count: open.length })}</p>
      <ul className="max-h-48 list-disc space-y-1 overflow-y-auto ps-5 text-sm">
        {open.map((one) => (
          <li key={one.id} className="break-words">
            {plain(one.text)}
          </li>
        ))}
      </ul>
      <Wrong text={error} />
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={asked.onClose}>
          {t('core.records.go_back')}
        </Button>
        <Button
          variant="primary"
          disabled={busy}
          onClick={() => {
            setBusy(true);
            decide(
              asked,
              { decision: 'approve' },
              { onError: setError, onSuccess: asked.onClose, onFinish: () => setBusy(false) },
            );
          }}
        >
          {t('core.reviews.approve_anyway')}
        </Button>
      </div>
    </Dialog>
  );
}

export function ReopenDialog(asked: Asked) {
  const [error, setError] = useState('');

  return (
    <Dialog title={t('core.reviews.reopen_question')} onClose={asked.onClose}>
      <p className="text-sm">
        {t(asked.review.state === 'approved' ? 'core.reviews.reopen_help' : 'core.reviews.reopen_change', {
          version: asked.review.version,
        })}
      </p>
      <Wrong text={error} />
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={asked.onClose}>
          {t('core.records.go_back')}
        </Button>
        <Button
          variant="primary"
          onClick={() => decide(asked, { decision: 'reopen' }, { onError: setError, onSuccess: asked.onClose })}
        >
          {t('core.reviews.reopen')}
        </Button>
      </div>
    </Dialog>
  );
}

interface ReasonsProps {
  all: Option[];
  picked: string[];
  onPick: (picked: string[]) => void;
}

export function Reasons({ all, picked, onPick }: ReasonsProps) {
  return (
    <div className="flex flex-wrap gap-2">
      {all.map((one) => {
        const on = picked.includes(one.value);

        return (
          <button
            key={one.value}
            type="button"
            aria-pressed={on}
            onClick={() => onPick(on ? picked.filter((value) => value !== one.value) : [...picked, one.value])}
            className={`inline-flex min-h-9 items-center gap-1.5 rounded-md border px-3 text-sm max-md:min-h-11 ${FOCUS} ${on ? 'border-[var(--accent-solid)] bg-[var(--accent-soft)] font-medium' : 'border-[var(--border-strong)]'}`}
          >
            {on && <IconCheck className="size-3.5" />}
            {optionText(one)}
          </button>
        );
      })}
    </div>
  );
}

/** Asks for another version: why, and what to change, unless the person already wrote it in the comments. */
export function ChangeDialog({ mine, ...asked }: Asked & { mine: number }) {
  const reasons = asked.review.reasons ?? [];
  const [picked, setPicked] = useState<string[]>([]);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={t('core.reviews.ask_change')} onClose={asked.onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (reasons.length && !picked.length) return setError(t('core.reviews.no_reason'));
          if (!mine && !text.trim()) return setError(t('core.reviews.say_what'));
          setBusy(true);
          decide(
            asked,
            { decision: 'change', reasons: picked, message: text },
            { onError: setError, onSuccess: asked.onClose, onFinish: () => setBusy(false) },
          );
        }}
      >
        {reasons.length > 0 && (
          <fieldset>
            <legend className="mb-2 text-sm font-medium">{t('core.reviews.why')}</legend>
            <Reasons
              all={reasons}
              picked={picked}
              onPick={(next) => {
                setPicked(next);
                setError('');
              }}
            />
          </fieldset>
        )}
        <TextAreaField
          label={t(mine ? 'core.reviews.message_optional' : 'core.reviews.message')}
          rows={3}
          maxLength={2000}
          value={text}
          hint={mine ? t('core.reviews.message_help', { count: mine }) : undefined}
          onChange={(event) => {
            setText(event.target.value);
            setError('');
          }}
        />
        <Wrong text={error} />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={asked.onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button variant="primary" type="submit" disabled={busy}>
            {t('core.reviews.ask_change')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

/** The files of the approved version. They come from the storage, one by one. */
export function DownloadDialog({ version, name, onClose }: { version: Version; name: string; onClose: () => void }) {
  const caption = () => {
    const address = URL.createObjectURL(new Blob([version.caption], { type: 'text/plain;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = address;
    link.download = `${name}.txt`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(address), 1000);
  };
  const line = 'flex min-h-11 items-center gap-3 text-sm';

  return (
    <Dialog title={t('core.reviews.download')} onClose={onClose}>
      <ul className="divide-y divide-[var(--border-subtle)]">
        {version.items.map((item, at) => (
          <li key={`${item.id}-${at}`} className={line}>
            <span className={`w-4 text-xs tabular-nums ${MUTED}`}>{at + 1}</span>
            <bdi className="min-w-0 flex-1 truncate">{nameOf(item)}</bdi>
            {item.kind === 'link' ? (
              <a href={item.url} target="_blank" rel="noopener noreferrer" className={PLAIN_LINK}>
                {t('core.reviews.video_open')}
              </a>
            ) : (
              <a href={openPath(item.id, true)} className={`inline-flex items-center gap-1.5 ${PLAIN_LINK}`}>
                <IconDownload className="size-4" />
                {t('core.files.download')}
              </a>
            )}
          </li>
        ))}
        {version.caption && (
          <li className={line}>
            <span className="w-4" />
            <span className="min-w-0 flex-1">{t('core.reviews.caption')}</span>
            <button type="button" onClick={caption} className={`inline-flex items-center gap-1.5 ${PLAIN_LINK}`}>
              <IconDownload className="size-4" />
              {t('core.files.download')}
            </button>
          </li>
        )}
      </ul>
      <div className="flex justify-end">
        <Button onClick={onClose}>{t('core.files.close')}</Button>
      </div>
    </Dialog>
  );
}
