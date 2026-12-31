import { useMemo, useState } from 'react';
import { Button, SelectField, formatDate, formatMoney, t } from '../../../../web/ui-kit';
import { orderOf, type Order } from '../import/convert';
import { Section, TEXT_BUTTON } from '../import/parts';
import type { Table } from '../import/read';
import { MUTED } from '../look';
import { ROLES, enough, guess, movements, type Role } from './bank';

interface ColumnsProps {
  name: string;
  table: Table;
  currency: string;
  busy: boolean;
  error: string;
  onChange: () => void;
  onNext: (roles: Role[], order: Order) => void;
}

/** What each column of a table is, when its names do not say everything. */
export function Columns({ name, table, currency, busy, error, onChange, onNext }: ColumnsProps) {
  const [roles, setRoles] = useState(() => guess(table));
  const [asked, setAsked] = useState<Order>();
  const at = roles.indexOf('date');
  const dates = useMemo(() => orderOf(table.rows.map((row) => row[at] ?? '')), [table, at]);
  const order = asked ?? dates.order;
  const ready = enough(roles);
  const sample = useMemo(
    () => (ready ? movements(table, roles, order, currency).lines.slice(0, 5) : []),
    [ready, table, roles, order, currency],
  );

  const put = (column: number, role: Role) =>
    // Only the texts may be in many columns.
    setRoles(roles.map((one, other) => (other === column ? role : role !== 'text' && one === role ? '' : one)));

  return (
    <div className="max-w-4xl space-y-5 text-start">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <bdi className="font-medium break-all">{name}</bdi>
        <button type="button" onClick={onChange} className={`${TEXT_BUTTON} ${MUTED}`}>
          {t('core.import.change_file')}
        </button>
      </div>
      <Section title={t('core.statement.columns')} about={t('core.statement.columns_help')}>
        <ul className="divide-y divide-[var(--border-subtle)]">
          {table.headers.map((header, column) => {
            const examples = table.rows.map((row) => row[column]).filter(Boolean);
            if (!examples.length) return null;

            return (
              <li key={column} className="grid gap-2 px-4 py-3 sm:grid-cols-[1fr_16rem] sm:items-center">
                <p className="min-w-0 text-sm">
                  <span className="block truncate font-medium">
                    {header || t('core.import.column', { number: column + 1 })}
                  </span>
                  <bdi className={`block truncate ${MUTED}`}>{examples.slice(0, 3).join(', ')}</bdi>
                </p>
                <select
                  aria-label={header || t('core.import.column', { number: column + 1 })}
                  value={roles[column]}
                  onChange={(event) => put(column, event.target.value as Role)}
                  className="w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm"
                >
                  {ROLES.map((role) => (
                    <option key={role} value={role}>
                      {t(role ? `core.statement.role_${role}` : 'core.statement.role_none')}
                    </option>
                  ))}
                </select>
              </li>
            );
          })}
        </ul>
      </Section>
      {!dates.sure && (
        <div className="sm:max-w-md">
          <SelectField
            label={t('core.import.date_read', { example: dates.example })}
            hint={t('core.import.date_help')}
            value={order}
            onChange={(event) => setAsked(event.target.value as Order)}
          >
            <option value="dmy">{t('core.import.day_first')}</option>
            <option value="mdy">{t('core.import.month_first')}</option>
          </SelectField>
        </div>
      )}
      {sample.length > 0 && (
        <Section title={t('core.statement.sample')}>
          <ul className="divide-y divide-[var(--border-subtle)] text-sm">
            {sample.map((line, index) => (
              <li key={index} className="flex flex-wrap items-baseline gap-x-4 px-4 py-2">
                <span className={`tabular-nums ${MUTED}`}>{formatDate(line.day)}</span>
                <bdi className="min-w-0 flex-1 basis-40 break-words">{line.text}</bdi>
                <span className="tabular-nums">{formatMoney(line.amount, currency)}</span>
              </li>
            ))}
          </ul>
        </Section>
      )}
      {error && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {error}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button variant="primary" disabled={busy || !sample.length} onClick={() => onNext(roles, order)}>
          {busy ? t('core.import.reading') : t('core.statement.next')}
        </Button>
        {!ready && <p className={`text-sm ${MUTED}`}>{t('core.statement.columns_missing')}</p>}
      </div>
    </div>
  );
}
