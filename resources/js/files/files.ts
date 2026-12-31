import { useSyncExternalStore } from 'react';
import { router } from '@inertiajs/react';
import { t, type MessageKey } from '../../../web/ui-kit';

export const PATH = '/app/files';

export type FileKind = 'image' | 'pdf' | 'video' | 'audio' | 'document' | 'media' | 'design' | 'archive' | 'link';
export type Why = 'virus' | 'unsure' | 'type' | 'image' | 'missing';

/** The record that has a file, when the page is of another one. */
export interface Origin {
  key: string;
  name: string;
  path: string;
  label: string;
  many: string;
}

export interface Stored {
  id: string;
  kind: FileKind;
  name: string;
  url?: string;
  size: number;
  by: string;
  at: string;
  state: 'sending' | 'checking' | 'ready' | 'refused';
  why?: Why;
  thumbnail?: string;
  /** The browser shows it in the page. */
  shows: boolean;
  /** The person may rename and delete it. */
  keeps: boolean;
  /** The signed PDF of a record, which stays there. */
  signed?: boolean;
  from?: Origin;
  /** The client sees it. */
  shown?: boolean;
  /** A contact of the client sent it. */
  client?: boolean;
}

export interface Folder {
  key: string;
  id: string;
  files: Stored[];
  more: boolean;
  keeps: boolean;
  stored: boolean;
  scanned: boolean;
  /** In bytes. */
  limit: number;
  accepts: string[];
  label: string;
  tab?: string;
  /** The person may show the files to the client of the record. */
  reveals?: boolean;
  /** Where the files go, when it is not the page of the team. */
  at?: string;
}

/** A file on its way, which only this page knows. */
export interface Sending {
  key: string;
  /** The record that receives it. */
  to: string;
  name: string;
  size: number;
  state: 'waiting' | 'sending' | 'lost' | 'refused';
  percent: number;
  at: string;
  /** Why the server refused it. */
  message?: string;
  /** The one that the server gave. */
  id?: string;
}

export const recordOf = (folder: Pick<Folder, 'key' | 'id'>) => `${folder.key}/${folder.id}`;
export const openPath = (id: string, save = false, at = PATH) => `${at}/${id}/open${save ? '?save' : ''}`;

export const endingOf = (name: string) => /[^.]\.([^.\s]{1,10})$/.exec(name)?.[1].toLowerCase() ?? '';

export const WHY: Record<Why, MessageKey> = {
  virus: 'core.files.why_virus',
  unsure: 'core.files.why_unsure',
  type: 'core.files.why_type',
  image: 'core.files.why_image',
  missing: 'core.files.why_missing',
};

/** Says before the upload what the server would refuse after it. */
export function refusal(
  file: { name: string; size: number },
  folder: Pick<Folder, 'accepts' | 'limit' | 'scanned'>,
): string | undefined {
  if (!folder.accepts.includes(endingOf(file.name)))
    return t(folder.scanned ? 'core.files.refused_type' : 'core.files.only_images');
  if (file.size === 0) return t('core.files.is_empty');
  if (file.size > folder.limit) return t('core.files.too_large', { max: folder.limit / 1024 / 1024 });
}

// The uploads live outside of the page, so that they go on while the person opens another one.
const AT_ONCE = 3;
let all: Sending[] = [];
const sources = new Map<string, { file: File; request?: XMLHttpRequest }>();
const listeners = new Set<() => void>();
let next = 0;

const isBusy = () => all.some(({ state }) => state === 'sending' || state === 'waiting');
const leaving = (event: BeforeUnloadEvent) => event.preventDefault();

function set(list: Sending[]) {
  all = list;
  if (isBusy()) window.addEventListener('beforeunload', leaving);
  else window.removeEventListener('beforeunload', leaving);
  listeners.forEach((tell) => tell());
}
const change = (key: string, to: Partial<Sending>) =>
  set(all.map((one) => (one.key === key ? { ...one, ...to } : one)));

function drop(key: string) {
  sources.delete(key);
  set(all.filter((one) => one.key !== key));
}

function useAll(): Sending[] {
  return useSyncExternalStore(
    (tell) => {
      listeners.add(tell);

      return () => listeners.delete(tell);
    },
    () => all,
  );
}

/** The uploads of a record. */
export const useSending = (to: string) => useAll().filter((one) => one.to === to);

/** The uploads to every record, by the address that receives them. */
export const useEverySending = (at: string) => useAll().filter((one) => one.at === at);

export function sendFiles(files: File[], folder: Pick<Folder, 'key' | 'id' | 'at' | 'accepts' | 'limit' | 'scanned'>) {
  const added = files.map((file): Sending => {
    const key = `${next++}`;
    const message = refusal(file, folder);
    if (!message) sources.set(key, { file });

    return {
      key,
      to: recordOf(folder),
      at: folder.at ?? PATH,
      name: file.name,
      size: file.size,
      percent: 0,
      state: message ? 'refused' : 'waiting',
      message,
    };
  });
  set([...all, ...added]);
  advance();
}

/** Takes away a file that nobody kept. */
export const forget = (id: string, at = PATH) =>
  at === PATH &&
  fetch(`${at}/${id}`, { method: 'DELETE', headers: { Accept: 'application/json' }, redirect: 'manual' }).catch(
    () => undefined, // The server takes it away one day later.
  );

export function cancelSending(one: Sending) {
  sources.get(one.key)?.request?.abort();
  drop(one.key);
  if (one.id) void forget(one.id, one.at);
  advance();
}

export function sendAgain(one: Sending) {
  if (one.id) void forget(one.id, one.at);
  change(one.key, { state: 'waiting', percent: 0, id: undefined });
  advance();
}

function advance() {
  const going = all.filter(({ state }) => state === 'sending').length;
  for (const one of all.filter(({ state }) => state === 'waiting').slice(0, Math.max(0, AT_ONCE - going))) {
    change(one.key, { state: 'sending' });
    void deliver(one).finally(advance);
  }
}

/** What the server refused, with a text for the person. */
export class Refusal extends Error {}

async function post<Answer>(address: string, body: unknown): Promise<Answer | undefined> {
  const response = await fetch(address, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(body),
  });
  if (response.status === 422) throw new Refusal(((await response.json()) as { message: string }).message);
  if (!response.ok) throw new Error(`The files answered ${response.status}`);

  return response.status === 204 ? undefined : ((await response.json()) as Answer);
}

interface Place {
  id: string;
  upload: { url: string; headers: Record<string, string> };
}

function put(
  file: File,
  { url, headers }: Place['upload'],
  request: XMLHttpRequest, // fetch does not say how much it has sent.
  hear: (percent: number) => void,
) {
  return new Promise<void>((done, failed) => {
    request.open('PUT', url);
    for (const [name, value] of Object.entries(headers)) request.setRequestHeader(name, value);
    request.upload.onprogress = ({ loaded, total }) => {
      hear(Math.floor((loaded / total) * 100));
    };
    request.onload = () =>
      request.status >= 200 && request.status < 300 ? done() : failed(new Error(`The storage said ${request.status}`));
    request.onerror = request.onabort = () => failed(new Error('The connection dropped'));
    request.send(file);
  });
}

/** Sends one file for a form, which keeps its ID. The signal stops it. */
export async function sendOne(
  file: File,
  folder: Pick<Folder, 'key' | 'id'>,
  signal: AbortSignal,
  hear: (percent: number) => void,
): Promise<string> {
  const { key, id } = folder;
  const place = await post<Place>(PATH, { key, id, name: file.name, size: file.size });
  if (!place) throw new Error('The files gave no place');
  try {
    signal.throwIfAborted();
    const request = new XMLHttpRequest();
    signal.addEventListener('abort', () => request.abort(), { once: true });
    await put(file, place.upload, request, hear);
    await post(`${PATH}/${place.id}/sent`, {});
    signal.throwIfAborted();

    return place.id;
  } catch (error) {
    void forget(place.id);
    throw error;
  }
}

async function deliver({ key, to, at, name, size }: Sending) {
  const source = sources.get(key);
  if (!source) return;
  const [kind, id] = to.split('/');
  try {
    const place = await post<Place>(at, {
      key: kind,
      id,
      name,
      size,
    });
    if (!place) return;
    if (!sources.has(key)) return void forget(place.id, at);
    change(key, { id: place.id });
    source.request = new XMLHttpRequest();
    await put(source.file, place.upload, source.request, (percent) => {
      if (all.find((one) => one.key === key)?.percent !== percent) change(key, { percent });
    });
    await post(`${at}/${place.id}/sent`, {});
    // The page shows the one of the server before this one leaves.
    router.reload({ only: ['files', 'tabs', 'record'], showProgress: false, onFinish: () => drop(key) });
  } catch (error) {
    if (!sources.has(key)) return;
    if (error instanceof Refusal) change(key, { state: 'refused', message: error.message });
    else change(key, { state: 'lost' });
  }
}
