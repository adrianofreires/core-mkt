import { currentLocale, formatDateTime, t } from '../../../web/ui-kit';

/** How long ago a notice came, or its time, with the day too when the group of the list does not say it. */
export function stampOf(at: Date, timeZone: string, withDay: boolean): string {
  const minutes = Math.floor((Date.now() - at.getTime()) / 60_000);
  if (minutes < 1) return t('core.notices.now');
  if (minutes < 60) return t('core.notices.minutes', { count: minutes });
  if (withDay) return formatDateTime(at, timeZone);

  return new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone }).format(at);
}
