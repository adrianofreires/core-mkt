import { formatDate, formatList, moduleText, t } from '../../../web/ui-kit';
import type { Pile, RuleSaid, Said, Told } from './types';

/** What someone did, without the name. */
export function saidText(one: Said): string {
  const value = (text?: string, label?: string) =>
    label ? moduleText(label) : one.dates && text ? formatDate(text) : (text ?? '');

  return moduleText(one.label, {
    from: value(one.from, one.from_label),
    to: value(one.to, one.to_label),
    count: one.count ?? 0,
  });
}

/** What a notice says after the names of who did it, or on its own when nobody did. */
export function noticeText(one: Told): string {
  if (one.kind === 'morning') return formatList((one.work ?? []).flatMap(pileTexts));
  if (one.kind === 'reminder') return one.text ?? '';
  if (one.kind === 'timer') return t('core.notices.said_timer', { hours: one.hours || 8 });
  if (one.kind === 'automation') return ruleText(one.rule);
  if (one.kind === 'deadline') return moduleText(`${one.texts}notice_deadline`, { days: one.days });
  if (one.kind === 'mention') return t('core.notices.said_mention');
  if (one.kind === 'everyone') return t('core.notices.said_everyone');
  if (one.kind === 'reply') return t('core.notices.said_reply');
  if (
    one.kind === 'client_wrote' ||
    one.kind === 'client_sent' ||
    one.kind === 'access_sent' ||
    one.kind === 'access_changed' ||
    one.kind === 'access_erased' ||
    one.kind === 'company_asked' ||
    one.kind === 'channels_changed'
  )
    return t(`core.notices.said_${one.kind}`, { count: one.changes || 1 });
  if (one.kind === 'comment') {
    const count = one.changes || 1;

    return t(one.who.length > 1 && count > 1 ? 'core.notices.said_comments_many' : 'core.notices.said_comment', {
      count,
    });
  }
  if ((one.changes ?? 0) > 1) {
    const words = one.who.length === 0 ? 'changes_alone' : one.who.length > 1 ? 'changes_many' : 'changes';

    return t(`core.notices.${words}`, { count: one.changes ?? 0 });
  }
  if (one.lines.length === 1 && !one.records) return saidText(one.lines[0]);

  return moduleText(`${one.texts}notice_${one.kind}`, { count: one.records || 1 });
}

function ruleText(rule?: RuleSaid): string {
  if (!rule?.texts) return t('core.notices.from_agency');

  return moduleText(`${rule.texts}_told`, { count: rule.count, days: rule.days, date: formatDate(rule.on) });
}

/** A record that a rule found, with why. */
export function ruleItemText({ title, due, checks }: RuleSaid['items'][number], { texts, on }: RuleSaid): string {
  if (checks.length > 0) {
    return t('core.notices.lacks', {
      title,
      what: formatList(checks.map((check) => moduleText(`${texts}_${check}_told`))),
    });
  }
  if (!due) return title;
  if (due < on) return t('core.notices.late_since', { title, date: formatDate(due) });

  return due === on
    ? t('core.notices.due_today', { title })
    : t('core.notices.due_on', { title, date: formatDate(due) });
}

function pileTexts({ texts, today, late, tomorrow }: Pile): string[] {
  const found: string[] = [];
  for (const [name, count] of Object.entries({ day_today: today, day_late: late, day_tomorrow: tomorrow })) {
    // Only the first one names what it counts.
    if (count > 0) found.push(moduleText(`${texts}${name}`, { count, first: found.length === 0 ? 'yes' : 'no' }));
  }

  return found;
}

/** A record of a summary, with why it is there. */
export function itemText(item: Pile['items'][number], on: string): string {
  if (item.due < on) return t('core.notices.late_since', { title: item.title, date: formatDate(item.due) });

  return t(item.due === on ? 'core.notices.due_today' : 'core.notices.due_tomorrow', { title: item.title });
}
