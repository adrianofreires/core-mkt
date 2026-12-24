import { useEffect, useRef, useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconFilter,
  SelectField,
  TabLinks,
  TextField,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { CARD, H2, INPUT, MUTED } from './look';
import { Options } from './Options';
import { inTurn } from './queue';
import { RecordTable } from './RecordTable';
import type { List, Listing } from './types';
import { useRecordActions } from './useRecordActions';

interface RecordListingProps extends Listing {
  list: List;
  /** The address of an action that creates a record from its name alone. */
  quickAdd?: string;
}

/** The records of a module, with their search and their filters. The module chooses the filters and the columns. */
export function RecordListing({ list, search = '', laterPage, quickAdd, ...kind }: RecordListingProps) {
  const { url } = usePage();
  const [here, parameters = ''] = url.split('?');
  const [text, setText] = useState(search);
  const [showsFilters, setShowsFilters] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const actions = useRecordActions(kind);
  useEffect(() => () => clearTimeout(timer.current), []);

  const query = Object.fromEntries(new URLSearchParams(parameters));
  delete query.after;
  delete query.new;
  const { tab, ...narrowing } = query;
  const filtered = Object.keys(narrowing).length > 0;
  const filters = list.filters ?? [];
  const used = filters.filter((filter) => narrowing[filter.name]).length;

  const visit = (changes: Record<string, string>) => {
    clearTimeout(timer.current);
    const next = { ...query, search: text.trim(), ...changes };
    router.get(here, Object.fromEntries(Object.entries(next).filter(([, value]) => value !== '')), {
      preserveState: true,
      preserveScroll: true,
      replace: true,
    });
  };
  const clear = () => {
    setText('');
    clearTimeout(timer.current);
    router.get(here, tab ? { tab } : {}, { preserveState: true, preserveScroll: true, replace: true });
  };

  const groups = (list.groups ?? [{ name: '', label: '', count: 0 }])
    .map((group) => ({ ...group, rows: list.rows.filter((row) => (row.group ?? '') === group.name) }))
    .filter((group) => group.rows.length > 0);

  return (
    <div className="space-y-4">
      {list.tabs && (
        <TabLinks
          label={t('core.records.lists')}
          linkComponent={Link}
          current={list.tab ?? ''}
          tabs={list.tabs.map((one, index) => ({
            id: one.name,
            label: moduleText(one.label),
            count: one.count,
            href: index === 0 ? here : `${here}?tab=${one.name}`,
          }))}
        />
      )}

      <form
        role="search"
        onSubmit={(event) => {
          event.preventDefault();
          visit({});
        }}
        className="grid grid-cols-2 gap-3 lg:flex lg:items-end"
      >
        <div className="flex items-end gap-2 max-lg:col-span-2 lg:min-w-0 lg:flex-[1.6]">
          <div className="min-w-0 flex-1">
            <TextField
              label={t('core.records.search')}
              type="search"
              name="search"
              autoComplete="off"
              maxLength={100}
              placeholder={moduleText(`${kind.texts}search_help`)}
              value={text}
              onChange={(event) => {
                const { value } = event.target;
                setText(value);
                clearTimeout(timer.current);
                timer.current = setTimeout(() => visit({ search: value.trim() }), 400);
              }}
            />
          </div>
          {filters.length > 0 && (
            <Button className="lg:hidden" aria-expanded={showsFilters} onClick={() => setShowsFilters(!showsFilters)}>
              <IconFilter />
              {used > 0 ? t('core.records.filters_used', { count: used }) : t('core.records.filters')}
            </Button>
          )}
        </div>
        {filters.map((filter) => (
          <div
            key={filter.name}
            className={`min-w-0 ${showsFilters ? '' : 'max-lg:hidden'} ${filter.options ? 'lg:flex-1' : 'flex min-h-10 items-center self-end'}`}
          >
            {filter.options ? (
              <SelectField
                label={moduleText(filter.label)}
                name={filter.name}
                value={filter.value}
                onChange={(event) => visit({ [filter.name]: event.target.value })}
              >
                <Options options={filter.options} />
              </SelectField>
            ) : (
              <CheckboxField
                label={moduleText(filter.label)}
                name={filter.name}
                checked={filter.value === '1'}
                onChange={(event) => visit({ [filter.name]: event.target.checked ? '1' : '' })}
              />
            )}
          </div>
        ))}
      </form>

      {groups.map((group) => (
        <section key={group.name} aria-label={group.label ? moduleText(group.label) : undefined} className="space-y-2">
          {group.label && (
            <h2 className={`flex items-baseline gap-2 text-start ${H2}`}>
              {moduleText(group.label)}
              <span className={`text-xs font-normal tabular-nums ${MUTED}`}>{formatNumber(group.count)}</span>
            </h2>
          )}
          <div className={CARD}>
            <RecordTable kind={kind} columns={list.columns ?? []} rows={group.rows} actions={actions} />
            {quickAdd && <QuickAdd address={quickAdd} label={moduleText(`${kind.texts}create`)} />}
          </div>
        </section>
      ))}
      {groups.length === 0 && (
        <div className={CARD}>
          <div className="space-y-3 px-5 py-12 text-center text-sm">
            <p className={MUTED}>{moduleText(list.empty)}</p>
            {filtered && <Button onClick={clear}>{t('core.records.clear_filters')}</Button>}
          </div>
          {quickAdd && <QuickAdd address={quickAdd} label={moduleText(`${kind.texts}create`)} />}
        </div>
      )}

      {list.hint && <p className={`text-start text-xs ${MUTED}`}>{moduleText(list.hint, list.hint_values)}</p>}
      {(laterPage || list.more) && (
        <div className="flex gap-2">
          {laterPage && <Button onClick={() => visit({})}>{t('core.records.first_page')}</Button>}
          {list.more && (
            <Button
              onClick={() => router.get(here, { ...query, after: list.rows.at(-1)?.id ?? '' }, { preserveState: true })}
            >
              {t('core.records.next_page')}
            </Button>
          )}
        </div>
      )}
      {actions.dialog}
    </div>
  );
}

/** A line that creates a record from its name, one after the other. */
function QuickAdd({ address, label }: { address: string; label: string }) {
  const [name, setName] = useState('');
  const [error, setError] = useState<string>();

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        const typed = name.trim();
        if (!typed) return;
        setName('');
        setError(undefined);
        inTurn((done) =>
          router.post(
            address,
            { values: { name: [typed] } },
            {
              preserveScroll: true,
              preserveState: true,
              onError: (errors) => {
                setError(Object.values(errors)[0]);
                setName((now) => now || typed);
              },
              onFinish: done,
            },
          ),
        );
      }}
      className="space-y-2 border-t border-[var(--border-subtle)] px-4 py-3"
    >
      <div className="flex items-center gap-2">
        <input
          aria-label={label}
          placeholder={t('core.records.quick_add', { action: label })}
          autoComplete="off"
          maxLength={160}
          value={name}
          onChange={(event) => setName(event.target.value)}
          className={`flex-1 ${INPUT}`}
        />
        <Button type="submit" disabled={!name.trim()}>
          {t('core.form.add_tag')}
        </Button>
      </div>
      {error && (
        <p role="alert" className="text-xs text-[var(--status-danger)]">
          {error}
        </p>
      )}
    </form>
  );
}
