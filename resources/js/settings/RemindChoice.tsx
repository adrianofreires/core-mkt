import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, CheckboxField, formatDate, t } from '../../../web/ui-kit';
import { CARD, H2, MUTED } from '../records/look';
import type { Auto } from './AutoChoice';
import { useDraft } from './SectionLayout';

/** The days on which the system reminds the clients, counted from the due date: sdk.PayReminders. */
export interface Reminding extends Auto {
  days: number[];
  offers: number[];
}

interface RemindChoiceProps {
  reminding: Reminding;
  path: string;
  /** The server has pages for the clients, and sends e-mails. */
  maySend: boolean;
}

const nameOf = (day: number) =>
  t('core.invoices.reminding_day', { days: Math.abs(day), when: day < 0 ? 'before' : day > 0 ? 'after' : 'on' });

/** Whether the system reminds the clients of their invoices, and when. */
export function RemindChoice({ reminding, path, maySend }: RemindChoiceProps) {
  const [busy, setBusy] = useState(false);
  const draft = useDraft({ days: reminding.days });
  const { days } = draft.value;
  const send = (next: number[]) =>
    router.post(
      path,
      { days: next },
      { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) },
    );
  const change = (day: number, on: boolean) =>
    draft.set({ days: reminding.offers.filter((one) => (one === day ? on : days.includes(one))) });
  const groups = [
    { title: t('core.invoices.reminding_before'), offers: reminding.offers.filter((day) => day <= 0) },
    { title: t('core.invoices.reminding_after'), offers: reminding.offers.filter((day) => day > 0) },
  ];

  return (
    <section className={`${CARD} space-y-4 p-5 text-sm`}>
      <div className="space-y-1">
        <h3 className={H2}>{t('core.invoices.reminding')}</h3>
        <p className={MUTED}>{t('core.invoices.reminding_about')}</p>
      </div>
      {!maySend && !reminding.on ? (
        <p className={MUTED}>{t('core.invoices.sending_needs')}</p>
      ) : (
        <>
          <div className="grid gap-4 sm:grid-cols-2">
            {groups.map(({ title, offers }) => (
              <fieldset key={title} className="space-y-2">
                <legend className="mb-2 font-medium">{title}</legend>
                {offers.map((day) => (
                  <CheckboxField
                    key={day}
                    label={nameOf(day)}
                    checked={days.includes(day)}
                    disabled={busy || !maySend}
                    onChange={(event) => change(day, event.target.checked)}
                  />
                ))}
              </fieldset>
            ))}
          </div>
          <p className={`text-xs ${MUTED}`}>{t('core.invoices.reminding_days')}</p>
          <div className="flex flex-wrap items-center gap-3">
            {reminding.on && draft.dirty && (
              <Button variant="primary" disabled={busy || days.length === 0} onClick={() => send(days)}>
                {t('core.invoices.reminding_save')}
              </Button>
            )}
            <Button
              disabled={busy || (!reminding.on && days.length === 0)}
              onClick={() => send(reminding.on ? [] : days)}
            >
              {reminding.on ? t('core.ready.turn_off') : t('core.ready.turn_on')}
              <span className="sr-only">: {t('core.invoices.reminding')}</span>
            </Button>
            <p role="status">
              {days.length === 0
                ? t('core.invoices.reminding_one')
                : reminding.on
                  ? t('core.ready.is_on', { name: reminding.by, date: formatDate(reminding.since) })
                  : t('core.ready.is_off')}
            </p>
          </div>
        </>
      )}
    </section>
  );
}
