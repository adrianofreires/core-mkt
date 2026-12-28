import { useState } from 'react';
import { router } from '@inertiajs/react';
import { CheckboxField, SelectField, currentLocale, t, type MessageKey } from '../../../web/ui-kit';
import { MUTED } from '../records/look';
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
}

type Switch = 'repeat' | 'status' | 'due' | 'done' | 'morning' | 'tomorrow' | 'reply' | 'comment';

interface PreferencesProps {
  chosen: Chosen;
  hours: number[];
  days: number[];
}

const hourText = (hour: number) =>
  new Intl.DateTimeFormat(currentLocale(), { timeStyle: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2026, 0, 1, hour)),
  );

/** What the person receives. Each choice is saved at once. */
export default function NoticePreferences({ chosen: stored, hours, days }: PreferencesProps) {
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

  return (
    <AccountLayout help={t('core.notices.preferences_help')}>
      <Rows>
        <Row title={t('core.notices.group_work')}>
          <CheckboxField
            label={t('core.notices.assigned')}
            hint={t('core.notices.assigned_help')}
            checked
            disabled
            readOnly
          />
          {check('repeat', 'core.notices.repeat')}
        </Row>
        <Row title={t('core.notices.group_comments')} about={t('core.notices.group_comments_help')}>
          <CheckboxField
            label={t('core.notices.mention')}
            hint={t('core.notices.mention_help')}
            checked
            disabled
            readOnly
          />
          {check('reply', 'core.notices.reply')}
          {check('comment', 'core.notices.comment', 'core.notices.comment_help')}
        </Row>
        <Row title={t('core.notices.group_changes')} about={t('core.notices.group_changes_help')}>
          {check('status', 'core.notices.status')}
          {check('due', 'core.notices.due')}
          {check('done', 'core.notices.done', 'core.notices.done_help')}
          <p className={`text-xs ${MUTED}`}>{t('core.notices.joined')}</p>
        </Row>
        <Row title={t('core.notices.group_dates')} about={t('core.notices.group_dates_help')}>
          {check('morning', 'core.notices.morning', 'core.notices.morning_help')}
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
        <Row title={t('core.notices.group_reminders')}>
          <p className="text-sm">{t('core.notices.reminders_help')}</p>
        </Row>
      </Rows>
    </AccountLayout>
  );
}
