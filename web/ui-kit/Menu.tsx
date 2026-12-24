import { useRef, useState, type ReactNode } from 'react';
import { Button } from './Button';
import { IconButton } from './IconButton';
import { useDismiss } from './useDismiss';

export interface MenuChoice {
  id: string;
  label: string;
  icon?: ReactNode;
  /** The current one among choices that exclude each other. */
  checked?: boolean;
  onSelect: () => void;
}

export interface MenuProps {
  label: string;
  /** Without an icon, the button shows the label. */
  icon?: ReactNode;
  choices: MenuChoice[];
  className?: string;
}

/** A button that opens a list of actions. */
export function Menu({ label, icon, choices, className = '' }: MenuProps) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);

  useDismiss(box, open, () => setOpen(false));

  const toggle = { 'aria-expanded': open, onClick: () => setOpen(!open) };

  return (
    <span ref={box} className={`relative inline-flex ${className}`}>
      {icon ? (
        <IconButton label={label} {...toggle}>
          {icon}
        </IconButton>
      ) : (
        <Button {...toggle}>{label}</Button>
      )}
      {open && (
        <span
          role="group"
          aria-label={label}
          className="absolute end-0 top-full z-30 mt-1 flex w-60 flex-col rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-sm)]"
        >
          {choices.map((choice) => (
            <button
              key={choice.id}
              type="button"
              aria-pressed={choice.checked}
              onClick={() => {
                setOpen(false);
                choice.onSelect();
              }}
              className={`flex min-h-9 items-center gap-2.5 rounded px-2.5 py-1.5 text-start text-sm hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11 ${choice.checked ? 'font-medium' : ''}`}
            >
              {choice.icon}
              <span className="flex-1">{choice.label}</span>
            </button>
          ))}
        </span>
      )}
    </span>
  );
}
