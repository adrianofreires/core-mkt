import { useRef, useState } from 'react';
import {
  Button,
  IconButton,
  IconChevronDown,
  IconChevronUp,
  IconLink,
  IconUpload,
  IconX,
  ProgressBar,
  TextAreaField,
  TextField,
  t,
} from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { Small } from './Picture';
import type { Tray } from './review';
import type { Items } from './useItems';

interface ContentsFieldsProps {
  tray: Tray;
  items: Items;
  caption: string;
  onCaption: (text: string) => void;
  error?: string;
}

/** The files of a version, in the order of the post, and its text. */
export function ContentsFields({ tray, items, caption, onCaption, error }: ContentsFieldsProps) {
  const { list } = items;
  const picker = useRef<HTMLInputElement>(null);
  const [link, setLink] = useState<string>();
  const [wrong, setWrong] = useState('');
  const full = list.length >= tray.most;
  const join = () => {
    if (items.join(link ?? '')) setLink(undefined);
    else setWrong(t('core.reviews.bad_video'));
  };

  return (
    <>
      <div className="space-y-2 text-start">
        <p className="text-sm font-medium">{t('core.reviews.files')}</p>
        {list.length > 0 && (
          <ol className="divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-subtle)]">
            {list.map((one, at) => (
              <li key={one.key} className="flex items-center gap-3 py-2 ps-3 pe-1">
                <span className={`w-4 text-xs tabular-nums ${MUTED}`}>{at + 1}</span>
                <Small src={one.thumbnail} kind={one.kind} className="h-12 w-10" />
                <span className="min-w-0 flex-1 text-sm">
                  <bdi className="block truncate">{one.name}</bdi>
                  {one.url && <bdi className={`block truncate text-xs ${MUTED}`}>{one.url}</bdi>}
                  {(one.state === 'waiting' || one.state === 'sending') && (
                    <ProgressBar value={one.percent} label={t('core.files.sending_label', { name: one.name })} />
                  )}
                  {(one.state === 'lost' || one.state === 'refused') && (
                    <span role="alert" className="block text-xs text-[var(--status-danger)]">
                      {one.message ?? t('core.files.lost')}
                    </span>
                  )}
                </span>
                {one.state === 'lost' && <Button onClick={() => items.again(one.key)}>{t('core.files.retry')}</Button>}
                {at > 0 && (
                  <IconButton
                    label={t('core.reviews.move_up', { name: one.name })}
                    onClick={() => items.move(at, at - 1)}
                  >
                    <IconChevronUp />
                  </IconButton>
                )}
                {at < list.length - 1 && (
                  <IconButton
                    label={t('core.reviews.move_down', { name: one.name })}
                    onClick={() => items.move(at, at + 1)}
                  >
                    <IconChevronDown />
                  </IconButton>
                )}
                <IconButton
                  label={t('core.reviews.take_out', { name: one.name })}
                  onClick={() => items.remove(one.key)}
                >
                  <IconX />
                </IconButton>
              </li>
            ))}
          </ol>
        )}
        <div
          onDragOver={(event) => event.preventDefault()}
          onDrop={(event) => {
            event.preventDefault();
            if (tray.stored) items.add([...event.dataTransfer.files]);
          }}
          className="flex flex-wrap items-center gap-3 rounded-md border border-dashed border-[var(--border-strong)] p-3"
        >
          {tray.stored && (
            <>
              <Button disabled={full} onClick={() => picker.current?.click()}>
                <IconUpload />
                {t(list.length ? 'core.reviews.add_files' : 'core.reviews.choose_files')}
              </Button>
              <input
                ref={picker}
                type="file"
                multiple
                hidden
                accept={tray.accepts.map((ending) => `.${ending}`).join(',')}
                onChange={(event) => {
                  items.add([...(event.target.files ?? [])]);
                  event.target.value = '';
                }}
              />
            </>
          )}
          <Button
            variant="ghost"
            disabled={full}
            onClick={() => {
              setLink('');
              setWrong('');
            }}
          >
            <IconLink />
            {t('core.reviews.paste_video')}
          </Button>
          <span className={`text-xs ${MUTED}`}>
            {full
              ? t('core.reviews.too_many', { max: tray.most })
              : t(tray.stored ? 'core.reviews.files_help' : 'core.files.no_storage')}
          </span>
          {tray.stored && !tray.scanned && <span className={`text-xs ${MUTED}`}>{t('core.files.only_images')}</span>}
        </div>
        {link !== undefined && (
          <div className="space-y-2 rounded-md bg-[var(--surface-subtle)] p-3">
            <TextField
              label={t('core.reviews.video_address')}
              type="url"
              dir="ltr"
              autoFocus
              value={link}
              error={wrong}
              hint={t('core.reviews.video_help')}
              onChange={(event) => {
                setLink(event.target.value);
                setWrong('');
              }}
              onKeyDown={(event) => {
                if (event.key !== 'Enter') return;
                event.preventDefault();
                join();
              }}
            />
            <div className="flex gap-2">
              <Button onClick={join}>{t('core.reviews.add_video')}</Button>
              <Button variant="ghost" onClick={() => setLink(undefined)}>
                {t('core.form.cancel')}
              </Button>
            </div>
          </div>
        )}
        {error && (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {error}
          </p>
        )}
      </div>
      <TextAreaField
        label={t('core.reviews.caption_label')}
        hint={t('core.reviews.caption_help')}
        rows={5}
        value={caption}
        onChange={(event) => onCaption(event.target.value)}
      />
    </>
  );
}
