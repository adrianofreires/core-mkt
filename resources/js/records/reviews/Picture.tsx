import { createContext, useContext, useState } from 'react';
import { IconFileText, IconImage, IconMusic, IconVideo } from '../../../../web/ui-kit';
import { openPath } from '../../files/files';
import { MUTED } from '../look';
import type { Item } from './review';

export const FOCUS =
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]';
export const PLAIN_LINK = `rounded underline underline-offset-4 ${FOCUS}`;

/** Where a file opens or downloads. For a client, it is below the address of the record. */
export const FileAddress = createContext<(id: string, download?: boolean) => string>(openPath);
export const useAddress = () => useContext(FileAddress);

/** The small image of a file, or what it is when there is none. */
export function Small({ src, kind, className }: { src?: string; kind?: Item['kind']; className: string }) {
  const [broken, setBroken] = useState<string>();
  const Icon =
    kind === 'video' || kind === 'link'
      ? IconVideo
      : kind === 'audio'
        ? IconMusic
        : kind === 'pdf'
          ? IconFileText
          : IconImage;

  return (
    <span
      aria-hidden="true"
      className={`flex shrink-0 items-center justify-center overflow-hidden rounded border border-[var(--border-subtle)] bg-[var(--surface-subtle)] ${className}`}
    >
      {src && src !== broken ? (
        <img
          src={src}
          alt=""
          loading="lazy"
          draggable={false}
          onError={() => setBroken(src)}
          className="size-full object-contain"
        />
      ) : (
        <Icon className={`size-4 ${MUTED}`} />
      )}
    </span>
  );
}
