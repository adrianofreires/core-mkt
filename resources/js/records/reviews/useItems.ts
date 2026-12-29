import { useEffect, useRef, useState } from 'react';
import { t, videoOf } from '../../../../web/ui-kit';
import { PATH, Refusal, endingOf, forget, refusal, sendOne } from '../../files/files';
import type { Item, Tray } from './review';

/** A file or a video that somebody puts in a version. */
export interface Held {
  key: string;
  /** The ID that the server gave to the file. */
  file?: string;
  url?: string;
  name: string;
  kind: Item['kind'];
  thumbnail?: string;
  state: 'ready' | 'waiting' | 'sending' | 'lost' | 'refused';
  percent: number;
  message?: string;
  /** Its bytes, while the server does not have them. */
  source?: File;
}

export interface Items {
  list: Held[];
  add: (files: File[]) => void;
  /** Adds a video of another site, or says that the address is of none. */
  join: (address: string) => boolean;
  move: (from: number, to: number) => void;
  remove: (key: string) => void;
  again: (key: string) => void;
  /** Something is still on its way, or did not arrive. */
  busy: boolean;
  failed: boolean;
  sent: { file?: string; url?: string }[];
}

const AT_ONCE = 3;
const SMALL = 96;
const KINDS: Record<string, Item['kind']> = {
  mp4: 'video',
  mov: 'video',
  webm: 'video',
  mp3: 'audio',
  wav: 'audio',
  pdf: 'pdf',
};
let made = 0;

/** A small image of a file that is still here. It is written as text, because the page may show no other kind. */
async function small(file: File): Promise<string | undefined> {
  try {
    const image = await createImageBitmap(file);
    const scale = Math.min(1, SMALL / Math.max(image.width, image.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(image.width * scale));
    canvas.height = Math.max(1, Math.round(image.height * scale));
    canvas.getContext('2d')?.drawImage(image, 0, 0, canvas.width, canvas.height);
    image.close();

    return canvas.toDataURL('image/webp', 0.8);
  } catch {
    return undefined; // It is not an image, or not one that this browser reads.
  }
}

export const heldOf = ({ id, name, kind, thumbnail, url, state }: Item): Held => ({
  key: `${id}-${made++}`,
  ...(url ? { url } : { file: id }),
  name,
  kind,
  thumbnail,
  state: state === 'refused' || state === 'gone' ? 'refused' : 'ready',
  message: state === 'refused' || state === 'gone' ? t('core.reviews.item_gone') : undefined,
  percent: 100,
});

/** The files and the videos of a version while somebody puts it together. The files go to the server at once. */
export function useItems(tray: Tray, first: Held[]): Items {
  const [list, setList] = useState(first);
  const now = useRef(list);
  const stops = useRef(new Map<string, AbortController>());
  const set = (next: Held[]) => {
    now.current = next;
    setList(next);
  };
  const change = (key: string, to: Partial<Held>) =>
    set(now.current.map((one) => (one.key === key ? { ...one, ...to } : one)));
  useEffect(() => {
    const all = stops.current;

    return () => all.forEach((stop) => stop.abort());
  }, []);

  const advance = () => {
    const going = now.current.filter(({ state }) => state === 'sending').length;
    for (const one of now.current.filter(({ state }) => state === 'waiting').slice(0, Math.max(0, AT_ONCE - going))) {
      const stop = new AbortController();
      stops.current.set(one.key, stop);
      change(one.key, { state: 'sending', percent: 0 });
      sendOne(one.source!, tray, stop.signal, (percent) => {
        if (now.current.find(({ key }) => key === one.key)?.percent !== percent) change(one.key, { percent });
      })
        .then((file) => change(one.key, { file, state: 'ready', percent: 100, source: undefined }))
        .catch((error: unknown) => {
          if (stop.signal.aborted) return;
          change(
            one.key,
            error instanceof Refusal
              ? { state: 'refused', message: error.message }
              : { state: 'lost', message: undefined },
          );
        })
        .finally(() => {
          stops.current.delete(one.key);
          if (!stop.signal.aborted) advance();
        });
    }
  };

  return {
    list,
    add: (files) => {
      const added = files.slice(0, Math.max(0, tray.most - now.current.length)).map((file): Held => {
        const message = refusal(file, tray);

        return {
          key: `new-${made++}`,
          name: file.name,
          kind: KINDS[endingOf(file.name)] ?? (file.type.startsWith('image/') ? 'image' : 'file'),
          state: message ? 'refused' : 'waiting',
          message,
          percent: 0,
          source: message ? undefined : file,
        };
      });
      set([...now.current, ...added]);
      for (const { key, source, kind } of added) {
        if (source && kind === 'image') void small(source).then((thumbnail) => thumbnail && change(key, { thumbnail }));
      }
      advance();
    },
    join: (address) => {
      const video = videoOf(address);
      if (!video) return false;
      set([
        ...now.current,
        {
          key: `new-${made++}`,
          url: video.url,
          name: t(video.site === 'vimeo' ? 'core.reviews.on_vimeo' : 'core.reviews.on_youtube'),
          kind: 'link',
          state: 'ready',
          percent: 100,
        },
      ]);

      return true;
    },
    move: (from, to) => {
      const next = [...now.current];
      next.splice(to, 0, ...next.splice(from, 1));
      set(next);
    },
    remove: (key) => {
      const one = now.current.find((held) => held.key === key);
      stops.current.get(key)?.abort();
      // One of an earlier version stays there.
      if (key.startsWith('new-') && one?.file) void forget(one.file);
      set(now.current.filter((held) => held.key !== key));
      advance();
    },
    again: (key) => {
      change(key, { state: 'waiting', percent: 0 });
      advance();
    },
    busy: list.some(({ state }) => state === 'waiting' || state === 'sending'),
    failed: list.some(({ state }) => state === 'lost' || state === 'refused'),
    sent: list.map(({ file, url }) => (url ? { url } : { file })),
  };
}

/** Puts a copy of a file that the person sees where a new version takes it from. */
export async function copyFile(id: string): Promise<Held> {
  const answer = await fetch(`${PATH}/${id}/copies`, {
    method: 'POST',
    headers: { Accept: 'application/json' },
    redirect: 'manual',
  });
  const said = (await answer.json().catch(() => undefined)) as
    | { id?: string; name?: string; kind?: Item['kind']; thumbnail?: string; message?: string }
    | undefined;
  if (!answer.ok || !said?.id) throw new Refusal(said?.message ?? t('core.reviews.copy_failed'));

  return {
    key: `new-${made++}`,
    file: said.id,
    name: said.name ?? '',
    kind: said.kind && ['image', 'video', 'audio', 'pdf'].includes(said.kind) ? said.kind : 'file',
    thumbnail: said.thumbnail,
    state: 'ready',
    percent: 100,
  };
}
