import { useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Drawer, SelectField, TextField, formatDate, moduleText, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { inTurn } from '../queue';
import {
  addDays,
  describe,
  fillName,
  localName,
  newRule,
  nextDates,
  settle,
  storedName,
  weekdayName,
  weekdayOf,
  withGaps,
  type Repeating,
  type RepeatRule,
  type Unit,
} from '../repeat';

interface RepeatDrawerProps {
  address: string;
  texts: string;
  title: string;
  repeating: Repeating;
  onClose: () => void;
}

const PRESETS = [
  { id: 'd1', unit: 'day', every: 1 },
  { id: 'w1', unit: 'week', every: 1 },
  { id: 'w2', unit: 'week', every: 2 },
  { id: 'm1', unit: 'month', every: 1 },
  { id: 'm2', unit: 'month', every: 2 },
  { id: 'm3', unit: 'month', every: 3 },
  { id: 'm6', unit: 'month', every: 6 },
  { id: 'y1', unit: 'year', every: 1 },
] as const satisfies { id: string; unit: Unit; every: number }[];
const UNITS: Unit[] = ['day', 'week', 'month', 'year'];
const NTH = [1, 2, 3, 4, 5] as const;
const DAYS = [0, 1, 2, 3, 4, 5, 6];
const AHEAD = [0, 3, 7, 15];
const CUSTOM = 'custom';

/** A rule that says no more than how often. */
const isPlain = (rule: RepeatRule, base: string) =>
  rule.by === 'date' &&
  rule.end === 'never' &&
  rule.when === 'calendar' &&
  rule.weekend === 'keep' &&
  (rule.unit !== 'week' || String(rule.weekdays) === String(weekdayOf(base)));

/** Chooses when a record comes back. */
export function RepeatDrawer({ address, texts, title, repeating, onClose }: RepeatDrawerProps) {
  const { base, start } = repeating;
  const [rule, setRule] = useState<RepeatRule>(() => {
    const stored = repeating.rule ?? { ...newRule(base, start), name: withGaps(title, base) };

    return { ...stored, name: localName(stored.name) };
  });
  const [custom, setCustom] = useState(!isPlain(rule, base));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const put = (part: Partial<RepeatRule>) => {
    setErrors({});
    setRule({ ...rule, ...part });
  };
  const preset = PRESETS.find(({ unit, every }) => unit === rule.unit && every === rule.every);
  const shown = custom || !preset ? CUSTOM : preset.id;
  const name = storedName(rule.name);
  const dates = nextDates(rule, base, 4).map((date) => settle(rule, date));
  const weekdays = rule.weekdays ?? [];
  const send = (action: string, values: Record<string, string[]>) => {
    setBusy(true);
    inTurn((done) =>
      router.post(
        `${address}/actions/${action}`,
        { values },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: onClose,
          onError: setErrors,
          onFinish: () => {
            setBusy(false);
            done();
          },
        },
      ),
    );
  };

  return (
    <Drawer
      title={t('core.repeat.title')}
      onClose={onClose}
      footer={
        <>
          <Button
            variant="primary"
            disabled={busy || dates.length === 0 || !rule.name.trim()}
            onClick={() => send('repeat_set', { rule: [JSON.stringify({ ...rule, name })] })}
          >
            {t('core.repeat.save')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.repeat.cancel')}
          </Button>
          {repeating.rule && (
            <span className="ms-auto">
              <Button variant="ghost" disabled={busy} onClick={() => send('repeat_stop', {})}>
                {t('core.repeat.stop')}
              </Button>
            </span>
          )}
        </>
      }
    >
      <div className="space-y-5">
        <SelectField
          label={t('core.repeat.each')}
          value={shown}
          onChange={(event) => {
            const found = PRESETS.find(({ id }) => id === event.target.value);
            setCustom(!found);
            if (!found) return;
            const plain = { ...newRule(base, start), day: rule.day, name: rule.name, ahead: rule.ahead };
            put({ ...plain, unit: found.unit, every: found.every });
          }}
        >
          {PRESETS.map(({ id }) => (
            <option key={id} value={id}>
              {t(`core.repeat.preset_${id}`)}
            </option>
          ))}
          <option value={CUSTOM}>{t('core.repeat.custom')}</option>
        </SelectField>

        {shown === CUSTOM && (
          <div className="space-y-4 rounded-md border border-[var(--border-subtle)] p-4">
            <div className="grid grid-cols-2 gap-4">
              <TextField
                label={t('core.repeat.every')}
                type="number"
                min={1}
                max={99}
                value={rule.every || ''}
                onChange={(event) => put({ every: Math.min(99, Math.max(0, Math.trunc(Number(event.target.value)))) })}
              />
              <SelectField
                label={t('core.repeat.unit')}
                value={rule.unit}
                onChange={(event) => put({ unit: event.target.value as Unit })}
              >
                {UNITS.map((unit) => (
                  <option key={unit} value={unit}>
                    {t(`core.repeat.unit_${unit}`)}
                  </option>
                ))}
              </SelectField>
            </div>
            {rule.unit === 'week' && (
              <fieldset>
                <legend className="mb-2 text-sm font-medium">{t('core.repeat.weekdays')}</legend>
                <div className="flex flex-wrap gap-1.5">
                  {DAYS.map((day) => {
                    const on = weekdays.includes(day);

                    return (
                      <button
                        key={day}
                        type="button"
                        aria-pressed={on}
                        aria-label={weekdayName(day)}
                        onClick={() => {
                          const left = on ? weekdays.filter((one) => one !== day) : [...weekdays, day];
                          if (left.length > 0) put({ weekdays: left.sort((a, b) => a - b) });
                        }}
                        className={`min-h-10 rounded-md border px-3 text-sm focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] ${
                          on
                            ? 'border-[var(--accent-solid)] bg-[var(--accent-soft)] font-medium'
                            : 'border-[var(--border-strong)] text-[var(--text-secondary)]'
                        }`}
                      >
                        {weekdayName(day, 'short')}
                      </button>
                    );
                  })}
                </div>
              </fieldset>
            )}
            {(rule.unit === 'month' || rule.unit === 'year') && (
              <SelectField
                label={t('core.repeat.by')}
                value={rule.by}
                onChange={(event) => put({ by: event.target.value as RepeatRule['by'] })}
              >
                <option value="date">{t('core.repeat.by_date', { day: rule.day })}</option>
                <option value="weekday">{t('core.repeat.by_weekday')}</option>
              </SelectField>
            )}
            {(rule.unit === 'month' || rule.unit === 'year') && rule.by === 'weekday' && (
              <div className="grid grid-cols-2 gap-4">
                <SelectField
                  label={t('core.repeat.nth')}
                  value={rule.nth}
                  onChange={(event) => put({ nth: Number(event.target.value) })}
                >
                  {NTH.map((nth) => (
                    <option key={nth} value={nth}>
                      {t(`core.repeat.nth_${nth}`)}
                    </option>
                  ))}
                </SelectField>
                <SelectField
                  label={t('core.repeat.weekday')}
                  value={rule.weekday}
                  onChange={(event) => put({ weekday: Number(event.target.value) })}
                >
                  {DAYS.map((day) => (
                    <option key={day} value={day}>
                      {weekdayName(day)}
                    </option>
                  ))}
                </SelectField>
              </div>
            )}
            <SelectField
              label={t('core.repeat.weekend')}
              value={rule.weekend}
              onChange={(event) => put({ weekend: event.target.value as RepeatRule['weekend'] })}
            >
              <option value="keep">{t('core.repeat.weekend_keep')}</option>
              <option value="monday">{t('core.repeat.weekend_monday')}</option>
            </SelectField>
            <div className="grid grid-cols-2 gap-4">
              <SelectField
                label={t('core.repeat.end')}
                value={rule.end}
                onChange={(event) =>
                  put({ end: event.target.value as RepeatRule['end'], count: rule.count || 10, until: rule.until })
                }
              >
                <option value="never">{t('core.repeat.end_never')}</option>
                <option value="date">{t('core.repeat.end_date')}</option>
                <option value="count">{t('core.repeat.end_count')}</option>
              </SelectField>
              {rule.end === 'date' && (
                <TextField
                  label={t('core.repeat.until')}
                  type="date"
                  min={addDays(base, 1)}
                  value={rule.until}
                  onChange={(event) => put({ until: event.target.value })}
                />
              )}
              {rule.end === 'count' && (
                <TextField
                  label={t('core.repeat.count')}
                  type="number"
                  min={1}
                  max={999}
                  value={rule.count || ''}
                  onChange={(event) =>
                    put({ count: Math.min(999, Math.max(0, Math.trunc(Number(event.target.value)))) })
                  }
                />
              )}
            </div>
            <SelectField
              label={moduleText(`${texts}repeat_when`)}
              value={rule.when}
              onChange={(event) => put({ when: event.target.value as RepeatRule['when'] })}
            >
              <option value="calendar">{moduleText(`${texts}repeat_when_calendar`)}</option>
              <option value="done">{moduleText(`${texts}repeat_when_done`)}</option>
            </SelectField>
          </div>
        )}

        {start && rule.when === 'calendar' && (
          <SelectField
            label={t('core.repeat.ahead')}
            hint={t('core.repeat.ahead_help')}
            value={rule.ahead}
            onChange={(event) => put({ ahead: Number(event.target.value) })}
          >
            {AHEAD.map((days) => (
              <option key={days} value={days}>
                {t('core.repeat.ahead_days', { count: days })}
              </option>
            ))}
          </SelectField>
        )}

        <div className="space-y-2">
          <TextField
            label={moduleText(`${texts}repeat_name`)}
            maxLength={160}
            value={rule.name}
            error={errors.name}
            onChange={(event) => put({ name: event.target.value })}
          />
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => put({ name: `${rule.name} ${localName('{month}')}` })}>
              {t('core.repeat.put_month')}
            </Button>
            <Button onClick={() => put({ name: `${rule.name} ${localName('{year}')}` })}>
              {t('core.repeat.put_year')}
            </Button>
          </div>
          {dates[0] && /\{(month|year)\}/.test(name) && (
            <p className={`text-xs ${MUTED}`}>{t('core.repeat.next_name', { name: fillName(name, dates[0]) })}</p>
          )}
        </div>

        <div className="space-y-1 text-sm">
          {rule.every > 0 && <p className="font-medium">{describe(rule, base)}.</p>}
          {dates.length > 0 ? (
            <p className={`tabular-nums ${MUTED}`}>
              {moduleText(`${texts}repeat_dates`)}: {dates.map((date) => formatDate(date)).join('; ')}
            </p>
          ) : (
            <p className="text-[var(--status-danger)]">{t('core.repeat.no_date')}</p>
          )}
          {errors.rule && <p className="text-[var(--status-danger)]">{errors.rule}</p>}
        </div>

        <div className={`space-y-2 text-sm ${MUTED}`}>
          <p className="font-medium text-[var(--text-primary)]">{moduleText(`${texts}repeat_takes_title`)}</p>
          <ul className="list-disc space-y-1 ps-5">
            {moduleText(`${texts}repeat_takes`)
              .split('\n')
              .map((line) => (
                <li key={line}>{line}</li>
              ))}
          </ul>
          <p>{moduleText(`${texts}repeat_note`)}</p>
        </div>
      </div>
    </Drawer>
  );
}
