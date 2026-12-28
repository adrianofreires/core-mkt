import { useMemo } from 'react';
import {
  IconCheck,
  NEUTRAL,
  SelectField,
  TextField,
  isColor,
  languageName,
  t,
  typedColor,
  type MessageKey,
} from '../../../web/ui-kit';
import { clockIn, zonesWith } from './zones';

const AREAS: Record<string, MessageKey> = {
  America: 'core.zones.america',
  Europe: 'core.zones.europe',
  Africa: 'core.zones.africa',
  Asia: 'core.zones.asia',
  Atlantic: 'core.zones.atlantic',
  Australia: 'core.zones.australia',
  Pacific: 'core.zones.pacific',
  Indian: 'core.zones.indian',
};

interface FieldProps {
  label: string;
  hint?: string;
  value: string;
  error?: string;
  onChange: (value: string) => void;
}

/** The time zones by part of the world, inside a select. */
export function ZoneOptions({ value }: { value: string }) {
  const zones = useMemo(() => zonesWith(value), [value]);
  const other = zones.filter(({ area }) => !(area in AREAS));
  const list = (some: typeof zones) =>
    some.map(({ id, city }) => (
      <option key={id} value={id}>
        {city}
      </option>
    ));

  return (
    <>
      {Object.entries(AREAS).map(([area, name]) => (
        <optgroup key={area} label={t(name)}>
          {list(zones.filter((zone) => zone.area === area))}
        </optgroup>
      ))}
      <optgroup label={t('core.zones.other')}>{list(other)}</optgroup>
    </>
  );
}

export function TimeZoneField({ label, hint, value, error, onChange }: FieldProps) {
  return (
    <SelectField
      label={label}
      hint={[t('core.settings.zone_now', { when: clockIn(value) }), hint].filter(Boolean).join(' ')}
      value={value}
      error={error}
      onChange={(event) => onChange(event.target.value)}
    >
      <ZoneOptions value={value} />
    </SelectField>
  );
}

export function LanguageField({ label, hint, value, error, onChange, locales }: FieldProps & { locales: string[] }) {
  return (
    <SelectField
      label={label}
      hint={hint}
      value={value}
      error={error}
      onChange={(event) => onChange(event.target.value)}
    >
      {locales.map((locale) => (
        <option key={locale} value={locale}>
          {languageName(locale)}
        </option>
      ))}
    </SelectField>
  );
}

interface ColorFieldProps extends FieldProps {
  /** Colors to start from. */
  suggested?: string[];
}

/** Any color: from the picker of the browser, typed as a code, or one of the suggestions. */
export function ColorField({ label, hint, value, error, onChange, suggested = [] }: ColorFieldProps) {
  return (
    <fieldset className="space-y-3">
      <legend className="sr-only">{label}</legend>
      <div className="flex items-start gap-3">
        <label className="block text-sm">
          <span className="mb-1.5 block font-medium">{label}</span>
          <input
            type="color"
            value={isColor(value) ? value : NEUTRAL.solid}
            onChange={(event) => onChange(event.target.value.toUpperCase())}
            className="h-10 w-16 cursor-pointer rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] p-1 max-md:h-11"
          />
        </label>
        <div className="w-44">
          <TextField
            label={t('core.brand.color_code')}
            dir="ltr"
            autoComplete="off"
            spellCheck={false}
            maxLength={7}
            className="font-mono"
            value={value}
            hint={hint}
            error={error ?? (value && !isColor(value) ? t('core.brand.color_invalid') : undefined)}
            onChange={(event) => onChange(typedColor(event.target.value))}
          />
        </div>
      </div>
      {suggested.length > 0 && (
        <div role="group" aria-label={t('core.brand.suggested')} className="flex flex-wrap gap-1">
          {suggested.map((color) => (
            <button
              key={color}
              type="button"
              aria-label={t('core.brand.suggested_one', { color })}
              aria-pressed={value === color}
              onClick={() => onChange(color)}
              className="inline-flex size-10 items-center justify-center rounded-md hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
            >
              <span
                className="inline-flex size-6 items-center justify-center rounded-full text-[var(--surface-base)]"
                style={{ background: color }}
              >
                {value === color && <IconCheck className="size-4" />}
              </span>
            </button>
          ))}
        </div>
      )}
    </fieldset>
  );
}
