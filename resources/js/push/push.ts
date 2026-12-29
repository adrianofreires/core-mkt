import { useCallback, useEffect, useState } from 'react';
import { usePage } from '@inertiajs/react';
import { inPortal } from '../entry';

/** What the server says of the notifications of a person: handlers/push.State. */
export interface Browsers {
  devices: Device[];
  kinds: string[];
  in_hours: boolean;
  from: number;
  until: number;
}

export interface Device {
  id: string;
  browser: string;
  system: string;
  since: string;
}

/** What this browser allows. An iPhone only allows them from its home screen. */
export type Place = 'ready' | 'blocked' | 'iphone' | 'old';

/** The part of the system where the page is. Each one has its own notifications, also in the same browser. */
export interface Side {
  portal: boolean;
  /** The addresses of the server. */
  base: string;
  /** Up to where the code of the browser goes. */
  scope: string;
}

const TEAM: Side = { portal: false, base: '/app/push', scope: '/app' };
const PORTAL: Side = { portal: true, base: '/portal/push', scope: '/portal' };
const WORKER = '/push.js';
const CHANGED = 'core:push';

export const useSide = () => (inPortal(usePage().url) ? PORTAL : TEAM);

export function placeOf(): Place {
  if ('serviceWorker' in navigator && typeof PushManager !== 'undefined' && typeof Notification !== 'undefined')
    return Notification.permission === 'denied' ? 'blocked' : 'ready';
  // An iPad says that it is a Mac, but no Mac has a screen that one touches.
  const apple =
    /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

  return apple ? 'iphone' : 'old';
}

/** What the server refused, as a text for the person. */
export class Refused extends Error {}

export async function send<T>(address: string, data?: unknown): Promise<T> {
  const response = await fetch(address, {
    method: data === undefined ? 'GET' : 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
  if (response.status === 422) {
    const { errors } = (await response.json()) as { errors: Record<string, string | string[]> };
    throw new Refused([Object.values(errors)[0]].flat()[0]);
  }
  if (!response.ok) throw new Error(`The notifications answered ${response.status}`);

  return (await response.json()) as T;
}

/** The subscription of this browser, if it has one, whoever it is of. */
async function current({ scope }: Side) {
  const registration = await navigator.serviceWorker.getRegistration(scope);

  return (await registration?.pushManager.getSubscription()) ?? null;
}

/**
 * Tells the server who is in this browser, and returns the ID of the browser while the notifications are on for them. When
 * they are not, such as after somebody signed out, the browser stops receiving too.
 */
async function here(side: Side): Promise<string> {
  if (placeOf() !== 'ready') return '';
  const subscription = await current(side);
  if (!subscription) return '';
  const { id } = await send<{ id: string }>(`${side.base}/here`, { endpoint: subscription.endpoint });
  if (!id) await subscription.unsubscribe();

  return id;
}

const bytesOf = (text: string) =>
  Uint8Array.from(atob(text.replace(/-/g, '+').replace(/_/g, '/')), (letter) => letter.charCodeAt(0));

/** Turns them on, and answers false when the person did not allow it. It has to start in a click. */
export async function turnOn(side: Side): Promise<boolean> {
  if ((await Notification.requestPermission()) !== 'granted') return false;
  const { key } = await send<{ key: string }>(`${side.base}/key`);
  await navigator.serviceWorker.register(WORKER, { scope: side.scope, updateViaCache: 'none' });
  const registration = await active(side);
  await (await registration.pushManager.getSubscription())?.unsubscribe(); // It may be of another key.
  const subscription = await registration.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: bytesOf(key),
  });
  const { endpoint, keys } = subscription.toJSON();
  try {
    await send(`${side.base}/devices`, { endpoint, ...keys });
  } catch (error) {
    await subscription.unsubscribe();
    throw error;
  }
  window.dispatchEvent(new Event(CHANGED));

  return true;
}

/** The registration, once its code runs. navigator.serviceWorker.ready waits forever outside of the scope. */
async function active({ scope }: Side): Promise<ServiceWorkerRegistration> {
  const registration = await navigator.serviceWorker.getRegistration(scope);
  if (!registration) throw new Error('The browser did not keep the worker');
  const worker = registration.installing ?? registration.waiting;
  if (!registration.active && worker)
    await new Promise<void>((resolve, reject) => {
      worker.addEventListener('statechange', () => {
        if (worker.state === 'activated') resolve();
        if (worker.state === 'redundant') reject(new Error('The browser refused the worker'));
      });
    });

  return registration;
}

export async function turnOff(side: Side): Promise<void> {
  const subscription = await current(side);
  if (subscription) {
    await send(`${side.base}/off`, { endpoint: subscription.endpoint });
    await subscription.unsubscribe();
  }
  window.dispatchEvent(new Event(CHANGED));
}

/** Whether they are on in this browser: its ID, an empty text, or undefined while nobody knows. */
export function useHere(side: Side) {
  const [id, setId] = useState<string>();
  const look = useCallback(() => {
    here(side)
      .then(setId)
      .catch((error: unknown) => {
        console.error(error);
        setId('');
      });
  }, [side]);
  useEffect(() => {
    look();
    window.addEventListener(CHANGED, look);

    return () => window.removeEventListener(CHANGED, look);
  }, [look]);

  return { id, look };
}

const SEEN = 'core.push.seen';

/**
 * Once a day, and each time that somebody enters, the server hears who is in this browser. Without it, signing out would
 * not stop what an older session turned on. The layouts call it.
 */
export function usePresence(entrance: unknown) {
  const side = useSide();
  useEffect(() => {
    if (typeof entrance !== 'string' || !entrance || placeOf() !== 'ready') return;
    const name = `${SEEN}.${side.scope}`;
    const now = `${entrance} ${new Date().toDateString()}`;
    if (localStorage.getItem(name) === now) return;
    here(side)
      .then(() => localStorage.setItem(name, now))
      .catch((error: unknown) => console.error(error)); // The next page tries again.
  }, [entrance, side]);
}
