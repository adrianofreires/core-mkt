import { useEffect, useRef } from 'react';
import { usePage } from '@inertiajs/react';
import {
  IconButton,
  IconChevronLeft,
  IconChevronRight,
  IconDownload,
  IconX,
  formatDateTime,
  formatSize,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { LINK, MUTED } from '../records/look';
import { openPath, type Stored } from './files';
import { KindIcon } from './Files';

interface ViewerProps {
  files: Stored[];
  id: string;
  onOpen: (id: string) => void;
  onClose: () => void;
  /** Where the files are, when they are not of a record that has them. */
  at?: string;
}

/** A file over the page. What a browser cannot show safely is only downloaded. */
export function Viewer({ files, id, onOpen, onClose, at: place }: ViewerProps) {
  const { user } = usePage<SharedProps>().props;
  const box = useRef<HTMLDialogElement>(null);
  const at = files.findIndex((one) => one.id === id);
  const file = files.at(at);
  const gone = at < 0;
  useEffect(() => {
    const dialog = box.current;
    dialog?.showModal();

    return () => dialog?.close();
  }, []);
  useEffect(() => {
    if (gone) onClose(); // Someone deleted it meanwhile.
  }, [gone]);
  if (gone || !file) return null;

  const go = (by: number) => {
    const next = files[at + by];
    if (next) onOpen(next.id);
  };
  const kind = file.kind === 'link' ? undefined : t(`core.files.kind_${file.kind}`);
  const address = openPath(file.id, false, place);

  return (
    <dialog
      ref={box}
      aria-label={file.name}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onKeyDown={(event) => {
        // The keys of a video move the video.
        if (event.target instanceof HTMLMediaElement) return;
        const way = Number(event.key === 'ArrowRight') - Number(event.key === 'ArrowLeft');
        if (way) go(document.documentElement.dir === 'rtl' ? -way : way);
      }}
      className="m-0 h-dvh max-h-none w-screen max-w-none bg-[var(--surface-canvas)] text-[var(--text-primary)]"
    >
      <div className="flex h-full flex-col">
        <div className="flex items-center gap-2 border-b border-[var(--border-subtle)] bg-[var(--surface-base)] py-2 ps-4 pe-2">
          <div className="min-w-0 flex-1 text-start">
            <h2 className="truncate text-sm font-semibold">
              <bdi>{file.name}</bdi>
            </h2>
            <p className={`truncate text-xs tabular-nums ${MUTED}`}>
              {[kind, formatSize(file.size), file.by, formatDateTime(file.at, user.timeZone), file.from?.name]
                .filter(Boolean)
                .join(' · ')}
            </p>
          </div>
          <a href={openPath(file.id, true, place)} className={`inline-flex min-h-9 items-center gap-2 ${LINK}`}>
            <IconDownload />
            <span className="max-md:sr-only">{t('core.files.download')}</span>
          </a>
          <IconButton below label={t('core.files.close')} onClick={onClose}>
            <IconX />
          </IconButton>
        </div>
        <div className="flex min-h-0 flex-1 items-center justify-center gap-2 p-3 md:p-6">
          <IconButton
            label={t('core.files.previous')}
            disabled={at === 0}
            onClick={() => go(-1)}
            className={at === 0 ? 'invisible' : ''}
          >
            <IconChevronLeft className="size-5 rtl:rotate-180" />
          </IconButton>
          <div key={file.id} className="flex h-full min-w-0 flex-1 items-center justify-center">
            {!file.shows && (
              <div className="max-w-sm space-y-3 text-center text-sm">
                <KindIcon kind={file.kind} className={`mx-auto size-8 ${MUTED}`} />
                <p>{t('core.files.cannot_show')}</p>
              </div>
            )}
            {file.shows && file.kind === 'image' && (
              <img src={address} alt={file.name} className="max-h-full max-w-full rounded object-contain" />
            )}
            {file.shows && file.kind === 'pdf' && (
              <div className="flex h-full w-full max-w-5xl flex-col gap-2">
                <iframe
                  src={address}
                  title={file.name}
                  className="min-h-0 w-full flex-1 rounded border border-[var(--border-subtle)] bg-[var(--surface-base)]"
                />
                <a
                  href={address}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={`mx-auto w-fit text-xs underline underline-offset-4 ${MUTED}`}
                >
                  {t('core.files.new_tab')}
                </a>
              </div>
            )}
            {file.shows && file.kind === 'video' && (
              <video src={address} controls playsInline className="max-h-full max-w-full rounded" />
            )}
            {file.shows && file.kind === 'audio' && <audio src={address} controls className="w-full max-w-lg" />}
          </div>
          <IconButton
            label={t('core.files.next')}
            disabled={at === files.length - 1}
            onClick={() => go(1)}
            className={at === files.length - 1 ? 'invisible' : ''}
          >
            <IconChevronRight className="size-5 rtl:rotate-180" />
          </IconButton>
        </div>
        <p className={`pb-3 text-center text-xs tabular-nums ${MUTED}`}>
          {t('core.files.position', { at: at + 1, total: files.length })}
        </p>
      </div>
    </dialog>
  );
}
