import { Button, Dialog, IconChevronRight, formatDate, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import type { Moves } from '../types';

interface MovesDialogProps {
  moves: Moves;
  onMove: () => void;
  onKeep: () => void;
  onClose: () => void;
}

/** The new dates of the steps after one that ends later. The person decides. */
export function MovesDialog({ moves, onMove, onKeep, onClose }: MovesDialogProps) {
  return (
    <Dialog title={t('core.flow.move_title')} onClose={onClose}>
      <p className="text-sm">
        {t(moves.done ? 'core.flow.ended_late' : 'core.flow.ends_later', {
          name: moves.step,
          date: formatDate(moves.day),
        })}{' '}
        {t('core.flow.move_why')}
      </p>
      <ul className="max-h-72 divide-y divide-[var(--border-subtle)] overflow-y-auto rounded-md border border-[var(--border-subtle)] text-start text-sm">
        {moves.list.map((one, at) => (
          <li key={at} className="px-3 py-2">
            <bdi className="block font-medium break-words">{one.title}</bdi>
            <span className="flex flex-wrap items-center gap-x-2 text-xs tabular-nums">
              <span className={MUTED}>{formatDate(one.from)}</span>
              <span className="sr-only">{t('core.templates.day_to')}</span>
              <IconChevronRight className="size-3 rtl:rotate-180" />
              {formatDate(one.to)}
            </span>
          </li>
        ))}
      </ul>
      {moves.ends && (
        <p className="text-sm">
          {t('core.flow.move_ends', { date: formatDate(moves.ends), before: formatDate(moves.due ?? '') })}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button onClick={onKeep}>{t('core.flow.keep')}</Button>
        <Button variant="primary" onClick={onMove}>
          {t('core.flow.move')}
        </Button>
      </div>
    </Dialog>
  );
}
