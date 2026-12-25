import { Button, IconButton, IconX, t } from '../../../web/ui-kit';
import { FLOATING } from './look';

interface ConflictProps {
  /** Who changed what. */
  text: string;
  onInsist: () => void;
  /** Takes the change of the other person. */
  onDrop: () => void;
}

/** Someone else changed the same thing first, and the person decides which one stays. */
export function Conflict({ text, onInsist, onDrop }: ConflictProps) {
  return (
    <div role="alert" className={`flex max-w-full flex-wrap items-center gap-2 ps-4 text-sm ${FLOATING}`}>
      <span className="min-w-0 flex-1 py-1 text-start max-md:basis-full">
        {text} {t('core.board.not_done')}
      </span>
      <Button onClick={onInsist}>{t('core.board.insist')}</Button>
      <IconButton label={t('core.records.drop_mine')} onClick={onDrop}>
        <IconX />
      </IconButton>
    </div>
  );
}
