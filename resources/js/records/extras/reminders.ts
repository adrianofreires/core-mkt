import { currentLocale, moduleText, t } from '../../../../web/ui-kit';

/** A reminder that has not come yet: Pending of internal/core/notices. */
export interface Reminder {
  id: string;
  text: string;
  /** A civil date and an hour of the agency. */
  day: string;
  clock: string;
  before: number | null;
  by_mail: boolean;
  to?: string;
  from?: string;
  title?: string;
  place?: string;
  path?: string;
  texts?: string;
}

/** What the person keeps about a record: About of internal/core/notices. */
export interface About {
  key: string;
  reminders: Reminder[];
  due: string;
  muted: boolean;
}

/** Such as "Mon, 03/12, 09:00". */
export function moment(day: string, clock: string): string {
  const format = new Intl.DateTimeFormat(currentLocale(), {
    weekday: 'short',
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: 'UTC',
  });

  return format.format(new Date(`${day}T${clock}:00Z`));
}

/** A day of the next weeks, without its year, such as 03/12. */
export const shortDate = (date: string) =>
  new Intl.DateTimeFormat(currentLocale(), { day: '2-digit', month: '2-digit', timeZone: 'UTC' }).format(
    new Date(`${date}T00:00:00Z`),
  );

export const beforeText = (texts: string, count: number) => moduleText(`${texts}before`, { count });

/** When it comes, for whom, and how, on one line. */
export function reminderLine(one: Reminder, texts = one.texts): string {
  const before = one.before !== null && texts ? beforeText(texts, one.before) : '';

  return [
    moment(one.day, one.clock),
    before && before[0].toLocaleLowerCase() + before.slice(1),
    one.to ? t('core.reminders.for', { name: one.to }) : one.from && t('core.reminders.from', { name: one.from }),
    one.by_mail && t('core.reminders.also_mail'),
  ]
    .filter(Boolean)
    .join(', ');
}
