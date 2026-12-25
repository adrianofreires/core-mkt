import { router } from '@inertiajs/react';

type Send = (done: () => void) => void;

const waiting: Send[] = [];
let busy = false;
let leave: (() => void) | undefined;

/** A change is on its way to the server. */
export const isSending = () => busy;

/**
 * Sends the changes of a page one after the other. Inertia cancels a visit when another one starts, and
 * the server drops what it had not finished, so someone who checks three boxes in a row would lose two.
 */
export function inTurn(send: Send) {
  waiting.push(send);
  if (!busy) next();
}

function next() {
  const send = waiting.shift();
  busy = !!send;
  if (send) return send(next);
  leave?.();
  leave = undefined;
}

// A link that someone follows meanwhile waits too, for the same reason.
router.on('before', ({ detail: { visit } }) => {
  if (!busy || visit.method !== 'get' || visit.async || visit.prefetch) return;
  leave = () => router.visit(visit.url, { preserveState: visit.preserveState, only: visit.only });

  return false;
});
