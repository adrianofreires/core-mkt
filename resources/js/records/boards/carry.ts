import { useEffect, useRef, useState, type PointerEvent as Press } from 'react';

interface Carried {
  id: string;
  /** The place below it: the data-drop of an element. */
  over: string;
}

// How far the mouse goes before it carries, and how long a finger waits, so that it can still scroll.
const FAR = 5;
const HOLD = 280;
const SHAKE = 8;
// Near an edge, the board and the page follow the card.
const EDGE = 48;
const STEP = 6;

/** After something was carried, the release of the mouse is not a click on it. */
export function ignoreClick() {
  const quiet = (click: Event) => {
    click.stopPropagation();
    click.preventDefault();
  };
  addEventListener('click', quiet, { capture: true, once: true });
  setTimeout(() => removeEventListener('click', quiet, { capture: true }), 0);
}

interface Hand {
  move: (event: PointerEvent) => void;
  drop: () => void;
  stop: () => void;
  /** While it carries, a finger does not scroll and does not open a menu. */
  carrying: () => boolean;
}

/** Listens until the person lets go, or gives up with Escape. Returns how to stop before that. */
export function follow({ move, drop, stop, carrying }: Hand): () => void {
  const end = () => {
    events.abort();
    stop();
  };
  const events = new AbortController();
  const { signal } = events;
  const hold = (event: Event) => carrying() && event.preventDefault();
  addEventListener('pointermove', move, { signal });
  addEventListener(
    'pointerup',
    () => {
      drop();
      end();
    },
    { signal },
  );
  addEventListener('pointercancel', end, { signal });
  addEventListener('keydown', (event) => event.key === 'Escape' && end(), { signal });
  addEventListener('touchmove', hold, { passive: false, signal });
  addEventListener('contextmenu', hold, { signal });

  return end;
}

/**
 * Carries a card to another place with the mouse, or with a long press on a touch screen. A place has
 * data-drop, what scrolls sideways has data-scroll, and a part of the card that does not carry it has
 * data-still.
 */
export function useCarry(drop: (id: string, place: string) => void) {
  const [carried, setCarried] = useState<Carried>();
  const latest = useRef(drop);
  latest.current = drop;
  const stop = useRef<() => void>(undefined);
  useEffect(() => () => stop.current?.(), []);

  const grab = (id: string) => (event: Press<HTMLElement>) => {
    if (event.button !== 0 || (event.target as HTMLElement).closest('[data-still]')) return;
    const card = event.currentTarget;
    const touch = event.pointerType === 'touch';
    const from = { x: event.clientX, y: event.clientY };
    const scroller = card.closest<HTMLElement>('[data-scroll]');
    let ghost: HTMLElement | undefined;
    let at = from;
    let over = '';
    let frame = 0;

    const look = () => {
      if (!ghost) return;
      ghost.style.transform = `translate(${at.x - from.x}px, ${at.y - from.y}px)`;
      const next = document.elementFromPoint(at.x, at.y)?.closest<HTMLElement>('[data-drop]')?.dataset.drop ?? '';
      if (next === over) return;
      over = next;
      setCarried({ id, over });
    };
    const slide = () => {
      if (scroller) {
        const { left, right } = scroller.getBoundingClientRect();
        if (at.x > right - EDGE) scroller.scrollLeft += STEP;
        else if (at.x < left + EDGE) scroller.scrollLeft -= STEP;
      }
      if (at.y > innerHeight - EDGE) scrollBy(0, STEP);
      else if (at.y < EDGE) scrollBy(0, -STEP);
      look();
      frame = requestAnimationFrame(slide);
    };
    const lift = () => {
      const box = card.getBoundingClientRect();
      ghost = card.cloneNode(true) as HTMLElement;
      ghost.setAttribute('aria-hidden', 'true');
      ghost.setAttribute('inert', '');
      Object.assign(ghost.style, {
        position: 'fixed',
        top: `${box.top}px`,
        left: `${box.left}px`,
        width: `${box.width}px`,
        margin: '0',
        pointerEvents: 'none',
        zIndex: '60',
        boxShadow: 'var(--shadow-lg)',
      });
      document.body.append(ghost);
      document.body.style.userSelect = 'none';
      getSelection()?.removeAllRanges();
      setCarried({ id, over: '' });
      frame = requestAnimationFrame(slide);
    };
    const press = touch ? setTimeout(lift, HOLD) : undefined;

    stop.current?.();
    const end = follow({
      carrying: () => !!ghost,
      move: (next) => {
        at = { x: next.clientX, y: next.clientY };
        if (ghost) return look();
        const far = Math.hypot(at.x - from.x, at.y - from.y);
        if (touch) {
          if (far > SHAKE) end();
        } else if (far > FAR) lift();
      },
      drop: () => {
        if (!ghost) return;
        ignoreClick();
        if (over) latest.current(id, over);
      },
      stop: () => {
        clearTimeout(press);
        cancelAnimationFrame(frame);
        ghost?.remove();
        ghost = undefined;
        document.body.style.userSelect = '';
        setCarried(undefined);
      },
    });
    stop.current = end;
  };

  return { carried, grab };
}
