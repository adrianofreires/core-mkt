import { useRef, useState, type ReactNode } from 'react';
import { Button } from './Button';
import { IconButton } from './IconButton';
import { IconChevronDown } from './icons';
import { useDismiss } from './useDismiss';

export interface MenuChoice {
  id: string;
  label: string;
  icon?: ReactNode;
  /** What it does, below the label. */
  detail?: string;
  /** The current one among choices that exclude each other. */
  checked?: boolean;
  onSelect: () => void;
}

export interface MenuProps {
  label: string;
  /** Without an icon or a text, the button shows the label. */
  icon?: ReactNode;
  /** What the button shows in place of its label, such as the value that the menu changes. */
  text?: ReactNode;
  choices: MenuChoice[];
  className?: string;
}

// Of the list, in pixels: w-60 and some air, or w-72 for choices with a detail.
const WIDTH = 256;
const WIDER = 304;

/** A button that opens a list of actions. */
export function Menu({ label, icon, text, choices, className = '' }: MenuProps) {
  const [open, setOpen] = useState(false);
  const [fromStart, setFromStart] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  const wide = choices.some(({ detail }) => detail);

  useDismiss(box, open, () => setOpen(false));

  const toggle = {
    'aria-expanded': open,
    onClick: () => {
      // Near the start of a small screen, a list that ends with the button would leave it.
      const { left = 0, right = 0 } = box.current?.getBoundingClientRect() ?? {};
      const room = getComputedStyle(document.documentElement).direction === 'rtl' ? window.innerWidth - left : right;
      setFromStart(room < (wide ? WIDER : WIDTH));
      setOpen(!open);
    },
  };

  return (
    <span ref={box} className={`relative inline-flex ${className}`}>
      {icon ? (
        <IconButton label={label} {...toggle}>
          {icon}
        </IconButton>
      ) : text ? (
        <button
          type="button"
          aria-label={label}
          className="-ms-2 inline-flex min-h-8 items-center gap-1 rounded-md px-2 text-start hover:bg-[var(--surface-canvas)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-lg:min-h-10"
          {...toggle}
        >
          {text}
          <IconChevronDown className="size-3.5 shrink-0 text-[var(--text-secondary)]" />
        </button>
      ) : (
        <Button {...toggle}>{label}</Button>
      )}
      {open && (
        <span
          role="group"
          aria-label={label}
          className={`absolute ${text ? '-start-2' : fromStart ? 'start-0' : 'end-0'} top-full z-30 mt-1 flex ${wide ? 'w-72' : 'w-60'} flex-col rounded-md border border-[var(--border-subtle)] bg-[var(--surface-elevated)] p-1 shadow-[var(--shadow-sm)]`}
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
              <span className="flex-1">
                {choice.label}
                {choice.detail && <span className="block text-xs text-[var(--text-secondary)]">{choice.detail}</span>}
              </span>
            </button>
          ))}
        </span>
      )}
    </span>
  );
}
