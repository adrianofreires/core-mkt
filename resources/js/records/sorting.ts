import { useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react';

const place = (order: string[], id: string, to: number) => {
  const rest = order.filter((one) => one !== id);

  return [...rest.slice(0, to), id, ...rest.slice(to)];
};

interface Move {
  id: string;
  /** What comes right after it now, or nothing at the end. */
  before: string;
  /** Its place, from 0. */
  at: number;
}

/**
 * Changes the order of the rows of a list, by dragging a handle or with the arrow keys. Each row has its
 * ID in data-id. While someone drags, the order is only here: the change leaves when they let go.
 */
export function useSorting(ids: string[], rows: RefObject<HTMLElement | null>, onMove: (move: Move) => void) {
  const [dragged, setDragged] = useState<{ id: string; order: string[] }>();
  const move = (id: string, order: string[]) => {
    const at = order.indexOf(id);
    if (ids[at] !== id) onMove({ id, before: order[at + 1] ?? '', at });
  };
  const step = (id: string, by: number) => {
    const at = ids.indexOf(id) + by;
    if (at >= 0 && at < ids.length) move(id, place(ids, id, at));
  };

  // The row moves in the page while it is dragged, so the window follows the pointer, not the handle.
  const grab = (event: PointerEvent<HTMLElement>, id: string) => {
    if (event.button) return;
    event.preventDefault();
    event.currentTarget.focus();
    let order = ids;
    setDragged({ id, order });

    const follow = ({ clientY }: globalThis.PointerEvent) => {
      const boxes = [...(rows.current?.children ?? [])].map((row) => {
        const { top, height } = row.getBoundingClientRect();

        return { id: (row as HTMLElement).dataset.id!, middle: top + height / 2 };
      });
      const from = boxes.findIndex((box) => box.id === id);
      const target =
        boxes.slice(0, from).find(({ middle }) => clientY < middle) ??
        boxes.slice(from + 1).findLast(({ middle }) => clientY > middle);
      if (!target) return;
      order = place(order, id, order.indexOf(target.id));
      setDragged({ id, order });
    };
    const drop = ({ type }: Event) => {
      window.removeEventListener('pointermove', follow);
      window.removeEventListener('pointerup', drop);
      window.removeEventListener('pointercancel', drop);
      if (type === 'pointerup') move(id, order);
      setDragged(undefined);
    };
    window.addEventListener('pointermove', follow);
    window.addEventListener('pointerup', drop);
    window.addEventListener('pointercancel', drop);
  };

  return {
    dragged: dragged?.id,
    /** Puts the rows in the order that the person sees now. */
    sort: <T extends { id: string }>(list: T[]): T[] =>
      dragged ? list.toSorted((a, b) => dragged.order.indexOf(a.id) - dragged.order.indexOf(b.id)) : list,
    step,
    /** For the handle of a row. */
    handle: (id: string) => ({
      onPointerDown: (event: PointerEvent<HTMLElement>) => grab(event, id),
      onKeyDown: (event: KeyboardEvent) => {
        if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
        event.preventDefault();
        step(id, event.key === 'ArrowUp' ? -1 : 1);
      },
    }),
  };
}
