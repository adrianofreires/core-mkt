import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconChevronLeft,
  PeopleField,
  SelectField,
  Switch,
  formatDate,
  formatDateTime,
  moduleText,
  t,
} from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { todayIn } from '../records/repeat';
import { RunDialog, Runs } from '../settings/AutomationRuns';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import {
  AUTOMATIONS,
  REPEATS,
  hourText,
  timeText,
  type Automation,
  type Repeat,
  type Run,
  type RuleSettings,
} from '../settings/automations';
import { Row, Rows, SaveBar } from '../settings/parts';

const HOURS = Array.from({ length: 12 }, (_, index) => index + 7);

interface SettingsAutomationProps {
  automation: Automation;
  runs: Run[];
  more: boolean;
  team: { value: string; label: string }[];
  timerHours: number[];
}

/** The page of a rule: when it runs, who hears of it, and what it did. */
export default function SettingsAutomation({ automation, runs, more, team, timerHours }: SettingsAutomationProps) {
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { kind, texts, settings, enabled, next } = automation;
  const path = `${AUTOMATIONS}/${automation.id}`;
  const draft = useDraft<RuleSettings>(settings);
  const { value } = draft;
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const nothing = automation.checks.length > 0 && value.checks.length === 0;
  const nobody = kind === 'records' && value.to.length + value.people.length === 0;
  const wait = { preserveScroll: true, onStart: () => setBusy(true), onFinish: () => setBusy(false) };
  const toggle = (list: string[], one: string, on: boolean) =>
    on ? [...list, one] : list.filter((other) => other !== one);
  const failed = runs[0]?.failed ? runs[0] : undefined;

  let coming = t('core.automations.next_off');
  if (kind === 'timer') coming = t('core.automations.always');
  else if (enabled && next) {
    const hour = next.retry ? timeText(next.retry, agency.timeZone) : hourText(next.hour);
    coming =
      next.day === todayIn(agency.timeZone)
        ? t('core.automations.next_today', { hour })
        : t('core.automations.next', { date: formatDate(next.day), hour });
  }

  return (
    <SettingsLayout
      title={moduleText(texts)}
      help={moduleText(`${texts}_about`)}
      action={
        <span className="flex shrink-0 items-center text-sm">
          <span aria-hidden="true">{t(enabled ? 'core.automations.on' : 'core.automations.off')}</span>
          <Switch
            on={enabled}
            label={moduleText(texts)}
            disabled={busy}
            onChange={(on) => router.put(`${path}/enabled`, { on, list: false }, wait)}
          />
        </span>
      }
    >
      <Link
        href={AUTOMATIONS}
        className={`-ms-1 inline-flex min-h-9 items-center gap-1 rounded text-sm hover:text-[var(--text-primary)] max-md:min-h-11 ${MUTED}`}
      >
        <IconChevronLeft className="size-4 rtl:-scale-x-100" />
        {t('core.automations.all')}
      </Link>
      {failed && (
        <div role="alert" className="space-y-2 rounded-md bg-[var(--status-danger-soft)] p-4 text-start text-sm">
          <p className="font-medium">
            {t('core.automations.failed_title', { moment: formatDateTime(failed.at, agency.timeZone) })}
          </p>
          <p>
            {next?.retry
              ? t('core.automations.failed_retry', { time: timeText(next.retry, agency.timeZone) })
              : t('core.automations.failed_last')}
          </p>
          <Button onClick={() => setAsking(true)}>{t('core.automations.retry')}</Button>
        </div>
      )}
      <Rows>
        <Row
          title={t('core.automations.when')}
          about={t(kind === 'timer' ? 'core.automations.when_any' : 'core.automations.when_help')}
        >
          {kind === 'timer' && (
            <SelectField
              label={t('core.hours.rule_timer_after')}
              hint={t('core.hours.rule_timer_help')}
              value={value.hours}
              onChange={(event) => draft.set({ hours: Number(event.target.value) })}
            >
              {timerHours.map((hours) => (
                <option key={hours} value={hours}>
                  {t('core.hours.rule_timer_hours', { hours })}
                </option>
              ))}
            </SelectField>
          )}
          {automation.checks.length > 0 && (
            <fieldset className="space-y-2">
              <legend className="mb-2 text-sm font-medium">{t('core.automations.look_for')}</legend>
              {automation.checks.map((check) => (
                <CheckboxField
                  key={check}
                  label={moduleText(`${texts}_${check}`)}
                  checked={value.checks.includes(check)}
                  onChange={(event) => {
                    const chosen = toggle(value.checks, check, event.target.checked);
                    // In the order of the rule, or what is the same would look like a change.
                    draft.set({ checks: automation.checks.filter((one) => chosen.includes(one)) });
                  }}
                />
              ))}
              {nothing && <Missing>{t('core.automations.nothing')}</Missing>}
            </fieldset>
          )}
          {kind !== 'timer' && (
            <div className="grid items-start gap-4 sm:grid-cols-2">
              {automation.days.length > 0 && (
                <SelectField
                  label={moduleText(`${texts}_days`)}
                  value={value.days}
                  onChange={(event) => draft.set({ days: Number(event.target.value) })}
                >
                  {automation.days.map((days) => (
                    <option key={days} value={days}>
                      {moduleText(`${texts}_days_option`, { days })}
                    </option>
                  ))}
                </SelectField>
              )}
              {automation.repeats && (
                <SelectField
                  label={t('core.automations.repeat')}
                  value={value.repeat}
                  onChange={(event) => draft.set({ repeat: event.target.value as Repeat })}
                >
                  {(Object.keys(REPEATS) as Repeat[]).map((repeat) => (
                    <option key={repeat} value={repeat}>
                      {t(REPEATS[repeat])}
                    </option>
                  ))}
                </SelectField>
              )}
              <SelectField
                label={t('core.automations.hour')}
                value={value.hour}
                onChange={(event) => draft.set({ hour: Number(event.target.value) })}
              >
                {HOURS.map((hour) => (
                  <option key={hour} value={hour}>
                    {hourText(hour)}
                  </option>
                ))}
              </SelectField>
            </div>
          )}
          {kind === 'records' && !automation.repeats && (
            <p className={`text-xs ${MUTED}`}>{moduleText(`${texts}_once`)}</p>
          )}
          {kind === 'empty' && <p className={`text-xs ${MUTED}`}>{t('core.hours.rule_empty_help')}</p>}
        </Row>
        <Row title={t('core.automations.to')} about={kind === 'records' ? t('core.automations.to_help') : undefined}>
          {kind === 'records' ? (
            <>
              <div className="space-y-2">
                {automation.roles.map((role) => (
                  <CheckboxField
                    key={role.name}
                    label={moduleText(`${automation.roots}${role.name}`)}
                    hint={role.hint ? moduleText(role.hint) : undefined}
                    checked={value.to.includes(role.name)}
                    onChange={(event) => {
                      const chosen = toggle(value.to, role.name, event.target.checked);
                      draft.set({ to: automation.roles.map((one) => one.name).filter((one) => chosen.includes(one)) });
                    }}
                  />
                ))}
              </div>
              <PeopleField
                label={t('core.automations.others')}
                hint={t('core.automations.others_help')}
                choices={team}
                value={value.people}
                error={errors.people}
                onChange={(people) => draft.set({ people: people.toSorted() })}
              />
              {nobody && <Missing>{t('core.automations.nobody')}</Missing>}
              {automation.roles
                // The summary of the morning goes no further than the next day.
                .filter((role) => role.morning && value.to.includes(role.name) && value.days <= 1)
                .map((role) => (
                  <p key={role.name} className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-xs">
                    {moduleText(`${texts}_${role.name}_twice`)}
                  </p>
                ))}
            </>
          ) : (
            <p className="text-sm">{t(kind === 'timer' ? 'core.hours.rule_timer_to' : 'core.hours.rule_empty_to')}</p>
          )}
        </Row>
      </Rows>
      <SaveBar
        dirty={draft.dirty}
        ready={!nothing && !nobody}
        busy={busy}
        onSave={() => router.put(path, { ...value }, wait)}
        onCancel={draft.reset}
      />
      <Runs
        automation={automation}
        runs={runs}
        coming={coming}
        action={
          kind !== 'timer' &&
          !failed && (
            <Button
              disabled={draft.dirty || busy}
              title={draft.dirty ? t('core.automations.save_first') : undefined}
              onClick={() => setAsking(true)}
            >
              {t('core.automations.run')}
            </Button>
          )
        }
        onMore={
          more
            ? () =>
                router.get(
                  path,
                  { runs: runs.length + 20 },
                  { only: ['runs', 'more'], preserveScroll: true, preserveState: true, replace: true },
                )
            : undefined
        }
      />
      {asking && <RunDialog automation={automation} path={path} onClose={() => setAsking(false)} />}
    </SettingsLayout>
  );
}

function Missing({ children }: { children: string }) {
  return (
    <p role="alert" className="text-xs text-[var(--status-danger)]">
      {children}
    </p>
  );
}
