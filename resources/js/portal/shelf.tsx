import { useState } from 'react';
import { Link, usePage } from '@inertiajs/react';
import { IconDownload, currentLocale, formatSize, moduleText, t } from '../../../web/ui-kit';
import { KindIcon } from '../files/Files';
import type { Stored } from '../files/files';
import type { PortalProps } from '../layouts/PortalLayout';
import { stamp } from '../records/comments/talk';
import { CARD, MUTED } from '../records/look';

// Every file that the client sees, as handlers/portal/files.go sends them.

export interface Shelved extends Stored {
  /** Where the browser gets it. */
  open: string;
  /** The name of the record that has it, and its page. */
  of: string;
  page: string;
  source: string;
  mark?: 'turn' | 'waits' | 'changes' | 'approved' | 'old';
}

/** Where files come from: a kind of record, or the brand. */
export interface Source {
  value: string;
  name: string;
  one: string;
  texts?: string;
}

function markOf(mark: Shelved['mark'], source: Source) {
  if (mark === 'approved') return moduleText(`${source.texts}portal_approved`);
  if (mark === 'changes') return t('core.reviews.theirs_changes');
  if (mark === 'turn') return t('core.reviews.theirs_waits_you');
  if (mark === 'waits') return t('core.portal_files.mark_waits');
  if (mark === 'old') return t('core.portal_files.mark_old');
}

function Face({ file }: { file: Shelved }) {
  const [broken, setBroken] = useState<string>();
  if (file.thumbnail && file.thumbnail !== broken)
    return (
      <img
        src={file.thumbnail}
        alt=""
        loading="lazy"
        onError={() => setBroken(file.thumbnail)}
        className="size-11 shrink-0 rounded-md object-cover"
      />
    );

  return (
    <span
      className={`flex size-11 shrink-0 items-center justify-center rounded-md bg-[var(--surface-subtle)] ${MUTED}`}
    >
      <KindIcon kind={file.kind} />
    </span>
  );
}

/** Files with where each one is from. */
export function Shelf({ list, sources }: { list: Shelved[]; sources: Source[] }) {
  const { user, agency } = usePage<PortalProps>().props;

  return (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {list.map((file) => {
        const source = sources.find(({ value }) => value === file.source);
        const about = source && [moduleText(source.one), markOf(file.mark, source)].filter(Boolean).join(' · ');

        return (
          <li key={file.id} className="flex items-center gap-3 py-3 ps-4 pe-2 sm:gap-4">
            <Face file={file} />
            <div className="min-w-0 flex-1 text-sm lg:flex lg:items-center lg:gap-6">
              <div className="min-w-0 lg:flex-1">
                <p className="font-medium break-words">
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
              <p className="max-lg:mt-1 lg:w-64">
                <Link href={file.page} className="break-words underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]">
                  <bdi>{file.of}</bdi>
                </Link>
                <span className={`block text-xs ${MUTED}`}>{about}</span>
              </p>
            </div>
            <a
              href={file.open}
              aria-label={t('core.portal.download', { name: file.name })}
              title={t('core.files.download')}
              className="inline-flex size-11 shrink-0 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <IconDownload />
            </a>
          </li>
        );
      })}
    </ul>
  );
}
