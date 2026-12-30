import { useState } from 'react';
import { Button, IconButton, IconX, t, type Money } from '../../../web/ui-kit';
import { currencyWords } from '../hours/time';
import { MUTED } from '../records/look';
import { MoneyField } from './MoneyField';

interface PriceFieldsProps {
  currencies: string[];
  value: Money[];
  error?: string;
  onChange: (value: Money[]) => void;
}

/** The usual prices of a service: one in each currency, and none is calculated from another. */
export function PriceFields({ currencies, value, error, onChange }: PriceFieldsProps) {
  // What somebody is typing stays in its line when another one leaves.
  const [keys, setKeys] = useState(() => value.map((_, at) => at));
  const taken = value.map(({ currency }) => currency);
  const free = currencies.filter((one) => !taken.includes(one));

  return (
    <div className="space-y-3">
      {value.map((price, at) => (
        <MoneyField
          key={keys[at]}
          label={at ? t('core.services.price_in', { currency: currencyWords(price.currency) }) : t('core.services.price')}
          currencies={currencies}
          taken={taken}
          value={price}
          error={at === value.length - 1 ? error : undefined}
          onChange={(next) => onChange(value.with(at, next))}
          after={
            at > 0 && (
              <IconButton
                label={t('core.services.price_remove', { currency: currencyWords(price.currency) })}
                onClick={() => {
                  setKeys(keys.toSpliced(at, 1));
                  onChange(value.toSpliced(at, 1));
                }}
              >
                <IconX />
              </IconButton>
            )
          }
        />
      ))}
      <p className={`text-start text-xs ${MUTED}`}>
        {t('core.services.price_help')} {value.length > 1 && t('core.services.price_apart')}
      </p>
      {free.length > 0 && (
        <Button
          variant="ghost"
          className="-ms-3"
          onClick={() => {
            setKeys([...keys, Math.max(-1, ...keys) + 1]);
            onChange([...value, { currency: free[0], amount: 0 }]);
          }}
        >
          {t('core.services.price_add')}
        </Button>
      )}
    </div>
  );
}
