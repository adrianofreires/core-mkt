import { useRef, useState, type ElementType, type ReactNode } from 'react';
import { Avatar } from '../Avatar';
import { IconChevronsUpDown, IconLogOut } from '../icons';
import { t } from '../i18n';
import { useDismiss } from '../useDismiss';

export interface AgencyPerson {
  name: string;
  /** Their photo, or empty. */
  image?: string;
  /** The pages that are only about them. */
  links: { href: string; label: string; icon: ReactNode }[];
  onSignOut: () => void;
}

interface PersonMenuProps extends AgencyPerson {
  linkComponent: ElementType;
  /** Shows only the face, in a menu that is collapsed. */
  small: boolean;
  /** Below the rest, for what the collapsed menu has no room to show. */
  footer?: ReactNode;
}

const ROW =
  'flex min-h-9 w-full items-center gap-2.5 rounded px-2.5 py-1.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11';

/** Whoever is signed in, at the end of the sidebar. It opens upwards. */
export function PersonMenu({ name, image, links, onSignOut, linkComponent: Item, small, footer }: PersonMenuProps) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useDismiss(box, open, () => setOpen(false));
  const label = t('core.shell.person_menu', { name });

  return (
    <div ref={box} className="group/tip relative">
      <button
        type="button"
        aria-expanded={open}
        aria-label={label}
        onClick={() => setOpen(!open)}
        className={`flex min-h-11 w-full items-center gap-2.5 rounded-md text-start hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-[var(--accent-solid)] ${small ? 'justify-center' : 'px-2'}`}
      >
        <Avatar name={name} image={image} />
        {!small && (
          <>
            <bdi className="min-w-0 flex-1 truncate text-sm font-medium">{name}</bdi>
            <IconChevronsUpDown className="size-4 shrink-0 text-[var(--text-secondary)]" />
          </>
        )}
      </button>
      {small && !open && <SideTip>{name}</SideTip>}
      {open && (
        <div
          role="group"
          aria-label={label}
          className="absolute start-0 bottom-full z-40 mb-1 w-60 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-lg)]"
        >
          {links.map((link) => (
            <Item key={link.href} href={link.href} onClick={() => setOpen(false)} className={ROW}>
              {link.icon}
              {link.label}
            </Item>
          ))}
          <button type="button" onClick={onSignOut} className={ROW}>
            <IconLogOut />
            {t('core.auth.sign_out')}
          </button>
          {small && footer && (
            <div className="mt-1 border-t border-[var(--border-subtle)] px-2.5 pt-2 pb-1.5">{footer}</div>
          )}
        </div>
      )}
    </div>
  );
}

/** The name of an icon of the collapsed menu, beside it. Its button or link says the same to screen readers. */
export function SideTip({ children }: { children: ReactNode }) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute start-full top-1/2 z-50 ms-3 max-w-60 -translate-y-1/2 truncate rounded-md bg-[var(--text-primary)] px-2 py-1 text-xs font-normal whitespace-nowrap text-[var(--surface-base)] opacity-0 group-hover/tip:opacity-100 group-has-[:focus-visible]/tip:opacity-100"
    >
      {children}
    </span>
  );
}
