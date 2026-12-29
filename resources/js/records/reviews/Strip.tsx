import { IconMessage, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { FOCUS, Small } from './Picture';
import type { Item } from './review';

interface StripProps {
  items: Item[];
  at: number;
  onPick: (at: number) => void;
  /** How many open comments each one has. */
  count?: (at: number) => number;
  /** What changed since another version. */
  changed?: (item: Item) => boolean;
}

/** The files of a version, one beside the other. */
export function Strip({ items, at, onPick, count, changed }: StripProps) {
  if (items.length < 2) return null;

  return (
    <div role="group" aria-label={t('core.reviews.strip')} className="flex gap-2 overflow-x-auto py-1">
      <span className="ms-auto" />
      {items.map((item, index) => {
        const open = count?.(index) ?? 0;
        const other = !!changed?.(item);
        const more = other ? t('core.reviews.changed') : open ? t('core.reviews.open_count', { count: open }) : '';

        return (
          <button
            key={`${item.id}-${index}`}
            type="button"
            aria-label={[t('core.reviews.item_number', { number: index + 1 }), more].filter(Boolean).join(', ')}
            aria-pressed={at === index}
            onClick={() => onPick(index)}
            className={`shrink-0 space-y-1 rounded-md p-1 text-center text-xs ${FOCUS} ${at === index ? 'bg-[var(--accent-soft)]' : ''}`}
          >
            <Small src={item.thumbnail} kind={item.kind} className="h-16 w-14" />
            <span className="flex items-center justify-center gap-1 tabular-nums">
              {index + 1}
              {other && <span className={MUTED}>{more}</span>}
              {!other && open > 0 && (
                <span className={`inline-flex items-center gap-0.5 ${MUTED}`}>
                  <IconMessage className="size-3" />
                  {open}
                </span>
              )}
            </span>
          </button>
        );
      })}
      <span className="me-auto" />
    </div>
  );
}
