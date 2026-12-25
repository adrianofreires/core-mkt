import { Button, Dialog, moduleText, t } from '../../../web/ui-kit';
import { openParts } from './parts';
import { People, StatusIcon } from './RecordCell';
import type { Row, Status } from './types';

interface FinishDialogProps {
  record: Pick<Row, 'title' | 'parts' | 'pending'>;
  statuses: Status[];
  texts: string;
  onAll: () => void;
  onOnly: () => void;
  onClose: () => void;
}

/** Before finishing a record that has open parts. */
export function FinishDialog({ record, statuses, texts, onAll, onOnly, onClose }: FinishDialogProps) {
  const open = openParts(record, statuses);

  return (
    <Dialog title={t('core.records.finish_named', { name: record.title })} onClose={onClose}>
      <p className="text-sm">{moduleText(`${texts}parts_open`, { count: open.length })}</p>
      <ul className="max-h-56 space-y-2 overflow-y-auto text-sm">
        {open.map((part) => {
          const status = statuses.find((one) => one.value === part.status);

          return (
            <li key={part.id} className="flex items-center gap-2.5">
              {status && <StatusIcon status={status} />}
              <bdi className="min-w-0 flex-1 break-words">{part.title}</bdi>
              <People names={part.people ?? []} compact />
            </li>
          );
        })}
      </ul>
      {!!record.pending && (
        <p className="text-sm">{t('core.records.finish_pending', { count: record.pending, name: record.title })}</p>
      )}
      <div className="flex flex-col gap-2">
        <Button variant="primary" onClick={onAll}>
          {t('core.records.finish_all')}
        </Button>
        <Button onClick={onOnly}>{moduleText(`${texts}finish_only`)}</Button>
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
      </div>
    </Dialog>
  );
}
