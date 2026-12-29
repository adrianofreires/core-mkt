import { useEffect, useRef } from 'react';
import { router } from '@inertiajs/react';
import { useLive } from '../live';
import { isDue } from './due';
import { isSending } from './queue';

let holds = 0;
let pressed = false;
let touched = Date.now();
let cancel: (() => void) | undefined;

// What the page shows stays while the person holds something or has a question open.
const isHeld = () => holds > 0 || pressed || isSending() || !!document.querySelector('dialog[open]');

const touch = () => {
  touched = Date.now();
};
const act = () => {
  touch();
  // An answer from before what the person does now would undo it on the screen.
  cancel?.();
};
addEventListener('pointermove', touch, { passive: true });
addEventListener('scroll', touch, { passive: true, capture: true });
addEventListener('keydown', act, { capture: true });
addEventListener(
  'pointerdown',
  () => {
    pressed = true;
    act();
  },
  { capture: true },
);
for (const end of ['pointerup', 'pointercancel']) {
  addEventListener(end, () => (pressed = false), { capture: true });
}
router.on('before', ({ detail: { visit } }) => {
  if (!visit.async) cancel?.();
});

/** Keeps the page as it is while something is going on in it. */
export function useHold(active: boolean) {
  useEffect(() => {
    if (!active) return;
    holds++;
    cancel?.();

    return () => {
      holds--;
    };
  }, [active]);
}

/**
 * Asks the server for these props when it says that something of the module changed, when the person comes
 * back to the tab, and every 30 seconds for what nobody said, so that the page shows what others changed.
 */
export function useFresh(props: string[], module?: string) {
  const only = useRef(props);
  only.current = props;
  const told = useRef(false);
  useLive((topic) => {
    if (topic === module) told.current = true;
  });

  useEffect(() => {
    let asked = Date.now();
    let back = false;
    const look = () => {
      if (
        document.hidden ||
        cancel ||
        isHeld() ||
        !isDue({ now: Date.now(), asked, touched, back, told: told.current })
      )
        return;
      asked = Date.now();
      back = false;
      told.current = false;
      router.reload({
        only: [...only.current, 'timer', 'unread'],
        showProgress: false,
        onCancelToken: (token) => {
          cancel = () => {
            asked = 0; // It asks again as soon as the person stops.
            token.cancel();
          };
        },
        // Without a connection, or while the server restarts, the page stays as it is until the next time.
        onHttpException: () => false,
        onNetworkError: () => false,
        onFinish: () => {
          cancel = undefined;
        },
      });
    };
    const returned = () => {
      if (document.hidden) return;
      back = true;
      touch();
      look();
    };
    const timer = setInterval(look, 1000);
    addEventListener('focus', returned);
    document.addEventListener('visibilitychange', returned);

    return () => {
      clearInterval(timer);
      removeEventListener('focus', returned);
      document.removeEventListener('visibilitychange', returned);
      cancel?.();
    };
  }, []);
}
