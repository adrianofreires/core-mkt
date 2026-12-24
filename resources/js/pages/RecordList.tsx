import { useEffect, useRef, useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  IconButton,
  IconCircle,
  IconCopy,
  IconEye,
  IconMore,
  Menu,
  Notice,
  SelectField,
  Tag,
  TextField,
  moduleText,
  t,
} from '../../../web/ui-kit';
import {
  RecordCell,
  StatusIcon,
  optionText,
  type Cell,
  type Option,
  type RecordTag,
  type RecordsProps,
} from '../components/RecordCell';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';

interface Row {
  id: string;
  title: string;
  code?: string;
  status?: string;
  tags?: RecordTag[];
  cells: Cell[];
}

interface RecordListProps extends RecordsProps {
  search: string;
  laterPage: boolean;
  list: {
    filters: { name: string; label: string; options?: Option[]; value: string }[] | null;
    columns: { label: string; wide?: boolean }[] | null;
    rows: Row[];
    more: boolean;
    empty: string;
  };
}

const CARD = 'rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)]';
const CELL = 'lg:px-3 lg:py-3 lg:first:ps-4';

/** The records of a module, one per line. The module chooses the filters and the columns. */
export default function RecordList({ path, texts, statuses, canWrite, search, laterPage, list }: RecordListProps) {
  const { props, url } = usePage<SharedProps>();
  const [text, setText] = useState(search);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const columns = list.columns ?? [];
  const query = Object.fromEntries(new URLSearchParams(url.split('?')[1] ?? ''));
  delete query.after;
  const filtered = Object.keys(query).length > 0;

  const visit = (changes: Record<string, string>) => {
    clearTimeout(timer.current);
    const next = { ...query, search: text.trim(), ...changes };
    router.get(path, Object.fromEntries(Object.entries(next).filter(([, value]) => value !== '')), {
      preserveState: true,
      preserveScroll: true,
      replace: true,
    });
  };
  useEffect(() => () => clearTimeout(timer.current), []);

  const setStatus = (row: Row, status: string) =>
    router.put(`${path}/${row.id}/status`, { status }, { preserveScroll: true, preserveState: true });
  const statusChoices = (row: Row, mark: boolean) =>
    (statuses ?? []).map((status) => ({
      id: status.value,
      label: mark ? t('core.records.mark_as', { status: moduleText(status.label) }) : moduleText(status.label),
      icon: <StatusIcon status={status} />,
      checked: status.value === row.status,
      onSelect: () => setStatus(row, status.value),
    }));

  return (
    <AgencyLayout
      title={moduleText(`${texts}title`)}
      subtitle={moduleText(`${texts}description`)}
      actions={
        canWrite && (
          <Link
            href={`${path}/new`}
            className="rounded-md bg-[var(--accent-solid)] px-3 py-2 text-sm font-medium text-[var(--accent-on-solid)] hover:opacity-90"
          >
            {moduleText(`${texts}create`)}
          </Link>
        )
      }
    >
      <div className="space-y-4">
        {props.status && <Notice tone="positive">{props.status}</Notice>}

        <form
          role="search"
          onSubmit={(event) => {
            event.preventDefault();
            visit({});
          }}
          className="grid grid-cols-2 gap-3 lg:grid-cols-[minmax(0,2fr)_repeat(3,minmax(0,1fr))_auto] lg:items-end"
        >
          <div className="max-lg:col-span-2">
            <TextField
              label={t('core.records.search')}
              type="search"
              name="search"
              autoComplete="off"
              maxLength={100}
              placeholder={t('core.records.search_help')}
              value={text}
              onChange={(event) => {
                const { value } = event.target;
                setText(value);
                clearTimeout(timer.current);
                timer.current = setTimeout(() => visit({ search: value.trim() }), 400);
              }}
            />
          </div>
          {list.filters?.map((filter) =>
            filter.options ? (
              <SelectField
                key={filter.name}
                label={moduleText(filter.label)}
                name={filter.name}
                value={filter.value}
                onChange={(event) => visit({ [filter.name]: event.target.value })}
              >
                {filter.options.map((option) => (
                  <option key={option.value} value={option.value}>
                    {optionText(option)}
                  </option>
                ))}
              </SelectField>
            ) : (
              <div key={filter.name} className="flex min-h-10 items-center self-end">
                <CheckboxField
                  label={moduleText(filter.label)}
                  name={filter.name}
                  checked={filter.value === '1'}
                  onChange={(event) => visit({ [filter.name]: event.target.checked ? '1' : '' })}
                />
              </div>
            ),
          )}
        </form>

        {list.rows.length === 0 ? (
          <div className={`${CARD} space-y-3 px-5 py-12 text-center text-sm`}>
            <p className="text-[var(--text-secondary)]">{moduleText(list.empty)}</p>
            {filtered && (
              <Button
                onClick={() => {
                  setText('');
                  clearTimeout(timer.current);
                  router.get(path, {}, { preserveState: true, replace: true });
                }}
              >
                {t('core.records.clear_filters')}
              </Button>
            )}
          </div>
        ) : (
          <div className={CARD}>
            <table className="w-full text-start text-[13px] max-lg:block">
              <thead className="max-lg:hidden">
                <tr className="border-b border-[var(--border-subtle)] text-xs text-[var(--text-secondary)]">
                  {[t('core.records.name'), ...columns.map((column) => moduleText(column.label))].map((name) => (
                    <th key={name} scope="col" className="px-3 py-2.5 text-start font-medium first:ps-4">
                      {name}
                    </th>
                  ))}
                  <th scope="col" className="w-32">
                    <span className="sr-only">{t('core.records.actions')}</span>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border-subtle)] max-lg:block">
                {list.rows.map((row) => {
                  const address = `${path}/${row.id}`;
                  const view = () => router.visit(address);
                  const copy = () => router.visit(`${address}/copy`);

                  return (
                    <tr
                      key={row.id}
                      onClick={view}
                      className="group/row cursor-pointer hover:bg-[var(--surface-subtle)] max-lg:grid max-lg:grid-cols-[minmax(0,1fr)_auto] max-lg:items-center max-lg:gap-x-3 max-lg:gap-y-2 max-lg:px-4 max-lg:py-3"
                    >
                      <td className={`${CELL} max-lg:col-start-1 max-lg:row-start-1`}>
                        <Link
                          href={address}
                          onClick={(event) => event.stopPropagation()}
                          className="text-sm font-medium break-words"
                        >
                          <bdi>{row.title}</bdi>
                        </Link>
                        <span className="mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                          {row.code && (
                            <span
                              dir="ltr"
                              className="me-1 font-mono whitespace-nowrap text-[var(--text-secondary)] tabular-nums"
                            >
                              {row.code}
                            </span>
                          )}
                          {row.tags?.map((tag) => (
                            <Tag key={tag.id} name={tag.name} color={tag.color} />
                          ))}
                        </span>
                      </td>
                      {row.cells.map((cell, index) => (
                        <td
                          key={index}
                          className={`${CELL} ${columns[index]?.wide ? 'max-lg:hidden' : ''} ${index === 0 ? 'max-lg:col-span-2' : ''}`}
                        >
                          <RecordCell cell={cell} statuses={statuses ?? []} compact />
                        </td>
                      ))}
                      <td
                        onClick={(event) => event.stopPropagation()}
                        className="cursor-default lg:pe-3 max-lg:col-start-2 max-lg:row-start-1 max-lg:self-start max-lg:justify-self-end"
                      >
                        <span className="flex justify-end gap-0.5 transition-opacity max-lg:hidden lg:opacity-0 lg:group-focus-within/row:opacity-100 lg:group-hover/row:opacity-100 [@media(hover:none)]:opacity-100">
                          <IconButton label={t('core.records.view')} onClick={view}>
                            <IconEye />
                          </IconButton>
                          {canWrite && (
                            <IconButton label={moduleText(`${texts}copy`)} onClick={copy}>
                              <IconCopy />
                            </IconButton>
                          )}
                          {canWrite && statuses && (
                            <Menu
                              label={t('core.records.change_status')}
                              icon={<IconCircle />}
                              choices={statusChoices(row, false)}
                            />
                          )}
                        </span>
                        {canWrite && (
                          <Menu
                            className="lg:hidden"
                            label={t('core.records.actions')}
                            icon={<IconMore />}
                            choices={[
                              {
                                id: 'view',
                                label: t('core.records.view'),
                                icon: <IconEye />,
                                onSelect: view,
                              },
                              {
                                id: 'copy',
                                label: moduleText(`${texts}copy`),
                                icon: <IconCopy />,
                                onSelect: copy,
                              },
                              ...statusChoices(row, true),
                            ]}
                          />
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        <div className="flex gap-2">
          {laterPage && <Button onClick={() => visit({})}>{t('core.records.first_page')}</Button>}
          {list.more && (
            <Button
              onClick={() => router.get(path, { ...query, after: list.rows.at(-1)?.id ?? '' }, { preserveState: true })}
            >
              {t('core.records.next_page')}
            </Button>
          )}
        </div>
      </div>
    </AgencyLayout>
  );
}
