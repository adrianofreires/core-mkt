import { useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { SelectField, TextField, countryName, currencyName, currencyText, currentLocale, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';
import { DayToggles } from '../records/DayToggles';
import { MUTED } from '../records/look';
import { SettingsLayout, useDraft } from '../settings/SectionLayout';
import { OtherCurrencies, usesOf, type CurrencyUse } from '../settings/OtherCurrencies';
import { LanguageField, TimeZoneField } from '../settings/fields';
import { Row, Rows, SaveBar } from '../settings/parts';

interface Details {
  name: string;
  country: string;
  timeZone: string;
  locale: string;
  /** The main one. */
  currency: string;
  /** The others in which the agency charges. */
  currencies: string[];
  /** From 0 on Monday to 6 on Sunday. */
  workDays: number[];
  /** After how many hours in one day it asks, or 0 for never. */
  longDay: number;
}

interface SettingsAgencyProps {
  details: Details;
  countries: string[];
  currencies: string[];
  locales: string[];
  /** What has amounts in each currency. */
  uses: CurrencyUse[];
  maxCurrencies: number;
  maxNameLength: number;
  /** The fewest and the most hours to ask about. */
  longDays: [number, number];
}

/** The codes with their names, in the order of the names. */
const named = (codes: string[], nameOf: (code: string) => string) =>
  codes.map((code) => ({ code, name: nameOf(code) })).toSorted((a, b) => a.name.localeCompare(b.name, currentLocale()));

export default function SettingsAgency(props: SettingsAgencyProps) {
  const { details, countries, currencies, locales, maxNameLength, longDays, uses, maxCurrencies } = props;
  const { agency, errors } = usePage<SharedProps & { errors: Record<string, string> }>().props;
  const { value, dirty, set, reset } = useDraft(details);
  const [busy, setBusy] = useState(false);
  // The one that was the main one stays among the others, because there are amounts in it.
  const setMain = (currency: string) =>
    set({
      currency,
      currencies: [
        ...(value.currency === currency || value.currency === '' ? [] : [value.currency]),
        ...value.currencies.filter((code) => code !== currency && code !== value.currency),
      ].slice(0, maxCurrencies),
    });
  const save = () =>
    router.put(
      '/app/settings/agency',
      { ...value },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onSuccess: reset,
        onFinish: () => setBusy(false),
      },
    );

  return (
    <SettingsLayout>
      <Rows>
        <Row title={t('core.agency.identity')} about={t('core.agency.identity_help')}>
          <TextField
            label={t('core.agency.name')}
            value={value.name}
            maxLength={maxNameLength}
            autoComplete="off"
            error={errors.name ?? (value.name.trim() ? undefined : t('core.form.required'))}
            onChange={(event) => set({ name: event.target.value })}
          />
          <SelectField
            label={t('core.clients.country')}
            hint={t('core.agency.country_help')}
            value={value.country}
            error={errors.country}
            onChange={(event) => set({ country: event.target.value })}
          >
            <option value="">{t('core.records.choose')}</option>
            {named(countries, countryName).map(({ code, name }) => (
              <option key={code} value={code}>
                {name}
              </option>
            ))}
          </SelectField>
        </Row>
        <Row title={t('core.agency.time')} about={t('core.agency.time_help')}>
          <TimeZoneField
            label={t('core.agency.time_zone')}
            value={value.timeZone}
            error={errors.timeZone}
            onChange={(timeZone) => set({ timeZone })}
          />
          {value.timeZone !== details.timeZone && (
            <p role="status" className="rounded-md bg-[var(--status-warning-soft)] px-3 py-2 text-sm">
              {t('core.agency.time_zone_changed')}
            </p>
          )}
          <LanguageField
            label={t('core.agency.language')}
            hint={t('core.agency.language_help')}
            locales={locales}
            value={value.locale}
            error={errors.locale}
            onChange={(locale) => set({ locale })}
          />
        </Row>
        <Row title={t('core.agency.work')} about={t('core.agency.work_help')}>
          <div className="space-y-1.5">
            <DayToggles
              label={t('core.agency.work_days')}
              value={value.workDays}
              onChange={(workDays) => set({ workDays })}
            />
            <p className={`text-xs ${MUTED}`}>
              {t('core.agency.work_days_help')}{' '}
              <Link href="/app/settings/holidays" className="underline underline-offset-4">
                {t('core.agency.see_holidays')}
              </Link>
            </p>
            {errors.workDays && (
              <p role="alert" className="text-xs text-[var(--status-danger)]">
                {errors.workDays}
              </p>
            )}
          </div>
          <SelectField
            label={t('core.agency.long_day')}
            hint={t('core.agency.long_day_help')}
            value={value.longDay}
            error={errors.longDay}
            onChange={(event) => set({ longDay: Number(event.target.value) })}
          >
            {Array.from({ length: longDays[1] - longDays[0] + 1 }, (_, more) => longDays[0] + more).map((hours) => (
              <option key={hours} value={hours}>
                {t('core.agency.long_day_hours', { count: hours })}
              </option>
            ))}
            <option value={0}>{t('core.agency.long_day_never')}</option>
          </SelectField>
        </Row>
        <Row title={t('core.agency.money')}>
          <SelectField
            label={t('core.agency.currency_main')}
            hint={t('core.agency.currency_help')}
            value={value.currency}
            error={errors.currency}
            onChange={(event) => setMain(event.target.value)}
          >
            {named([...new Set([...currencies, details.currency])], currencyName).map(({ code, name }) => (
              <option key={code} value={code}>
                {`${name} (${code})`}
              </option>
            ))}
          </SelectField>
          {value.currency !== details.currency && value.currencies.includes(details.currency) && (
            <p role="status" className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
              {t('core.agency.currency_kept', { currency: currencyText(details.currency) })}
            </p>
          )}
          <OtherCurrencies
            value={value.currencies}
            choices={named(
              currencies.filter((code) => code !== value.currency && !value.currencies.includes(code)),
              currencyName,
            )}
            max={maxCurrencies}
            error={errors.currencies}
            onChange={(next) => set({ currencies: next })}
          />
          {[details.currency, ...details.currencies]
            .filter((code) => code !== value.currency && !value.currencies.includes(code))
            .map((code) => ({ code, used: usesOf(uses, code) }))
            .filter(({ used }) => used)
            .map(({ code, used }) => (
              <p key={code} role="status" className="rounded-md bg-[var(--status-warning-soft)] px-3 py-2 text-sm">
                {t('core.agency.currency_leaves', { currency: currencyText(code), uses: used })}
              </p>
            ))}
        </Row>
        <Row title={t('core.agency.address')}>
          <div className="space-y-1">
            <p className="text-sm break-words">
              <bdi className="font-mono">{agency.domain}</bdi>
            </p>
            <p className={`text-xs ${MUTED}`}>{t('core.agency.address_help')}</p>
          </div>
        </Row>
      </Rows>
      <SaveBar dirty={dirty} ready={!!value.name.trim()} busy={busy} onSave={save} onCancel={reset} />
    </SettingsLayout>
  );
}
