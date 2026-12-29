import { useRef } from 'react';
import { usePage } from '@inertiajs/react';
import { Button, IconDownload, IconUpload, currentLocale, formatSize, t } from '../../../web/ui-kit';
import { KindIcon, Pending, Upload } from '../files/Files';
import { openPath, recordOf, sendFiles, useSending, type Folder, type Stored } from '../files/files';
import type { PortalProps } from '../layouts/PortalLayout';
import { stamp } from '../records/comments/talk';
import { CARD, H2, MUTED } from '../records/look';

export type PortalFolder = Required<Pick<Folder, 'key' | 'id' | 'at' | 'accepts' | 'limit' | 'scanned'>> & {
  files: Stored[];
  sends: boolean;
};

/** The files that the agency showed, and those that the client sent. Here nobody opens them in the page. */
export function PortalFiles({ folder }: { folder: PortalFolder }) {
  const { user, agency, portal } = usePage<PortalProps>().props;
  const picker = useRef<HTMLInputElement>(null);
  const sending = useSending(recordOf(folder));
  const known = new Set(sending.map(({ id }) => id));
  const busy = folder.files.filter(({ id, state }) => state !== 'ready' && !known.has(id));
  const ready = folder.files.filter(({ state }) => state === 'ready');

  return (
    <section aria-label={t('core.files.title')} className={`${CARD} space-y-3 p-5`}>
      <div className="flex flex-wrap items-center gap-3">
        <h2 className={`flex-1 ${H2}`}>{t('core.files.title')}</h2>
        {folder.sends && (
          <>
            <Button disabled={portal.preview} onClick={() => picker.current?.click()}>
              <IconUpload />
              {t('core.portal.send_file')}
            </Button>
            <input
              ref={picker}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                if (event.target.files?.length) sendFiles([...event.target.files], folder);
                event.target.value = '';
              }}
            />
          </>
        )}
      </div>
      {folder.sends && !folder.scanned && <p className={`text-sm ${MUTED}`}>{t('core.portal.only_images')}</p>}
      {sending.length + busy.length > 0 && (
        <ul className="divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-subtle)]">
          {sending.map((one) => (
            <Upload key={one.key} one={one} />
          ))}
          {busy.map((file) => (
            <Pending key={file.id} file={file} scanned={folder.scanned} />
          ))}
        </ul>
      )}
      {ready.length > 0 ? (
        <ul className="divide-y divide-[var(--border-subtle)]">
          {ready.map((file) => (
            <li key={file.id} className="flex min-h-14 items-center gap-3 py-2.5">
              {file.thumbnail ? (
                <img src={file.thumbnail} alt="" loading="lazy" className="size-10 shrink-0 rounded object-cover" />
              ) : (
                <KindIcon kind={file.kind} className={`size-5 shrink-0 ${MUTED}`} />
              )}
              <div className="min-w-0 flex-1">
                <p className="text-sm font-medium break-words">
                  <bdi>{file.name}</bdi>
                </p>
                <p className={`flex flex-wrap gap-x-2 text-xs tabular-nums ${MUTED}`}>
                  <span>{formatSize(file.size)}</span>
                  <span>
                    {file.by || t(file.client ? 'core.showing.someone' : 'core.showing.team', { agency: agency.name })}
                  </span>
                  <time dateTime={file.at}>{stamp(file.at, user.timeZone, currentLocale())}</time>
                </p>
              </div>
              <a
                href={openPath(file.id, true, folder.at)}
                aria-label={t('core.portal.download', { name: file.name })}
                title={t('core.files.download')}
                className="inline-flex size-11 shrink-0 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
              >
                <IconDownload />
              </a>
            </li>
          ))}
        </ul>
      ) : (
        sending.length + busy.length === 0 && <p className={`text-sm ${MUTED}`}>{t('core.portal.no_files')}</p>
      )}
    </section>
  );
}
