import { currentLocale, formatList, moduleText, t, type MessageKey } from '../../../web/ui-kit';

// The types of internal/core/automations/store.go, as the server sends them.

export const AUTOMATIONS = '/app/settings/automations';

export type Repeat = 'once' | 'week' | 'day';

export interface RuleSettings {
  hour: number;
  days: number;
  repeat: Repeat | '';
  checks: string[];
  to: string[];
  people: string[];
  hours: number;
}

export interface Person {
  name: string;
  count: number;
}

export interface Run {
  id: string;
  at: string;
  /** Who asked for it, or empty for the clock. */
  by: string;
  failed: boolean;
  told: Person[];
  already: number;
}

export interface Automation {
  id: string;
  kind: 'records' | 'empty' | 'timer';
  /** The starts of the keys of its texts and of those of its roles. */
  texts: string;
  roots: string;
  group: string;
  count: string;
  enabled: boolean;
  settings: RuleSettings;
  days: number[];
  repeats: boolean;
  checks: string[];
  roles: { name: string; hint: string; morning: boolean }[];
  others: string[];
  last: Run | null;
  next: { day: string; hour: number; retry: string } | null;
}

export const REPEATS: Record<Repeat, MessageKey> = {
  once: 'core.automations.repeat_once',
  week: 'core.automations.repeat_week',
  day: 'core.automations.repeat_day',
};

export const hourText = (hour: number) =>
  new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2000, 0, 1, hour)),
  );

export const timeText = (at: string, timeZone: string) =>
  new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone }).format(new Date(at));

/** What a rule that is on does, in one sentence. */
export function sentenceOf({ kind, texts, roots, repeats, settings, others }: Automation): string {
  if (kind === 'timer') return t('core.automations.timer_at', { hours: settings.hours });
  const hour = hourText(settings.hour);
  if (kind === 'empty') return t('core.automations.own_at', { hour });
  const people = [...settings.to.map((role) => moduleText(`${roots}${role}_told`)), ...others];

  return t('core.automations.at', {
    when: repeats
      ? t(settings.repeat === 'once' ? 'core.automations.when_once' : REPEATS[settings.repeat || 'week'])
      : moduleText(`${texts}_when`, { days: settings.days }),
    hour,
    people: people.length > 0 ? formatList(people) : t('core.automations.nobody_yet'),
  });
}

export const resultOf = ({ failed, told }: Run) =>
  failed
    ? t('core.automations.failed')
    : told.length > 0
      ? t('core.automations.sent', { count: told.length })
      : t('core.automations.quiet');
