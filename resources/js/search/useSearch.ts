import { useEffect, useState } from 'react';
import { searchable, type Found } from './search';

/** How long the person has to stop typing. The search inside the texts costs more, and waits longer. */
const PAUSE = { names: 150, texts: 350 };

interface Answer {
  text: string;
  found: Found[];
  failed: boolean;
}

/** Asks the server while the person types. The answer before stays on the screen until the next one comes. */
export function useSearch(text: string, where: keyof typeof PAUSE) {
  const [answer, setAnswer] = useState<Answer>();
  const [turn, setTurn] = useState(0);
  const wanted = text.trim();
  const ready = searchable(wanted);

  useEffect(() => {
    if (!ready) return setAnswer(undefined);
    const stop = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const response = await fetch(`/app/search?${new URLSearchParams({ q: wanted, in: where })}`, {
          headers: { Accept: 'application/json' },
          signal: stop.signal,
        });
        if (!response.ok) throw new Error(`The search answered ${response.status}`);
        const { found } = (await response.json()) as { found: Found[] };
        if (!stop.signal.aborted) setAnswer({ text: wanted, found, failed: false });
      } catch (error) {
        if (stop.signal.aborted) return;
        console.error(error);
        setAnswer({ text: wanted, found: [], failed: true });
      }
    }, PAUSE[where]);

    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [wanted, ready, where, turn]);

  return {
    ready,
    /** Whether what is on the screen is of another text. */
    waiting: ready && answer?.text !== wanted,
    found: (ready && answer?.found) || [],
    failed: ready && !!answer?.failed,
    /** Nothing came yet, not even for another text. */
    empty: ready && !answer,
    retry: () => {
      setAnswer(undefined);
      setTurn((count) => count + 1);
    },
  };
}
