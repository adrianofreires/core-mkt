import { useState } from 'react';
import { Button, Dialog, formatList, moduleText, t } from '../../../../web/ui-kit';
import { LeftOut, type Left } from '../BulkDialog';
import { undo, type Count } from './server';

export const countsText = (counts: Count[]) =>
  formatList(counts.map((one) => moduleText(`${one.texts}count`, { count: one.count })));

interface UndoProps {
  past: { id: string; path: string; counts: Count[] };
  onClose: () => void;
  /** Runs once the records are gone, while the dialog still shows what stayed. */
  onDone: (left: Left[]) => void;
}

/** Asks before it takes an import back, and then shows what stayed because someone changed it. */
export const Undo = ({ past, ...props }: UndoProps) => (
  <TakeBack
    question={t('core.import.undo_question')}
    help={t('core.import.undo_help', { records: countsText(past.counts) })}
    confirm={t('core.import.undo_import')}
    done={t('core.import.undone')}
    run={() => undo(past.path, past.id)}
    {...props}
  />
);

interface TakeBackProps extends Pick<UndoProps, 'onClose' | 'onDone'> {
  question: string;
  help: string;
  confirm: string;
  /** The title of what stayed. */
  done: string;
  run: () => Promise<{ left: Left[] }>;
}

export function TakeBack({ question, help, confirm, done, run, onClose, onDone }: TakeBackProps) {
  const [left, setLeft] = useState<Left[]>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  const start = () => {
    setBusy(true);
    setFailed(false);
    run()
      .then((answer) => {
        onDone(answer.left);
        if (answer.left.length) setLeft(answer.left);
        else onClose();
      })
      .catch(() => setFailed(true))
      .finally(() => setBusy(false));
  };

  return (
    <Dialog title={left ? done : question} onClose={onClose}>
      <div className="space-y-4 text-sm">
        {left ? (
          <>
            <p>{t('core.import.undone_left')}</p>
            <LeftOut
              left={left}
              open
              title={t('core.import.stayed', {
                count: left.reduce((sum, one) => sum + one.count, 0),
              })}
            />
            <Button onClick={onClose}>{t('core.import.close')}</Button>
          </>
        ) : (
          <>
            <p>{help}</p>
            {failed && (
              <p role="alert" className="text-[var(--status-danger)]">
                {t('core.bulk.failed')}
              </p>
            )}
            <div className="flex flex-wrap gap-2">
              <Button variant="danger" disabled={busy} onClick={start}>
                {confirm}
              </Button>
              <Button variant="ghost" onClick={onClose}>
                {t('core.form.cancel')}
              </Button>
            </div>
          </>
        )}
      </div>
    </Dialog>
  );
}
