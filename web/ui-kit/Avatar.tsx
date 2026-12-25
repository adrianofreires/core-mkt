export interface AvatarProps {
  name: string;
  /** The address of an image. The initials take its place without one. */
  image?: string;
  /** People are round, and organizations are square. */
  square?: boolean;
  /** Beside a block of several lines. */
  large?: boolean;
}

const FACE = 'shrink-0 border border-[var(--border-subtle)] bg-[var(--surface-subtle)]';

/** A face beside a name, which must be on the screen too: screen readers skip the face. */
export function Avatar({ name, image, square = false, large = false }: AvatarProps) {
  const shape = `${large ? 'size-8' : 'size-7'} ${square ? 'rounded-[6px]' : 'rounded-full'}`;
  if (image) return <img src={image} alt="" className={`${FACE} ${shape} object-contain`} />;

  return (
    <span
      aria-hidden="true"
      className={`${FACE} ${shape} inline-flex items-center justify-center text-[11px] font-medium text-[var(--text-secondary)]`}
    >
      {name
        .split(/\s+/)
        .slice(0, 2)
        .map((word) => word.slice(0, 1).toLocaleUpperCase())
        .join('')}
    </span>
  );
}
