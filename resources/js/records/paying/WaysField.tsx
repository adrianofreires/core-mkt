import { useEffect } from 'react';
import { t } from '../../../../web/ui-kit';
import { Group } from '../CustomInputs';
import { INPUT, MUTED } from '../look';
import { readWays, writeWays, type Chosen, type PayOffer } from './ways';

interface WaysFieldProps {
  label: string;
  hint?: string;
  error?: string;
  offers: PayOffer[];
  value: string;
  /** What the server sent. */
  saved: string;
  /** The account of the form. */
  place: string;
  onChange: (value: string) => void;
}

/** How the client may pay one record: sdk.FieldPayWays (EM-158). The service shows only where there is more than one. */
export function WaysField({ label, hint, error, offers, value, saved, place, onChange }: WaysFieldProps) {
  const chosen = readWays(value, offers);
  const clean = writeWays(chosen, offers);
  // Another account has other services. What nobody touched stays as it was saved, also when a service is gone.
  useEffect(() => {
    if (value !== saved && value !== clean) onChange(clean);
  }, [value, saved, clean]);

  const put = (next: Chosen) => onChange(writeWays(next, offers));
  const taken = offers.flatMap(({ way, name, options }) => {
    const by = options.find(({ id }) => id === chosen[way]);

    return by ? [{ way: name, ...by }] : [];
  });
  const elsewhere = taken.filter((one, at) => one.place !== place && taken.findIndex(({ id }) => id === one.id) === at);

  return (
    <Group label={label} hint={hint} error={error}>
      <div className="space-y-1">
        {offers.map(({ way, name, default: usual, options }) => (
          <div key={way} className="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-1 max-md:min-h-11">
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="size-4 accent-[var(--accent-solid)]"
                checked={!!chosen[way]}
                onChange={(event) => put({ ...chosen, [way]: event.target.checked ? usual || options[0].id : '' })}
              />
              {name}
            </label>
            {chosen[way] && options.length > 1 && (
              <select
                aria-label={t('core.pay.ways_by', { way: name })}
                className={`h-9 max-md:h-11 ${INPUT} py-1`}
                value={chosen[way]}
                onChange={(event) => put({ ...chosen, [way]: event.target.value })}
              >
                {options.map((one) => (
                  <option key={one.id} value={one.id}>
                    {t('core.pay.ways_service', { service: one.name })}
                  </option>
                ))}
              </select>
            )}
          </div>
        ))}
      </div>
      <div aria-live="polite" className={`space-y-1 text-xs ${MUTED}`}>
        {taken.length === 0 && <p>{t('core.pay.ways_none')}</p>}
        {elsewhere.map((one) => (
          <p key={one.id}>{t('core.pay.ways_place', { service: one.name, place: one.placeName })}</p>
        ))}
        {taken
          .filter((one) => one.new)
          .map((one) => (
            <p key={one.way}>{t('core.pay.ways_new', { way: one.way, service: one.name })}</p>
          ))}
      </div>
    </Group>
  );
}
