import { useState, useSyncExternalStore } from 'react';

const KEY = 'core.menu';
const DESKTOP = '(min-width: 48rem)';
/** Below this width the sidebar starts collapsed, until the person says otherwise. */
const ROOMY = '(min-width: 64rem)';

export function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (tell) => {
      const media = matchMedia(query);
      media.addEventListener('change', tell);

      return () => media.removeEventListener('change', tell);
    },
    () => matchMedia(query).matches,
  );
}

export const useDesktop = () => useMedia(DESKTOP);

/** What the person chose in this browser. A browser may refuse to keep it, and then it lasts for the page. */
function chosen(): string | null {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

/** Whether the sidebar shows only icons, and how to change it. */
export function useSidebar(): [small: boolean, setSmall: (small: boolean) => void] {
  const roomy = useMedia(ROOMY);
  const [choice, setChoice] = useState(chosen);

  return [
    choice ? choice === 'small' : !roomy,
    (small) => {
      const next = small ? 'small' : 'wide';
      setChoice(next);
      try {
        localStorage.setItem(KEY, next);
      } catch {
        // It stays for this page only.
      }
    },
  ];
}
