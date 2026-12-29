import { useEffect, useRef } from 'react';

type Listen = (topic: string) => void;

const listeners = new Set<Listen>();
let source: EventSource | undefined;
let closing: ReturnType<typeof setTimeout> | undefined;

// Another page of the same person comes a moment after the one that leaves.
const LEAVING = 2_000;

/**
 * One connection for the page, open only while the tab shows: a browser allows few of them. What it says is the
 * name of what changed, and never the change, which each part of the page asks for as always. When it fails, the
 * browser opens it again, and meanwhile the page still asks every 30 seconds.
 */
function connect() {
  clearTimeout(closing);
  // Only the team has it: the pages of a client ask every 30 seconds.
  const wanted = listeners.size > 0 && !document.hidden && !/^\/(portal|g)(\/|$)/.test(location.pathname);
  // The browser gives up after an answer such as 503, while the server restarts.
  if (source?.readyState === EventSource.CLOSED) source = undefined;
  if (wanted && !source) {
    source = new EventSource('/app/live');
    source.addEventListener('changed', ({ data }: MessageEvent<string>) => listeners.forEach((tell) => tell(data)));
  } else if (!wanted && source) {
    closing = setTimeout(() => {
      source?.close();
      source = undefined;
    }, LEAVING);
  }
}

document.addEventListener('visibilitychange', connect);

/** Runs when the server says that something changed: "notices", or the name of a module. */
export function useLive(tell: Listen) {
  const latest = useRef(tell);
  latest.current = tell;

  useEffect(() => {
    const listen: Listen = (topic) => latest.current(topic);
    listeners.add(listen);
    connect();

    return () => {
      listeners.delete(listen);
      connect();
    };
  }, []);
}
