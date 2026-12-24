// The checklists of a record. Each change is one operation of sdk/checklist.go, and runs here too, so that
// the screen answers at once.

export interface Item {
  id: string;
  text: string;
  about?: string;
  /** The name of who did it. */
  by?: string;
}

export interface Checklist {
  id: string;
  name: string;
  items: Item[] | null;
}

/** The server ignores "was" and "at", which put back here what someone had removed. */
export type Change =
  | { op: 'list_add' | 'list_rename'; list: string; name: string }
  | { op: 'list_remove'; list: string }
  | { op: 'list_restore'; list: string; was: Checklist; at: number }
  | { op: 'item_add'; list: string; items: Item[] }
  | { op: 'item_edit'; item: string; text: string; about: string }
  | { op: 'item_check'; item: string; on: boolean }
  /** Before is the item that it comes before, or empty for the end. */
  | { op: 'item_move'; item: string; before: string }
  | { op: 'item_remove'; item: string }
  | { op: 'item_restore'; item: string; list: string; was: Item; at: number };

const put = <T>(all: T[], at: number, one: T) => [...all.slice(0, at), one, ...all.slice(at)];

/**
 * Runs a change. Running it again changes nothing, because the answer of the server may arrive with a
 * change that is still here. "by" is who asks.
 */
export function apply(lists: Checklist[], change: Change, by: string): Checklist[] {
  const items = (fn: (items: Item[], list: Checklist) => Item[]) =>
    lists.map((list) => ({ ...list, items: fn(list.items ?? [], list) }));
  const edit = (id: string, part: Partial<Item>) =>
    items((all) => all.map((item) => (item.id === id ? { ...item, ...part } : item)));

  switch (change.op) {
    case 'list_add':
      return lists.some(({ id }) => id === change.list)
        ? lists
        : [...lists, { id: change.list, name: change.name, items: [] }];
    case 'list_rename':
      return lists.map((list) => (list.id === change.list ? { ...list, name: change.name } : list));
    case 'list_remove':
      return lists.filter((list) => list.id !== change.list);
    case 'list_restore':
      return lists.some(({ id }) => id === change.list) ? lists : put(lists, change.at, change.was);
    case 'item_add':
      return items((all, list) =>
        list.id === change.list ? [...all, ...change.items.filter((one) => !all.some(({ id }) => id === one.id))] : all,
      );
    case 'item_edit':
      return edit(change.item, { text: change.text, about: change.about });
    case 'item_check':
      return items((all) =>
        all.map((item) => (item.id === change.item ? { ...item, by: change.on ? item.by || by : undefined } : item)),
      );
    case 'item_move':
      return items((all) => {
        const moved = all.find((item) => item.id === change.item);
        if (!moved || change.before === change.item) return all;
        const rest = all.filter((item) => item !== moved);
        const at = rest.findIndex((item) => item.id === change.before);

        return put(rest, at < 0 ? rest.length : at, moved);
      });
    case 'item_remove':
      return items((all) => all.filter((item) => item.id !== change.item));
    case 'item_restore':
      return items((all, list) =>
        list.id !== change.list || all.some(({ id }) => id === change.item) ? all : put(all, change.at, change.was),
      );
  }
}

/** The lines of a text that someone pasted, without the bullets or the numbers of a list. */
export function linesOf(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.replace(/^\s*(?:[-*•]\s+(?:\[[ xX]?\]\s+)?|\d+[.)]\s+|[☐☑]\s*)/, '').trim())
    .filter(Boolean);
}

/** A UUIDv7, as every ID of the database. */
export function newId(now = Date.now()): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  for (let at = 5, rest = now; at >= 0; at--, rest = Math.floor(rest / 256)) bytes[at] = rest % 256;
  bytes[6] = (bytes[6] & 0x0f) | 0x70;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = [...bytes].map((byte) => byte.toString(16).padStart(2, '0')).join('');

  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-');
}
