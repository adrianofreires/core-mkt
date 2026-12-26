import './tag.css';
import type { CSSProperties } from 'react';
import { inkOf } from './brand';
import { IconX } from './icons';

export interface TagProps {
  name: string;
  /** Any color, as six hexadecimal digits after a #. Gray without one. */
  color?: string;
  /** Adds a button that takes the tag away, with its label. */
  onRemove?: () => void;
  removeLabel?: string;
}

function toneOf(color?: string) {
  if (!color) return undefined;
  const { day, night } = inkOf(color);

  return { '--tag-color': color, '--tag-ink-day': day, '--tag-ink-night': night } as CSSProperties;
}

export function Tag({ name, color, onRemove, removeLabel }: TagProps) {
  return (
    <span
      style={toneOf(color)}
      className="tag inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium"
    >
      <bdi className="truncate">{name}</bdi>
      {onRemove && (
        <button type="button" aria-label={removeLabel} onClick={onRemove} className="-m-1 p-1">
          <IconX className="size-3.5" />
        </button>
      )}
    </span>
  );
}
