import { IconX } from './icons';

// Written out, because Tailwind reads the names of the classes from the code.
const COLORS = {
  neutral: 'bg-[var(--tag-neutral-bg)] text-[var(--tag-neutral-fg)]',
  blue: 'bg-[var(--tag-blue-bg)] text-[var(--tag-blue-fg)]',
  teal: 'bg-[var(--tag-teal-bg)] text-[var(--tag-teal-fg)]',
  amber: 'bg-[var(--tag-amber-bg)] text-[var(--tag-amber-fg)]',
  orange: 'bg-[var(--tag-orange-bg)] text-[var(--tag-orange-fg)]',
  rose: 'bg-[var(--tag-rose-bg)] text-[var(--tag-rose-fg)]',
  green: 'bg-[var(--tag-green-bg)] text-[var(--tag-green-fg)]',
  brown: 'bg-[var(--tag-brown-bg)] text-[var(--tag-brown-fg)]',
};

export type TagColor = keyof typeof COLORS;

export interface TagProps {
  name: string;
  color?: TagColor;
  /** Adds a button that takes the tag away, with its label. */
  onRemove?: () => void;
  removeLabel?: string;
}

export function Tag({ name, color = 'neutral', onRemove, removeLabel }: TagProps) {
  return (
    <span
      className={`inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium ${COLORS[color]}`}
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
