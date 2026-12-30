import { IconButton, IconX, currencyText, formatList, moduleText, t } from '../../../web/ui-kit';
import { INPUT, MUTED } from '../records/look';

/** What has amounts, or a choice, in each currency: currencies.Use. The text takes {count}. */
export interface CurrencyUse {
  text: string;
  counts: Record<string, number>;
}

/** What uses a currency, in one sentence, or nothing. */
export const usesOf = (uses: CurrencyUse[], currency: string) =>
  formatList(
    uses
      .filter(({ counts }) => counts[currency])
      .map(({ text, counts }) => moduleText(text, { count: counts[currency] })),
  );

interface OtherCurrenciesProps {
  value: string[];
  /** Those that may enter, in the order of their names. */
  choices: { code: string; name: string }[];
  max: number;
  error?: string;
  onChange: (value: string[]) => void;
}

/** The currencies in which the agency charges, besides the main one. */
export function OtherCurrencies({ value, choices, max, error, onChange }: OtherCurrenciesProps) {
  return (
    <fieldset className="space-y-2 text-start">
      <legend className="mb-1.5 text-sm font-medium">{t('core.agency.currency_others')}</legend>
      {value.length > 0 && (
        <ul className="divide-y divide-[var(--border-subtle)] rounded-md border border-[var(--border-subtle)]">
          {value.map((code) => (
            <li key={code} className="flex min-h-11 items-center justify-between gap-2 ps-3 pe-1 text-sm">
              {currencyText(code)}
              <IconButton
                label={t('core.agency.currency_remove', { currency: currencyText(code) })}
                onClick={() => onChange(value.filter((one) => one !== code))}
              >
                <IconX />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      {value.length < max && (
        <select
          aria-label={t('core.agency.currency_add')}
          className={`w-full ${INPUT}`}
          value=""
          onChange={(event) => event.target.value && onChange([...value, event.target.value])}
        >
          <option value="">{t('core.agency.currency_add')}</option>
          {choices.map(({ code, name }) => (
            <option key={code} value={code}>
              {`${name} (${code})`}
            </option>
          ))}
        </select>
      )}
      <p className={`text-xs ${MUTED}`}>
        {t(value.length ? 'core.agency.currency_others_help' : 'core.agency.currency_only_one')}
      </p>
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </fieldset>
  );
}
