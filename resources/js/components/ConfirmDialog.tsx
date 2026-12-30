import type { ReactNode } from 'react';
import { Button, Dialog, t } from '../../../web/ui-kit';

interface ConfirmDialogProps {
  title: string;
  /** What the button does, as a verb, never a plain "OK". */
  confirmLabel: string;
  onConfirm: () => void;
  onClose: () => void;
  /** Primary for what somebody may undo right after. */
  tone?: 'danger' | 'primary';
  children?: ReactNode;
}

/** Asks before an action that is hard to undo. */
export function ConfirmDialog({
  title,
  confirmLabel,
  onConfirm,
  onClose,
  tone = 'danger',
  children,
}: ConfirmDialogProps) {
  return (
    <Dialog title={title} onClose={onClose}>
      {children}
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.identity.cancel')}
        </Button>
        <Button
          variant={tone}
          onClick={() => {
            onClose();
            onConfirm();
          }}
        >
          {confirmLabel}
        </Button>
      </div>
    </Dialog>
  );
}
