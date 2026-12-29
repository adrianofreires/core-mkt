import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { t } from '../../../web/ui-kit';
import { Refusal, forget, refusal, sendOne, type Folder, type Stored } from '../files/files';
import { dataOf, formatOf, type Brand, type Section, type Sections } from './brand';

/** Sends a part of a brand, with the revision that the person saw when they opened the form. */
export function useChange<Part extends Section>(brand: Brand, section: Part, onDone: () => void) {
  const [seen] = useState(brand);
  const [processing, setProcessing] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const save = (content: Sections[Part], custom?: Record<string, string[]>) =>
    router.put(
      `${seen.path}/${section}`,
      { content: content as never, revision: seen.revisions[section], ...(custom && { custom }) },
      {
        preserveScroll: true,
        preserveState: true,
        onStart: () => setProcessing(true),
        onFinish: () => setProcessing(false),
        onError: setErrors,
        onSuccess: onDone,
      },
    );

  return { seen, save, processing, errors };
}

/** A file of a form: one that the brand has, or one on its way. */
export interface Piece {
  key: string;
  /** What the server gave, once the file arrived. */
  id?: string;
  name: string;
  size: number;
  percent: number;
  /** An address that shows it. */
  picture?: string;
}

const PREVIEW = 20 << 20;
let next = 0;

/** The files of a form. Whatever the person sent goes away when they close it without saving. */
export function usePieces(folder: Folder, first: Stored[], kinds: string[], kindsText: string) {
  const [pieces, setPieces] = useState<Piece[]>(() =>
    first.map(({ id, name, size, thumbnail }) => ({ key: id, id, name, size, percent: 100, picture: thumbnail })),
  );
  const [error, setError] = useState('');
  const made = useRef(new Set<string>());
  const stops = useRef(new Map<string, AbortController>());
  useEffect(
    () => () => {
      stops.current.forEach((one) => one.abort());
      made.current.forEach((id) => void forget(id));
    },
    [],
  );

  const change = (key: string, to: Partial<Piece>) =>
    setPieces((now) => now.map((one) => (one.key === key ? { ...one, ...to } : one)));

  function remove(key: string) {
    stops.current.get(key)?.abort();
    const id = pieces.find((one) => one.key === key)?.id;
    if (id && made.current.delete(id)) void forget(id);
    setPieces((now) => now.filter((one) => one.key !== key));
  }

  async function send(file: File, key: string) {
    const stop = new AbortController();
    stops.current.set(key, stop);
    if (file.type.startsWith('image/') && file.size <= PREVIEW)
      void dataOf(file).then(
        (picture) => change(key, { picture }),
        () => undefined,
      );
    try {
      const id = await sendOne(file, folder, stop.signal, (percent) => change(key, { percent }));
      made.current.add(id);
      change(key, { id, percent: 100 });
    } catch (failure) {
      if (stop.signal.aborted) return;
      setPieces((now) => now.filter((one) => one.key !== key));
      setError(failure instanceof Refusal ? failure.message : t('core.client_brand.not_sent', { name: file.name }));
    }
  }

  /** Takes files that the person chose. A new one may stand for others, such as of the same format. */
  function add(files: File[], replaces: (old: { name: string }, file: File) => boolean = () => false): File[] {
    setError('');
    const taken: File[] = [];
    for (const file of files) {
      const wrong = kinds.includes(formatOf(file.name))
        ? refusal(file, folder)
        : t('core.client_brand.wrong_kind', { name: file.name, kinds: kindsText });
      if (wrong) setError(wrong);
      else taken.push(file);
    }
    for (const file of taken) {
      pieces.filter((old) => replaces(old, file)).forEach((old) => remove(old.key));
      const key = `new-${next++}`;
      setPieces((now) => [
        ...now.filter((old) => !replaces(old, file)),
        { key, name: file.name, size: file.size, percent: 0 },
      ]);
      void send(file, key);
    }

    return taken;
  }

  return {
    pieces,
    add,
    remove,
    error,
    setError,
    busy: pieces.some(({ id }) => !id),
    ids: pieces.flatMap(({ id }) => id ?? []),
    /** The brand has these now. */
    keep: () => pieces.forEach(({ id }) => id && made.current.delete(id)),
  };
}
