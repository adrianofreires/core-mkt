import { useId, type ReactNode } from 'react';
import { t, type Money } from '../../../web/ui-kit';
import { MoneyInput } from '../deal/inputs';
import { INPUT, MUTED } from '../records/look';
import { choicesOf, sameDigits, symbolled } from './money';

interface MoneyFieldProps {
  label: string;
  hint?: string;
  error?: string;
  /** Those of the agency, with the main one first: useCurrencies. */
  currencies: string[];
  /** Those that another amount beside this one already has. */
  taken?: string[];
  value: Money;
  onChange: (value: Money) => void;
  /** After the amount, such as a button that takes it away. */
  after?: ReactNode;
}

/**
 * An amount: first its currency, and then the number (EM-109). Every form that asks for one uses this, except where the
 * record already has a currency, as a contract. Whoever charges in only one currency never sees the question.
 */
export function MoneyField({
  label,
  hint,
  error,
  currencies,
  taken = [],
  value,
  onChange,
  after,
}: MoneyFieldProps) {
  const id = useId();
  const choices = choicesOf(currencies, value.currency, taken);
  if (currencies.length < 2 && value.currency === currencies[0])
    return (
      <MoneyInput
        label={`${label} (${value.currency})`}
        hint={hint}
        error={error}
        currency={value.currency}
        value={value.amount}
        onChange={(amount) => onChange({ ...value, amount })}
      />
    );

  return (
    <fieldset className="min-w-0 text-start" aria-describedby={hint ? id : undefined}>
      <legend className="mb-1.5 text-sm font-medium">{label}</legend>
      <div className="flex items-start gap-2">
        <select
          aria-label={t('core.money.currency_of', { name: label })}
          className={`w-28 shrink-0 ${INPUT}`}
          value={value.currency}
          onChange={(event) => {
            const currency = event.target.value;
            onChange({ currency, amount: sameDigits(value.amount, value.currency, currency) });
          }}
        >
          {choices.map((currency) => (
            <option key={currency} value={currency}>
              {symbolled(currency)}
            </option>
          ))}
        </select>
        <div className="min-w-0 flex-1">
          <MoneyInput
            label={t('core.money.amount_of', { name: label })}
            hidden
            error={error}
            currency={value.currency}
            value={value.amount}
            onChange={(amount) => onChange({ ...value, amount })}
          />
        </div>
        {after}
      </div>
      {hint && (
        <p id={id} className={`mt-1.5 text-xs ${MUTED}`}>
          {hint}
        </p>
      )}
    </fieldset>
  );
}
