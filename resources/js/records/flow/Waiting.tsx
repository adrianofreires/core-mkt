import { IconCalendar, IconLock, formatDate, formatList, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import type { FlowStep, Step, Waits } from '../types';
import { skipped, spanOf, useWorkdays } from '../workdays';

export const waitText = ({ title, people }: Waits) =>
  people.length > 0
    ? t('core.flow.waits_of', { name: title, people: formatList(people) })
    : t('core.flow.waits', { name: title });

/** The step that has to end before this one. */
export function WaitsFor({ waits, icon }: { waits: Waits; icon?: boolean }) {
  return (
    <span className={`flex items-start gap-1 text-xs ${MUTED}`}>
      {icon && <IconLock className="mt-0.5 size-3.5 shrink-0" />}
      <bdi className="min-w-0 break-words">{waitText(waits)}</bdi>
    </span>
  );
}

/** Why an open step is not like the others: someone sent it back, or let it start early. */
export function StepNotes({ step: { waits, freed, back } }: { step: Step }) {
  return (
    <>
      {waits && !freed && <WaitsFor waits={waits} />}
      {waits && freed && (
        <p className={`text-xs ${MUTED}`}>
          <bdi>{t('core.flow.freed', { name: waits.title })}</bdi>
        </p>
      )}
      {back && (
        <p
          dir="auto"
          className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm break-words whitespace-pre-line"
        >
          <strong className="font-medium">{t('core.flow.back_by', { name: back.person })}</strong> {back.why}
        </p>
      )}
    </>
  );
}

/** The steps that a record would get. */
export function StepList({ steps }: { steps: FlowStep[] }) {
  const calendar = useWorkdays();
  const [from, to] = [steps[0]?.start, steps[steps.length - 1]?.due];
  const holidays = from && to ? skipped(calendar, from, to) : [];

  return (
    <div className="space-y-2.5">
      <ol className="space-y-1.5 text-start text-sm">
        {steps.map((step, at) => (
          <li key={at} className="flex items-baseline gap-2">
            <span className={`text-xs tabular-nums ${MUTED}`}>{at + 1}</span>
            <span className="min-w-0 flex-1 break-words">
              <bdi>{step.title}</bdi> <bdi className={`text-xs ${MUTED}`}>{step.who || t('core.flow.nobody')}</bdi>
            </span>
            {step.due && (
              <span className={`text-xs whitespace-nowrap tabular-nums ${MUTED}`}>{formatDate(step.due)}</span>
            )}
          </li>
        ))}
      </ol>
      {holidays.length > 0 && (
        <p className={`flex items-start gap-1.5 text-start text-xs ${MUTED}`}>
          <IconCalendar className="mt-px size-3.5 shrink-0" />
          <bdi className="min-w-0 break-words">
            {t('core.flow.skips', {
              holidays: formatList(holidays.map((one) => `${one.name} (${spanOf(one)})`)),
            })}
          </bdi>
        </p>
      )}
    </div>
  );
}
