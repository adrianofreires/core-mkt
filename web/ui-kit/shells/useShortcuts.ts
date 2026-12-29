import { useEffect, useRef } from 'react';

export interface Shortcuts {
  /** Ctrl K, ⌘ K, and /. */
  search?: () => void;
  /** [ */
  sidebar?: () => void;
  /** C */
  create?: () => void;
}

/** Whether a letter would be written somewhere. */
const writes = (target: EventTarget | null) =>
  target instanceof HTMLElement && (target.isContentEditable || target.matches('input, select, textarea'));

/** The keys that work on every page, but not behind an open dialog. */
export function useShortcuts(shortcuts: Shortcuts) {
  const latest = useRef(shortcuts);
  latest.current = shortcuts;

  useEffect(() => {
    const press = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing || document.querySelector('dialog[open]')) return;
      const command = event.ctrlKey || event.metaKey;
      // Some keyboards write [ and / with AltGr, which also counts as Ctrl.
      const letter = (!command || event.altKey) && !writes(event.target) ? event.key : '';
      let run;
      if (command && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'k') run = latest.current.search;
      else if (letter === '/') run = latest.current.search;
      else if (letter === '[') run = latest.current.sidebar;
      else if (letter.toLowerCase() === 'c') run = latest.current.create;
      if (!run) return;
      event.preventDefault();
      run();
    };
    document.addEventListener('keydown', press);

    return () => document.removeEventListener('keydown', press);
  }, []);
}
