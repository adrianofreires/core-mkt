import { useRef, useState, type DragEvent } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconButton,
  IconDownload,
  IconEye,
  IconEyeOff,
  IconFileArchive,
  IconFileText,
  IconGrid,
  IconImage,
  IconLink,
  IconList,
  IconMore,
  IconMusic,
  IconPalette,
  IconPencil,
  IconTrash,
  IconUpload,
  IconVideo,
  IconX,
  Menu,
  ProgressBar,
  TextField,
  currentLocale,
  formatDateTime,
  formatSize,
  moduleText,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { useHold } from '../records/fresh';
import { CARD, H2, MUTED, WEB } from '../records/look';
import { Seen } from '../records/showing/Seen';
import {
  PATH,
  WHY,
  cancelSending,
  endingOf,
  openPath,
  recordOf,
  sendAgain,
  sendFiles,
  useSending,
  type FileKind,
  type Folder,
  type Sending,
  type Stored,
} from './files';
import { Viewer } from './Viewer';

const FOCUS = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
// The name covers its card, so that a click anywhere opens the file.
const COVER =
  'after:absolute after:inset-0 after:rounded-lg focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-[var(--accent-solid)]';
const ONLY = ['files', 'tabs', 'record', 'status', 'offer', 'errors'];

export function KindIcon({ kind, className = 'size-5' }: { kind: FileKind; className?: string }) {
  const Icon = {
    image: IconImage,
    pdf: IconFileText,
    video: IconVideo,
    media: IconVideo,
    audio: IconMusic,
    document: IconFileText,
    design: IconPalette,
    archive: IconFileArchive,
    link: IconLink,
  }[kind];

  return <Icon className={className} />;
}

function Face({ file, className }: { file: Stored; className: string }) {
  const [broken, setBroken] = useState<string>();
  if (file.thumbnail && file.thumbnail !== broken)
    return (
      <img
        src={file.thumbnail}
        alt=""
        loading="lazy"
        onError={() => setBroken(file.thumbnail)}
        className={`${className} object-cover`}
      />
    );

  return (
    <span className={`${className} flex items-center justify-center bg-[var(--surface-subtle)] ${MUTED}`}>
      <KindIcon kind={file.kind} />
    </span>
  );
}

const hostOf = (url = '') => {
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return '';
  }
};

interface FilesProps {
  folder: Folder;
  /** Inside a page with other things, and not alone in a tab. */
  compact?: boolean;
  /** Another thing to do with a file, such as creating a piece with it. */
  use?: { label: string; onSelect: (id: string) => void };
}

/** The files of a record, and of those inside it. */
export function Files({ folder, compact, use }: FilesProps) {
  const { user } = usePage<SharedProps>().props;
  const { files, keeps, stored } = folder;
  const [look, setLook] = useState<'grid' | 'list'>('grid');
  const [from, setFrom] = useState('');
  const [over, setOver] = useState(false);
  const [linking, setLinking] = useState(false);
  const [naming, setNaming] = useState<Stored>();
  const [open, setOpen] = useState<string>();
  const picker = useRef<HTMLInputElement>(null);
  const sending = useSending(recordOf(folder));
  const sends = keeps && stored;

  const known = new Set(sending.map(({ id }) => id));
  const list = files.filter((one) => !from || (one.from?.key ?? folder.key) === from);
  const busy = list.filter(({ id, state }) => state !== 'ready' && !known.has(id));
  const ready = list.filter(({ state }) => state === 'ready');
  const viewable = ready.filter(({ kind }) => kind !== 'link');
  const kinds = [...new Map(files.map((one) => [one.from?.key ?? folder.key, one.from?.many ?? folder.label]))];
  const inside = files.some((one) => one.from);

  const send = (chosen: FileList | null) => chosen?.length && sendFiles([...chosen], folder);
  // A text that somebody drags has no items of this kind.
  const hasFiles = (event: DragEvent) => [...event.dataTransfer.items].some(({ kind }) => kind === 'file');
  const target = sends
    ? {
        onDragOver: (event: DragEvent) => {
          if (!hasFiles(event)) return;
          event.preventDefault();
          setOver(true);
        },
        onDragLeave: (event: DragEvent) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOver(false);
        },
        onDrop: (event: DragEvent) => {
          if (!hasFiles(event)) return;
          event.preventDefault();
          setOver(false);
          send(event.dataTransfer.files);
        },
      }
    : {};
  const remove = (id: string) =>
    router.delete(`${PATH}/${id}`, { only: ONLY, preserveScroll: true, preserveState: true });

  const reveal = (id: string, shown: boolean) =>
    router.put(`${PATH}/${id}/shown`, { shown }, { only: ONLY, preserveScroll: true, preserveState: true });

  const title = (file: Stored, className: string) =>
    file.kind === 'link' ? (
      <a
        href={file.url}
        target="_blank"
        rel="noopener noreferrer"
        title={file.name}
        className={`${className} ${COVER}`}
      >
        <bdi>{file.name}</bdi>
      </a>
    ) : (
      <button type="button" title={file.name} onClick={() => setOpen(file.id)} className={`${className} ${COVER}`}>
        <bdi>{file.name}</bdi>
      </button>
    );
  const origin = (file: Stored) =>
    file.from && (
      <Link
        href={file.from.path}
        title={file.from.name}
        className={`relative z-10 block w-fit max-w-full truncate underline underline-offset-2 ${FOCUS}`}
      >
        {t('core.files.origin', { kind: moduleText(file.from.label), name: file.from.name })}
      </Link>
    );
  const size = (file: Stored) => (file.kind === 'link' ? hostOf(file.url) : formatSize(file.size));
  const day = (file: Stored) =>
    new Intl.DateTimeFormat(currentLocale(), { day: 'numeric', month: 'short', timeZone: user.timeZone }).format(
      new Date(file.at),
    );
  const more = (file: Stored) => {
    const choices = [
      ...(file.kind === 'link'
        ? []
        : [
            {
              id: 'download',
              label: t('core.files.download'),
              icon: <IconDownload />,
              onSelect: () => window.location.assign(openPath(file.id, true)),
            },
            ...(use
              ? [{ id: 'use', label: use.label, icon: <IconImage />, onSelect: () => use.onSelect(file.id) }]
              : []),
          ]),
      ...(folder.reveals && !file.from && !file.client && file.kind !== 'link'
        ? [
            {
              id: 'reveal',
              label: t(file.shown ? 'core.showing.file_hide' : 'core.showing.show'),
              icon: file.shown ? <IconEyeOff /> : <IconEye />,
              onSelect: () => reveal(file.id, !file.shown),
            },
          ]
        : []),
      ...(file.keeps
        ? [
            {
              id: 'rename',
              label: t('core.files.rename'),
              icon: <IconPencil />,
              onSelect: () => setNaming(file),
            },
            {
              id: 'delete',
              label: t('core.files.delete'),
              icon: <IconTrash />,
              onSelect: () => remove(file.id),
            },
          ]
        : []),
    ];

    return (
      choices.length > 0 && (
        <Menu
          label={t('core.files.actions', { name: file.name })}
          icon={<IconMore />}
          className="z-10"
          choices={choices}
        />
      )
    );
  };

  return (
    <section
      {...target}
      aria-label={t('core.files.title')}
      className={`relative flex flex-col gap-4 text-start ${compact ? `${CARD} p-5` : ''}`}
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 className={`${H2} me-auto`}>
          {t('core.files.title')}
          {compact && ready.length > 0 && (
            <span className={`ms-2 text-xs font-normal tabular-nums ${MUTED}`}>{ready.length}</span>
          )}
        </h2>
        {!compact && ready.length > 0 && (
          <IconButton
            label={t(look === 'grid' ? 'core.files.as_list' : 'core.files.as_grid')}
            onClick={() => setLook(look === 'grid' ? 'list' : 'grid')}
          >
            {look === 'grid' ? <IconList /> : <IconGrid />}
          </IconButton>
        )}
        {keeps && (
          <Button onClick={() => setLinking(true)}>
            <IconLink />
            {t('core.files.paste_link')}
          </Button>
        )}
        {sends && (
          <>
            <Button variant={compact ? 'secondary' : 'primary'} onClick={() => picker.current?.click()}>
              <IconUpload />
              {t('core.files.send')}
            </Button>
            <input
              ref={picker}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                send(event.target.files);
                event.target.value = '';
              }}
            />
          </>
        )}
      </div>

      {!stored && (
        <p className={`max-w-[65ch] text-sm ${MUTED}`}>
          {t('core.files.no_storage')} {keeps && t('core.files.no_storage_links')}
        </p>
      )}
      {sends && !folder.scanned && <p className={`max-w-[65ch] text-sm ${MUTED}`}>{t('core.files.only_images')}</p>}

      {inside && kinds.length > 1 && (
        <div role="group" aria-label={t('core.files.from')} className="flex flex-wrap gap-1.5">
          {[['', 'core.files.all'], ...kinds].map(([key, label]) => (
            <button
              key={key}
              type="button"
              aria-pressed={from === key}
              onClick={() => setFrom(key)}
              className={`min-h-8 rounded-md px-2.5 text-sm max-md:min-h-11 ${FOCUS} ${from === key ? 'bg-[var(--accent-soft)] font-medium' : `${MUTED} hover:bg-[var(--surface-subtle)]`}`}
            >
              {moduleText(label)}
            </button>
          ))}
        </div>
      )}

      {sending.length + busy.length > 0 && (
        <ul
          className={`divide-y divide-[var(--border-subtle)] ${compact ? 'rounded-md border border-[var(--border-subtle)]' : CARD}`}
        >
          {sending.map((one) => (
            <Upload key={one.key} one={one} />
          ))}
          {busy.map((file) => (
            <Pending key={file.id} file={file} scanned={folder.scanned} onDismiss={() => remove(file.id)} />
          ))}
        </ul>
      )}

      {ready.length + busy.length + sending.length === 0 && (stored || !keeps) && (
        <p
          className={`rounded-lg border border-dashed border-[var(--border-strong)] px-5 text-center text-sm ${compact ? 'py-6' : 'py-10'} ${MUTED}`}
        >
          {t(sends ? 'core.files.drop' : 'core.files.none')}
        </p>
      )}

      {ready.length > 0 && (look === 'grid' || compact) && (
        <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3">
          {ready.map((file) => (
            <li
              key={file.id}
              className="relative flex min-w-0 flex-col rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] hover:border-[var(--border-strong)]"
            >
              <Face file={file} className="aspect-[4/3] w-full rounded-t-[7px]" />
              <div className="flex flex-1 items-start gap-1 py-2 ps-3 pe-1">
                <div className={`min-w-0 flex-1 text-xs ${MUTED}`}>
                  {title(
                    file,
                    'line-clamp-2 w-full break-words text-start text-sm font-medium text-[var(--text-primary)]',
                  )}
                  <span className="block truncate tabular-nums">
                    {size(file)} · {day(file)}
                  </span>
                  {file.client && (
                    <span className="block break-words">{t('core.showing.from_client', { name: file.by })}</span>
                  )}
                  {origin(file)}
                  {file.signed && <span className="block">{t('core.files.signed_mark')}</span>}
                </div>
                {more(file)}
              </div>
              {file.shown && !file.client && (
                <div className="px-3 pb-3">
                  <Seen />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {ready.length > 0 && look === 'list' && !compact && (
        <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
          {ready.map((file) => (
            <li
              key={file.id}
              className="relative flex items-center gap-3 py-2 ps-3 pe-2 hover:bg-[var(--surface-subtle)]"
            >
              <Face file={file} className="size-10 shrink-0 rounded" />
              <div className={`min-w-0 flex-1 text-xs ${MUTED}`}>
                {title(file, 'block max-w-full truncate text-start text-sm font-medium text-[var(--text-primary)]')}
                {origin(file)}
                {file.signed && <span className="block">{t('core.files.signed_mark')}</span>}
                {file.shown && !file.client && <Seen />}
                <span className="tabular-nums md:hidden">{size(file)}</span>
              </div>
              <span className={`w-28 shrink-0 truncate text-end text-xs tabular-nums max-md:hidden ${MUTED}`}>
                {size(file)}
              </span>
              <span className={`w-44 shrink-0 truncate text-xs max-lg:hidden ${MUTED}`}>
                {file.by}
                <br />
                {formatDateTime(file.at, user.timeZone)}
              </span>
              {more(file)}
            </li>
          ))}
        </ul>
      )}
      {folder.more && <p className={`text-xs ${MUTED}`}>{t('core.files.older', { count: files.length })}</p>}

      {over && (
        <div className="pointer-events-none absolute -inset-2 z-20 flex items-center justify-center rounded-lg border-2 border-dashed border-[var(--accent-solid)] bg-[var(--surface-base)] text-sm font-medium">
          {t('core.files.drop_on')}
        </div>
      )}
      {linking && <LinkDialog folder={folder} onClose={() => setLinking(false)} />}
      {naming && <RenameDialog file={naming} onClose={() => setNaming(undefined)} />}
      {open && <Viewer files={viewable} id={open} onOpen={setOpen} onClose={() => setOpen(undefined)} />}
    </section>
  );
}

const LINE = 'flex items-center gap-3 px-4 py-3 text-sm';

export function Upload({ one }: { one: Sending }) {
  const { state, name, size, percent, message } = one;
  const wrong = state === 'lost' ? t('core.files.lost') : message;

  return (
    <li className={LINE}>
      <IconUpload className={`size-5 shrink-0 ${MUTED}`} />
      <div className="min-w-0 flex-1 space-y-1">
        <p className="truncate font-medium">
          <bdi>{name}</bdi>
        </p>
        {wrong ? (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {wrong}
          </p>
        ) : (
          <>
            <ProgressBar value={percent} label={t('core.files.sending_label', { name })} />
            <p className={`text-xs tabular-nums ${MUTED}`}>
              {state === 'waiting'
                ? t('core.files.waiting')
                : t('core.files.sending', { percent, size: formatSize(size) })}
            </p>
          </>
        )}
      </div>
      {state === 'lost' && <Button onClick={() => sendAgain(one)}>{t('core.files.retry')}</Button>}
      <IconButton label={t(wrong ? 'core.files.dismiss' : 'core.files.cancel')} onClick={() => cancelSending(one)}>
        <IconX />
      </IconButton>
    </li>
  );
}

export function Pending({ file, scanned, onDismiss }: { file: Stored; scanned: boolean; onDismiss?: () => void }) {
  const wrong =
    file.state === 'refused'
      ? t(WHY[file.why ?? 'unsure'])
      : file.state === 'sending'
        ? t('core.files.unfinished')
        : undefined;

  return (
    <li className={LINE}>
      <KindIcon kind={file.kind} className={`size-5 shrink-0 ${MUTED}`} />
      <div className="min-w-0 flex-1 space-y-1">
        <p className="truncate font-medium">
          <bdi>{file.name}</bdi>
        </p>
        <p role="status" className={`text-xs ${wrong ? 'text-[var(--status-danger)]' : MUTED}`}>
          {wrong ?? t(scanned ? 'core.files.checking' : 'core.files.checking_image')}
        </p>
      </div>
      {wrong && file.keeps && onDismiss && (
        <IconButton label={t('core.files.dismiss')} onClick={onDismiss}>
          <IconX />
        </IconButton>
      )}
    </li>
  );
}

function LinkDialog({ folder, onClose }: { folder: Folder; onClose: () => void }) {
  const [url, setUrl] = useState('');
  const [name, setName] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  useHold(true);

  return (
    <Dialog title={t('core.files.paste_link')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          router.post(
            `${PATH}/links`,
            { key: folder.key, id: folder.id, url: url.trim(), name: name.trim() },
            {
              only: ONLY,
              preserveScroll: true,
              preserveState: true,
              onStart: () => setBusy(true),
              onSuccess: onClose,
              onError: (errors) => setError(errors.url ?? Object.values(errors)[0]),
              onFinish: () => setBusy(false),
            },
          );
        }}
      >
        <TextField
          label={t('core.files.link_address')}
          type="url"
          placeholder={WEB}
          value={url}
          error={error}
          onChange={(event) => setUrl(event.target.value)}
        />
        <TextField
          label={t('core.files.link_name')}
          placeholder={t('core.files.link_example')}
          value={name}
          maxLength={200}
          onChange={(event) => setName(event.target.value)}
        />
        <p className={`text-xs ${MUTED}`}>{t('core.files.link_help')}</p>
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={busy}>
            {t('core.files.link_save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function RenameDialog({ file, onClose }: { file: Stored; onClose: () => void }) {
  const length = file.kind === 'link' ? 0 : endingOf(file.name).length + 1;
  const ending = length > 1 ? file.name.slice(-length) : '';
  const [name, setName] = useState(ending ? file.name.slice(0, -length) : file.name);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  useHold(true);

  return (
    <Dialog title={t('core.files.rename')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          router.put(
            `${PATH}/${file.id}`,
            { name: name.trim() + ending },
            {
              only: ONLY,
              preserveScroll: true,
              preserveState: true,
              onStart: () => setBusy(true),
              onSuccess: onClose,
              onError: (errors) => setError(errors.name ?? Object.values(errors)[0]),
              onFinish: () => setBusy(false),
            },
          );
        }}
      >
        <TextField
          label={t('core.files.name')}
          value={name}
          maxLength={200 - ending.length}
          error={error}
          hint={ending ? t('core.files.ending', { ending }) : undefined}
          onChange={(event) => setName(event.target.value)}
        />
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={busy || !name.trim()}>
            {t('core.records.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
