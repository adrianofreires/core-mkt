import { IconCalendar, IconGantt, IconKanban, IconList, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import type { View } from '../types';

interface ViewSwitchProps {
  views: View[];
  value?: View;
  onChange: (view?: View) => void;
}

const ICONS = { board: IconKanban, calendar: IconCalendar, timeline: IconGantt };

/** The ways to look at the same records. */
export function ViewSwitch({ views, value, onChange }: ViewSwitchProps) {
  const names: Record<View, string> = {
    board: t('core.views.board'),
    calendar: t('core.views.calendar'),
    timeline: t('core.views.timeline'),
  };
  const choice = (view: View | undefined, name: string, Icon: typeof IconList) => (
    <button
      key={name}
      type="button"
      aria-pressed={value === view}
      onClick={() => {
        if (value !== view) onChange(view);
      }}
      className={`inline-flex min-h-[34px] items-center justify-center gap-1.5 rounded px-2.5 text-[13px] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11 max-md:flex-1 max-md:px-1 ${
        value === view ? 'bg-[var(--surface-subtle)] font-medium' : `hover:text-[var(--text-primary)] ${MUTED}`
      }`}
    >
      <Icon className="size-4 max-md:hidden" />
      {name}
    </button>
  );

  return (
    <div
      role="group"
      aria-label={t('core.views.label')}
      className="inline-flex rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-0.5 max-md:order-first max-md:flex max-md:w-full"
    >
      {choice(undefined, t('core.views.list'), IconList)}
      {views.map((view) => choice(view, names[view], ICONS[view]))}
    </div>
  );
}
