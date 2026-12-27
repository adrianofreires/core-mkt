import { useState } from 'react';
import { router } from '@inertiajs/react';
import {
  Button,
  Dialog,
  SelectField,
  TextAreaField,
  TextField,
  formatDate,
  isColor,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import { ColorField } from '../../settings/fields';
import { MUTED } from '../look';
import { inTurn } from '../queue';
import type { Stage } from '../types';

const MAX_NAME = 60;
const MAX_ABOUT = 500;

/** What the person writes about a stage. Without an ID, it is a new one. */
export interface StageDraft {
  id?: string;
  name: string;
  about: string;
  color: string;
  start: string;
  due: string;
}

function useSend(address: string, onClose: () => void) {
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const send = (action: string, values: Record<string, string | undefined>) => {
    if (busy) return;
    setBusy(true);
    inTurn((done) =>
      router.post(
        `${address}/actions/${action}`,
        { values: Object.fromEntries(Object.entries(values).map(([name, value]) => [name, value ? [value] : []])) },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
          onError: setErrors,
          onFinish: () => {
            setBusy(false);
            done();
          },
        },
      ),
    );
  };

  return { errors, setErrors, busy, send };
}

interface StageDialogProps {
  address: string;
  draft: StageDraft;
  colors: string[];
  /** The due date of the whole record. */
  end?: string;
  onClose: () => void;
}

export function StageDialog({ address, draft, colors, end, onClose }: StageDialogProps) {
  const [now, setNow] = useState(draft);
  const { errors, setErrors, busy, send } = useSend(address, onClose);
  const put = (part: Partial<StageDraft>) => {
    setErrors({});
    setNow({ ...now, ...part });
  };
  const back = !!now.start && !!now.due && now.due < now.start;

  return (
    <Dialog title={draft.id ? t('core.stages.edit') : t('core.stages.new')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (now.name.trim() && !back && isColor(now.color)) send('stage_save', { ...now });
        }}
      >
        <TextField
          label={t('core.stages.name')}
          autoFocus
          autoComplete="off"
          maxLength={MAX_NAME}
          value={now.name}
          error={errors.name}
          onChange={(event) => put({ name: event.target.value })}
        />
        <TextAreaField
          label={t('core.stages.about')}
          rows={2}
          maxLength={MAX_ABOUT}
          value={now.about}
          error={errors.about}
          onChange={(event) => put({ about: event.target.value })}
        />
        <div className="grid grid-cols-2 gap-2">
          <TextField
            label={t('core.board.start')}
            type="date"
            value={now.start}
            error={errors.start}
            onChange={(event) => put({ start: event.target.value })}
          />
          <TextField
            label={t('core.board.due')}
            type="date"
            value={now.due}
            error={errors.due ?? (back ? t('core.board.before_start') : undefined)}
            onChange={(event) => put({ due: event.target.value })}
          />
        </div>
        {!!end && now.due > end && (
          <p className={`-mt-2 text-xs ${MUTED}`}>{t('core.stages.past_end', { date: formatDate(end) })}</p>
        )}
        <ColorField
          label={t('core.brand.color')}
          value={now.color}
          error={errors.color}
          suggested={colors}
          onChange={(color) => put({ color })}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="primary" disabled={!now.name.trim() || back || !isColor(now.color) || busy}>
            {draft.id ? t('core.records.save') : t('core.stages.create')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface DeleteStageDialogProps {
  address: string;
  texts: string;
  stage: Stage;
  others: Stage[];
  onClose: () => void;
}

/** What is in a stage stays when it goes away. */
export function DeleteStageDialog({ address, texts, stage, others, onClose }: DeleteStageDialogProps) {
  const [to, setTo] = useState('');
  const { errors, busy, send } = useSend(address, onClose);

  return (
    <Dialog title={t('core.stages.delete_question', { name: stage.name })} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          send('stage_delete', { id: stage.id, to });
        }}
      >
        {stage.total > 0 ? (
          <SelectField
            label={moduleText(`${texts}stages_keep`, { count: stage.total })}
            value={to}
            error={Object.values(errors)[0]}
            onChange={(event) => setTo(event.target.value)}
          >
            <option value="">{t('core.stages.loose')}</option>
            {others.map((one) => (
              <option key={one.id} value={one.id}>
                {one.name}
              </option>
            ))}
          </SelectField>
        ) : (
          <p className="text-sm">{t('core.stages.delete_empty')}</p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button type="submit" variant="danger" disabled={busy}>
            {t('core.stages.delete')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
