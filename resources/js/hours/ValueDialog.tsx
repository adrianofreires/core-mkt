import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import { Button, CheckboxField, Dialog, TextField, formatMoney, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { MUTED } from '../records/look';
import { inTurn } from '../records/queue';
import { Radios } from './Radios';
import { clock, currencyWords, readMoney, writeMoney } from './time';
import type { GroupHoursOf, HoursOf } from './types';

/** The highest value of an hour, in minor units: timesheet.MaxRate. */
export const MAX_RATE = 100_000_000;

/** What an hour of a record or of a group is worth. The time that is there keeps its value, unless the person says so. */
export function ValueDialog({ card, group, onClose }: { card?: HoursOf; group?: GroupHoursOf; onClose: () => void }) {
  const { currency } = usePage<SharedProps>().props.agency;
  const of = card ?? group;
  const money = of?.money;
  const [charge, setCharge] = useState(card?.billable ?? true);
  const [own, setOwn] = useState(!!money?.rate);
  const [text, setText] = useState(writeMoney(money?.rate ?? 0, currency));
  const [past, setPast] = useState(false);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  if (!of || !money) return null;

  const typed = readMoney(text, currency);
  const bad = charge && own && !(typed && typed <= MAX_RATE);
  const rate = charge && own ? (typed ?? 0) : 0;
  const was = card?.billable ?? true;
  const changed = !bad && (charge !== was || (charge && rate !== money.rate));
  const logged = money.logged
    .filter((one) =>
      charge
        ? (one.billable || !was) && (!one.billable || one.rate !== (rate || money.above || one.person))
        : one.billable,
    )
    .reduce((sum, { minutes }) => sum + minutes, 0);

  return (
    <Dialog title={card ? t('core.hours.value_record') : t('core.hours.value_group')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!changed || busy) return;
          setBusy(true);
          inTurn((done) =>
            router.put(
              '/app/hours/values',
              { key: of.key, id: of.id, billable: charge, rate, past: past && logged > 0 },
              {
                preserveScroll: true,
                preserveState: true,
                onSuccess: onClose,
                onError: (errors) => setError(Object.values(errors)[0]),
                onFinish: () => {
                  setBusy(false);
                  done();
                },
              },
            ),
          );
        }}
      >
        {card && (
          <CheckboxField
            label={t('core.hours.billable')}
            hint={t('core.hours.value_parts')}
            checked={charge}
            onChange={(event) => setCharge(event.target.checked)}
          />
        )}
        {charge && (
          <>
            <Radios
              legend={t('core.hours.rate')}
              options={[
                {
                  id: 'above',
                  name: money.above
                    ? t('core.hours.value_above', { rate: formatMoney(money.above, currency) })
                    : t('core.hours.value_person'),
                },
                { id: 'own', name: t('core.hours.value_own') },
              ]}
              value={own ? 'own' : 'above'}
              onChange={(value) => setOwn(value === 'own')}
            />
            {own && (
              <TextField
                label={t('core.hours.rate_in', { currency: currencyWords(currency) })}
                inputMode="decimal"
                dir="ltr"
                autoFocus
                autoComplete="off"
                value={text}
                error={error ?? (text && bad ? t('core.hours.rate_invalid') : undefined)}
                onChange={(event) => {
                  setText(event.target.value);
                  setError(undefined);
                }}
              />
            )}
          </>
        )}
        {changed && logged > 0 && (
          <PastQuestion time={clock(logged)} value={past} onChange={setPast} change={t('core.hours.past_change')} />
        )}
        {group && <p className={`text-xs ${MUTED}`}>{t('core.hours.value_kept')}</p>}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant="primary" disabled={!changed || busy}>
            {t('core.records.save')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

interface PastQuestionProps {
  time: string;
  /** Who worked, for the value of a person. */
  person?: string;
  value: boolean;
  /** What happens to that time. */
  change: string;
  onChange: (value: boolean) => void;
}

/** What to do with the time that is there. */
export function PastQuestion({ time, person, value, change, onChange }: PastQuestionProps) {
  return (
    <Radios
      asks
      legend={person ? t('core.hours.past_of', { time, person }) : t('core.hours.past', { time })}
      options={[
        { id: 'keep', name: t('core.hours.past_keep') },
        { id: 'change', name: change },
      ]}
      value={value ? 'change' : 'keep'}
      onChange={(next) => onChange(next === 'change')}
    />
  );
}
