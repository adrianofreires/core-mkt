import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { CheckboxField, SelectField, currentLocale, t, type MessageKey } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { BrowserNotices, useKinds } from '../push/parts';
import type { Browsers } from '../push/push';
import { inTurn } from '../records/queue';
import { AccountLayout } from '../settings/SectionLayout';
import { Row, Rows } from '../settings/parts';

interface Chosen {
  repeat: boolean;
  status: boolean;
  due: boolean;
  done: boolean;
  morning: boolean;
  reply: boolean;
  comment: boolean;
  hour: number;
  every_day: boolean;
  tomorrow: boolean;
  days: number;
  mail_assigned: boolean;
  mail_mention: boolean;
  mail_morning: boolean;
  mail_announcement: boolean;
}

type Switch = 'repeat' | 'status' | 'due' | 'done' | 'morning' | 'tomorrow' | 'reply' | 'comment';

interface PreferencesProps {
  chosen: Chosen;
  hours: number[];
  days: number[];
  push: Browsers;
  /** Whether this installation sends e-mails. */
  mailAvailable: boolean;
}

const MAIL_HELP: Record<'assigned' | 'mention' | 'morning' | 'announcement', MessageKey> = {
  assigned: 'core.notices.mail_assigned_help',
  mention: 'core.notices.mail_mention_help',
  morning: 'core.notices.mail_morning_help',
  announcement: 'core.notices.mail_announcement_help',
};

const hourText = (hour: number) =>
  new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2026, 0, 1, hour)),
  );

/** What the person receives. Each choice is saved at once. */
export default function NoticePreferences({ chosen: stored, hours, days, push, mailAvailable }: PreferencesProps) {
  const { user, mailsOff } = usePage<SharedProps>().props;
  const [chosen, setChosen] = useState(stored);
  const put = (part: Partial<Chosen>) => {
    const next = { ...chosen, ...part };
    setChosen(next);
    inTurn((done) =>
      router.put(
        '/app/notices/preferences',
        { ...next },
        {
          only: ['chosen'],
          preserveScroll: true,
          preserveState: true,
          onHttpException: () => setChosen(chosen),
          onNetworkError: () => setChosen(chosen),
          onFinish: done,
        },
      ),
    );
  };
  const check = (name: Switch, label: MessageKey, hint?: MessageKey) => (
    <CheckboxField
      label={t(label)}
      hint={hint && t(hint)}
      checked={chosen[name]}
      onChange={(event) => put({ [name]: event.target.checked })}
    />
  );

  /** Whether a notice also goes by e-mail, which the agency may have turned off for everyone. */
  const mail = (kind: keyof typeof MAIL_HELP) => {
    const off = mailsOff.includes(kind) || !mailAvailable;
    let hint = MAIL_HELP[kind];
    if (!mailAvailable) hint = 'core.auth.mail_unavailable';
    else if (off) hint = 'core.notices.mail_off';

    return (
      <div className="ps-7">
        <CheckboxField
          label={t('core.notices.mail')}
          hint={t(hint)}
          disabled={off}
          checked={!off && chosen[`mail_${kind}`]}
          onChange={(event) => put({ [`mail_${kind}`]: event.target.checked })}
        />
      </div>
    );
  };

  const kinds = useKinds(push);
  /** Whether it also goes to the browsers of the person. */
  const browser = (kind: string) => (
    <div className="ps-7">
      <CheckboxField
        label={t('core.push.also')}
        hint={kinds.any || kind !== 'assigned' ? undefined : t('core.push.also_first')}
        disabled={!kinds.any}
        checked={kinds.has(kind)}
        onChange={(event) => kinds.choose(kind, event.target.checked)}
      />
    </div>
  );

  return (
    <AccountLayout help={t('core.notices.preferences_help')}>
      <p className={`text-start text-sm break-words ${MUTED}`}>{t('core.notices.mails_to', { email: user.email })}</p>
      <Rows>
        <Row title={t('core.push.title')} about={t('core.push.title_about')}>
          <BrowserNotices browsers={push} only={['push']} always={t('core.push.reminders_always')} />
        </Row>
        <Row title={t('core.notices.group_work')}>
          <CheckboxField
            label={t('core.notices.assigned')}
            hint={t('core.notices.assigned_help')}
            checked
            disabled
            readOnly
          />
          {mail('assigned')}
          {browser('assigned')}
          {check('repeat', 'core.notices.repeat')}
        </Row>
        <Row title={t('core.notices.group_comments')}>
          <CheckboxField
            label={t('core.notices.mention')}
            hint={t('core.notices.mention_help')}
            checked
            disabled
            readOnly
          />
          {mail('mention')}
          {browser('mention')}
          {check('reply', 'core.notices.reply')}
          {chosen.reply && browser('reply')}
          {check('comment', 'core.notices.comment', 'core.notices.comment_help')}
        </Row>
        <Row title={t('core.push.group_clients')} about={t('core.push.group_clients_about')}>
          <CheckboxField
            label={t('core.push.clients')}
            hint={t('core.push.clients_always')}
            checked
            disabled
            readOnly
          />
          {browser('client')}
        </Row>
        <Row title={t('core.notices.group_changes')} about={t('core.notices.group_changes_help')}>
          {check('status', 'core.notices.status')}
          {check('due', 'core.notices.due')}
          {check('done', 'core.notices.done', 'core.notices.done_help')}
          <p className={`text-xs ${MUTED}`}>{t('core.notices.joined')}</p>
        </Row>
        <Row title={t('core.notices.group_dates')} about={t('core.notices.group_dates_help')}>
          {check('morning', 'core.notices.morning', 'core.notices.morning_help')}
          {chosen.morning && mail('morning')}
          {chosen.morning && browser('morning')}
          {chosen.morning && (
            <div className="grid gap-4 ps-7 sm:grid-cols-2">
              <SelectField
                label={t('core.notices.hour')}
                value={chosen.hour}
                onChange={(event) => put({ hour: Number(event.target.value) })}
              >
                {hours.map((hour) => (
                  <option key={hour} value={hour}>
                    {hourText(hour)}
                  </option>
                ))}
              </SelectField>
              <SelectField
                label={t('core.notices.weekdays')}
                value={chosen.every_day ? 'all' : 'work'}
                hint={chosen.every_day ? undefined : t('core.notices.weekdays_help')}
                onChange={(event) => put({ every_day: event.target.value === 'all' })}
              >
                <option value="work">{t('core.notices.weekdays_work')}</option>
                <option value="all">{t('core.notices.weekdays_all')}</option>
              </SelectField>
              {!chosen.every_day && (
                <p className={`text-start text-xs sm:col-span-2 ${MUTED}`}>{t('core.notices.holidays_help')}</p>
              )}
              <div className="sm:col-span-2">{check('tomorrow', 'core.notices.tomorrow')}</div>
              <div className="sm:col-span-2">
                <SelectField
                  label={t('core.notices.deadline')}
                  value={chosen.days}
                  onChange={(event) => put({ days: Number(event.target.value) })}
                >
                  {days.map((count) => (
                    <option key={count} value={count}>
                      {t('core.notices.deadline_days', { count })}
                    </option>
                  ))}
                </SelectField>
              </div>
            </div>
          )}
        </Row>
        <Row title={t('core.announcements.title')} about={t('core.notices.group_announcements_help')}>
          {mail('announcement')}
          {browser('announcement')}
        </Row>
        <Row title={t('core.notices.group_reminders')}>
          <p className="text-sm">{t('core.notices.reminders_help')}</p>
          {browser('reminder')}
        </Row>
      </Rows>
    </AccountLayout>
  );
}
