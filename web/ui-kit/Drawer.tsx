import { useEffect, useId, useRef, type ReactNode } from 'react';
import { t } from './i18n';
import { IconButton } from './IconButton';
import { IconX } from './icons';

export interface DrawerProps {
  title: string;
  /** Also runs when the person presses Escape. */
  onClose: () => void;
  /** The buttons, which stay in place while the content scrolls. */
  footer?: ReactNode;
  children: ReactNode;
}

/** A panel at the end of the screen, open while it is rendered (docs/design-system.md, 5.1). */
export function Drawer({ title, onClose, footer, children }: DrawerProps) {
  const element = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const dialog = element.current;
    dialog?.showModal();

    // Gives the focus back to the button that opened it.
    return () => dialog?.close();
  }, []);

  return (
    <dialog
      ref={element}
      aria-labelledby={titleId}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      className="my-0 ms-auto me-0 h-dvh max-h-none w-full max-w-[560px] border-s border-[var(--border-subtle)] bg-[var(--surface-elevated)] text-start text-[var(--text-primary)] shadow-[var(--shadow-lg)]"
    >
      <div className="flex h-full flex-col">
        <div className="flex items-center justify-between gap-3 px-5 pt-4 pb-2">
          <h2 id={titleId} className="text-lg font-semibold tracking-tight">
            {title}
          </h2>
          <IconButton below label={t('core.records.close')} onClick={onClose}>
            <IconX />
          </IconButton>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-5 pt-2 pb-5">{children}</div>
        {footer && (
          <div className="flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] px-5 py-3">
            {footer}
          </div>
        )}
      </div>
    </dialog>
  );
}
