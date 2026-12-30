import { useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, Drawer, Notice, SelectField, currencyText, formatList, t, type Bill } from '../../../web/ui-kit';
import { MAX_BYTES, Unreadable, read, type Table } from '../records/import/read';
import { formatAmounts, useCurrencies } from '../money/money';
import { MUTED } from '../records/look';
import { SERVICES } from './ServiceDrawer';
import { COLUMNS, guess, knownColumns, linesOf, type Column } from './services';

const SHOWN = 8;

/** Brings services from a spreadsheet, such as the items of Perfex. The file stays in the browser. */
export function ServicesImport({ max, onClose }: { max: number; onClose: () => void }) {
  const currencies = useCurrencies();
  const [currency, setCurrency] = useState(currencies[0]);
  const input = useRef<HTMLInputElement>(null);
  const [table, setTable] = useState<Table | null>(null);
  const [map, setMap] = useState<Record<Column, number> | null>(null);
  const [usual, setUsual] = useState<Bill>('month');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const found = table && map ? linesOf(table, map, currency, usual) : null;
  const unpriced = found?.lines.filter((one) => one.unpriced) ?? [];

  const take = async (file: File) => {
    setError('');
    try {
      if (file.size > MAX_BYTES) throw new Unreadable('core.import.too_big');
      const { table: next } = await read(file.name, new Uint8Array(await file.arrayBuffer()), knownColumns());
      setTable(next);
      setMap(guess(next));
    } catch (reason) {
      setError(reason instanceof Unreadable ? reason.message : t('core.import.unreadable'));
    }
  };
  const send = () =>
    router.post(
      `${SERVICES}/import`,
      { services: found!.lines.map(({ service: { id: _, prices, ...service } }) => ({
          ...service,
          prices: prices.map((one) => ({ ...one })),
        })) },
      {
        preserveScroll: true,
        onStart: () => setBusy(true),
        onFinish: () => setBusy(false),
        onSuccess: onClose,
        onError: (errors) => {
          const [field, message] = Object.entries(errors)[0];
          const line = found!.lines[Number(field.split('.')[1])]?.line;
          setError(line ? t('core.services.import_line', { line, problem: message }) : message);
        },
      },
    );
  const count = found?.lines.length ?? 0;

  return (
    <Drawer
      title={t('core.services.import')}
      onClose={onClose}
      footer={
        <>
          {table ? (
            <Button variant="primary" disabled={busy || !count || count > max} onClick={send}>
              {t('core.services.import_do', { count })}
            </Button>
          ) : (
            <Button variant="primary" onClick={() => input.current?.click()}>
              {t('core.import.choose')}
            </Button>
          )}
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          {table && (
            <Button variant="ghost" className="ms-auto" onClick={() => input.current?.click()}>
              {t('core.services.import_other')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-5">
        <p className={`text-sm ${MUTED}`}>{t('core.services.import_help')}</p>
        <input
          ref={input}
          type="file"
          hidden
          aria-label={t('core.import.choose')}
          accept=".csv,.tsv,.txt,.xlsx"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) void take(file);
          }}
        />
        {error && <Notice tone="danger">{error}</Notice>}
        {count > max && <Notice tone="danger">{t('core.services.import_max', { max })}</Notice>}
        {table && map && (
          <>
            <div className="grid items-start gap-4 sm:grid-cols-2">
              {COLUMNS.map((column) => (
                <SelectField
                  key={column}
                  label={t(`core.services.column_${column}`)}
                  value={map[column]}
                  onChange={(event) => setMap({ ...map, [column]: Number(event.target.value) })}
                >
                  <option value={-1}>{t('core.services.no_column')}</option>
                  {table.headers.map((name, at) => (
                    <option key={at} value={at}>
                      {name}
                    </option>
                  ))}
                </SelectField>
              ))}
              {currencies.length > 1 && map.price >= 0 && (
                <SelectField
                  label={t('core.services.import_currency')}
                  hint={t('core.services.import_currency_help')}
                  value={currency}
                  onChange={(event) => setCurrency(event.target.value)}
                >
                  {currencies.map((one) => (
                    <option key={one} value={one}>
                      {currencyText(one)}
                    </option>
                  ))}
                </SelectField>
              )}
              <SelectField
                label={t('core.services.import_usual')}
                value={usual}
                onChange={(event) => setUsual(event.target.value as Bill)}
              >
                <option value="month">{t('core.deal.bill_month')}</option>
                <option value="once">{t('core.deal.bill_once')}</option>
              </SelectField>
            </div>
            {found && count > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-medium">{t('core.services.import_preview')}</h3>
                <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-[var(--border-subtle)]">
                  {found.lines.slice(0, SHOWN).map(({ line, service, unpriced: wrong }) => (
                    <li key={line} className="flex items-start justify-between gap-3 px-3 py-2 text-sm">
                      <span className="min-w-0">
                        <bdi className="block break-words">{service.name}</bdi>
                        <span className={`text-xs ${MUTED}`}>{t(`core.deal.bill_${service.bill}`)}</span>
                      </span>
                      <span className={`shrink-0 tabular-nums ${wrong ? 'text-[var(--status-warning)]' : ''}`}>
                        {formatAmounts(service.prices) || t('core.deal.no_price')}
                      </span>
                    </li>
                  ))}
                </ul>
                {count > SHOWN && (
                  <p className={`text-xs ${MUTED}`}>{t('core.services.import_more', { count: count - SHOWN })}</p>
                )}
              </div>
            )}
            {unpriced.length > 0 && (
              <Notice tone="warning">
                {t('core.services.import_unpriced', {
                  count: unpriced.length,
                  lines: formatList(unpriced.slice(0, 10).map(({ line }) => String(line))),
                })}
              </Notice>
            )}
            {found && found.out.length > 0 && (
              <Notice tone="warning">
                {t('core.services.import_out', {
                  count: found.out.length,
                  lines: formatList(found.out.slice(0, 10).map(String)),
                })}
              </Notice>
            )}
          </>
        )}
      </div>
    </Drawer>
  );
}
