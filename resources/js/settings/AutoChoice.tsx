import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, formatDate, t } from '../../../web/ui-kit';
import { CARD, H2, MUTED } from '../records/look';

/** Whether the system does something on its own, and who let it: sdk.ReadyAuto. */
export interface Auto {
  on: boolean;
  by: string;
  since: string;
}

interface AutoChoiceProps {
  title: string;
  about: string;
  auto: Auto;
  /** Where the answer goes. */
  path: string;
  /** Why nobody can turn it on yet. What is on can always be turned off. */
  needs?: string;
}

/** Something that the system only does on its own after a person turns it on. */
export function AutoChoice({ title, about, auto, path, needs }: AutoChoiceProps) {
  const [busy, setBusy] = useState(false);
  const turn = () =>
    router.post(
      path,
      { on: !auto.on },
      { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) },
    );

  return (
    <section className={`${CARD} space-y-3 p-5 text-sm`}>
      <div className="space-y-1">
        <h3 className={H2}>{title}</h3>
        <p className={MUTED}>{about}</p>
      </div>
      {needs && !auto.on ? (
        <p className={MUTED}>{needs}</p>
      ) : (
        <div className="flex flex-wrap items-center gap-3">
          <Button disabled={busy} onClick={turn}>
            {auto.on ? t('core.ready.turn_off') : t('core.ready.turn_on')}
            <span className="sr-only">: {title}</span>
          </Button>
          <p role="status">
            {auto.on ? t('core.ready.is_on', { name: auto.by, date: formatDate(auto.since) }) : t('core.ready.is_off')}
          </p>
        </div>
      )}
    </section>
  );
}
