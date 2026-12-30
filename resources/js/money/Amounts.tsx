import { usePage } from '@inertiajs/react';
import { formatMoney, t, type Money } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';

/** One total for each currency, each in its own line. Nothing at all is 0 in the main one. */
export function Amounts({ all }: { all: Money[] }) {
  const { currency } = usePage<SharedProps>().props.agency;

  return (all.length ? all : [{ amount: 0, currency }]).map((one) => (
    <span key={one.currency} className="block">
      {formatMoney(one.amount, one.currency)}
    </span>
  ));
}

/** Said near totals of two or more currencies. */
export const apartText = (all: Money[]) => (all.length > 1 ? t('core.money.apart') : undefined);
