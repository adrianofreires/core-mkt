import { useState } from 'react';
import { Button, IconLock, t } from '../../../../web/ui-kit';
import { CARD } from '../look';
import type { Step } from '../types';
import { BackDialog, FreeDialog } from './FlowPanel';
import { StepNotes } from './Waiting';

interface StepCardProps {
  step: Step;
  title: string;
  run: (action: string, values?: Record<string, string[]>) => void;
}

/** On the page of a step: whether its turn has come, why it came back, and what the person may do about it. */
export function StepCard({ step, title, run }: StepCardProps) {
  const [ask, setAsk] = useState<'back' | 'free'>();
  const waits = !!step.waits && !step.freed;
  if (!step.waits && !step.back && !step.before?.length) return null;

  return (
    <section aria-label={t('core.flow.title')} className={`${CARD} flex flex-wrap items-center gap-3 p-5 text-start`}>
      {waits && <IconLock className="size-[18px] shrink-0" />}
      <div className="min-w-0 flex-1 basis-56 space-y-2">
        {waits && <p className="text-sm font-medium">{t('core.flow.not_yet')}</p>}
        <StepNotes step={step} />
        {!step.waits && !step.back && <p className="text-sm font-medium">{t('core.flow.your_turn')}</p>}
      </div>
      {step.frees && <Button onClick={() => setAsk('free')}>{t('core.flow.free')}</Button>}
      {!!step.before?.length && <Button onClick={() => setAsk('back')}>{t('core.flow.back')}</Button>}
      {ask === 'free' && (
        <FreeDialog
          title={title}
          before={step.waits?.title ?? ''}
          onFree={() => {
            setAsk(undefined);
            run('step_free');
          }}
          onClose={() => setAsk(undefined)}
        />
      )}
      {ask === 'back' && (
        <BackDialog
          title={title}
          step={step}
          onSend={(values) => {
            setAsk(undefined);
            run('step_back', values);
          }}
          onClose={() => setAsk(undefined)}
        />
      )}
    </section>
  );
}
