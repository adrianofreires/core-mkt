import { createContext, useContext } from 'react';

/** The addresses of the photos of the team, by name. Outside of the agency there are none. */
export const Faces = createContext<Record<string, string>>({});

export interface AvatarProps {
  name: string;
  /** The address of an image. The initials take its place without one. */
  image?: string;
  /** Someone of the team, whose photo is in Faces. Never for a contact, who may have the same name. */
  team?: boolean;
  /** People are round, and organizations are square. */
  square?: boolean;
  /** Beside a block of several lines. */
  large?: boolean;
  /** At the top of a page. */
  huge?: boolean;
}

const FACE = 'shrink-0 border border-[var(--border-subtle)] bg-[var(--surface-subtle)]';

/** A face beside a name, which must be on the screen too: screen readers skip the face. */
export function Avatar({ name, image, team = false, square = false, large = false, huge = false }: AvatarProps) {
  const faces = useContext(Faces);
  const face = image || (team && Object.hasOwn(faces, name) ? faces[name] : '');
  const shape = `${huge ? 'size-12' : large ? 'size-8' : 'size-7'} ${square ? 'rounded-[6px]' : 'rounded-full'}`;
  // A logo has the background that its file has: none, when it is transparent.
  if (face) return <img src={face} alt="" className={`${square ? 'shrink-0' : FACE} ${shape} object-contain`} />;

  return (
    <span
      aria-hidden="true"
      className={`${FACE} ${shape} inline-flex items-center justify-center ${huge ? 'text-base' : 'text-[11px]'} font-medium text-[var(--text-secondary)]`}
    >
      {name
        .split(/\s+/)
        .slice(0, 2)
        .map((word) => word.slice(0, 1).toLocaleUpperCase())
        .join('')}
    </span>
  );
}
