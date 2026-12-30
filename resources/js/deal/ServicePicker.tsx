import { useState } from 'react';
import {
  Button,
  Drawer,
  TextField,
  formatMoney,
  formatNumber,
  t,
  type DealLine,
  type Service,
} from '../../../web/ui-kit';
import { MUTED } from '../records/look';

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

/** What a service usually costs, and how it is charged, with one text for each currency. */
export function usual({ bill, prices, percent }: Service): string[] {
  if (bill === 'share' && percent) return [t('core.deal.percent', { percent: formatNumber(percent / 100) })];
  if (bill === 'share' || !prices.length) return [t('core.deal.no_price')];

  return prices.map(({ amount, currency }) => {
    const text = formatMoney(amount, currency);

    return bill === 'month' ? t('core.deal.per_month', { amount: text }) : text;
  });
}

interface ServicePickerProps {
  services: Service[];
  lines: DealLine[];
  currency: string;
  /** How many more fit. */
  room: number;
  onPick: (services: Service[]) => void;
  onClose: () => void;
}

/** Takes services from the catalog, one or many at a time. */
export function ServicePicker({ services, lines, currency, room, onPick, onClose }: ServicePickerProps) {
  const [search, setSearch] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const words = plain(search).split(/\s+/);
  const found = services.filter((one) => words.every((word) => plain(`${one.name} ${one.includes}`).includes(word)));
  const add = () => {
    onPick(chosen.flatMap((id) => services.find((one) => one.id === id) ?? []));
    onClose();
  };

  return (
    <Drawer
      title={t('core.deal.pick')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={!chosen.length || chosen.length > room} onClick={add}>
            {t('core.deal.pick_add', { count: chosen.length })}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          {chosen.length > room && (
            <p role="alert" className="text-sm text-[var(--status-danger)]">
              {t('core.deal.too_many', { count: room })}
            </p>
          )}
        </>
      }
    >
      <div className="space-y-4">
        <TextField
          label={t('core.deal.pick_search')}
          type="search"
          autoComplete="off"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          // It is inside the form of the record.
          onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()}
        />
        {found.length ? (
          <ul className="divide-y divide-[var(--border-subtle)]">
            {found.map((one) => {
              const here = one.prices.filter((price) => price.currency === currency);
              const other = one.bill !== 'share' && one.prices.length > 0 && !here.length;

              return (
                <li key={one.id}>
                  <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-md px-2 py-3 hover:bg-[var(--surface-subtle)]">
                    <input
                      type="checkbox"
                      className="mt-1 size-4 shrink-0 accent-[var(--accent-solid)]"
                      checked={chosen.includes(one.id)}
                      onChange={(event) =>
                        setChosen(event.target.checked ? [...chosen, one.id] : chosen.filter((id) => id !== one.id))
                      }
                    />
                    <span className="min-w-0 flex-1">
                      <bdi className="block font-medium break-words">{one.name}</bdi>
                      {one.includes && <span className={`line-clamp-2 text-xs ${MUTED}`}>{one.includes}</span>}
                      {lines.some((line) => line.service === one.id) && (
                        <span className={`block text-xs ${MUTED}`}>{t('core.deal.already')}</span>
                      )}
                      {other && <span className={`block text-xs ${MUTED}`}>{t('core.deal.other_currency')}</span>}
                    </span>
                    <span className="shrink-0 text-end text-sm tabular-nums">{usual(here.length ? { ...one, prices: here } : one).map((text) => (
                        <span key={text} className="block">
                          {text}
                        </span>
                      ))}</span>
                  </label>
                </li>
              );
            })}
          </ul>
        ) : (
          <p className={`text-sm ${MUTED}`}>{t('core.deal.pick_none')}</p>
        )}
      </div>
    </Drawer>
  );
}
