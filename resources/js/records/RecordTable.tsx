import { Link, router } from '@inertiajs/react';
import {
  IconButton,
  IconCircle,
  IconCopy,
  IconEye,
  IconMore,
  IconTrash,
  Menu,
  ModuleIcon,
  Tag,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { RecordCell, StatusIcon, StatusName, TONES } from './RecordCell';
import type { Cell, Kind, List, Mark, Row } from './types';
import type { RecordActions } from './useRecordActions';

interface RecordTableProps {
  kind: Kind;
  columns: NonNullable<List['columns']>;
  rows: Row[];
  actions: RecordActions;
}

// The same in every group of the list, so that the columns stay in line.
const WIDTHS: Partial<Record<Cell['kind'], string>> = { status: 'w-52', people: 'w-28', date: 'w-40', none: 'w-40' };
const CELL = 'lg:px-3 lg:py-3 lg:first:ps-4';

/** Records, one per line. On a phone each one becomes a block. */
export function RecordTable({ kind, columns, rows, actions }: RecordTableProps) {
  const { path, texts, statuses, canWrite, inline, deletion } = kind;

  return (
    <table className={`w-full text-start text-[13px] max-lg:block ${inline ? 'lg:table-fixed' : ''}`}>
      {inline && (
        <colgroup className="max-lg:hidden">
          <col />
          {rows[0]?.cells.map((cell, index) => (
            <col key={index} className={WIDTHS[cell.kind]} />
          ))}
          <col className="w-28" />
        </colgroup>
      )}
      <thead className={inline ? 'sr-only' : 'max-lg:hidden'}>
        <tr className="border-b border-[var(--border-subtle)] text-xs text-[var(--text-secondary)]">
          <th scope="col" className="px-3 py-2.5 text-start font-medium first:ps-4">
            {t('core.records.name')}
          </th>
          {columns.map((column) => (
            <th
              key={column.label}
              scope="col"
              className={`px-3 py-2.5 text-start font-medium ${column.extra ? 'max-xl:hidden' : ''}`}
            >
              {moduleText(column.label)}
            </th>
          ))}
          <th scope="col" className="w-40">
            <span className="sr-only">{t('core.records.actions')}</span>
          </th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--border-subtle)] max-lg:block">
        {rows.map((row) => {
          const address = `${path}/${row.id}`;
          const view = () => router.visit(address);
          const changes = !!statuses && (canWrite || !!row.own);
          const finished = statuses?.find((status) => status.value === row.status)?.final;
          const choices = (mark: boolean) =>
            (statuses ?? []).map((status) => ({
              id: status.value,
              label: mark ? t('core.records.mark_as', { status: moduleText(status.label) }) : moduleText(status.label),
              icon: <StatusIcon status={status} />,
              checked: status.value === row.status,
              onSelect: () => actions.setStatus(row, status),
            }));
          const copy = {
            id: 'copy',
            label: moduleText(`${texts}copy`),
            icon: <IconCopy />,
            onSelect: () => actions.copy(row),
          };
          const remove = {
            id: 'delete',
            label: moduleText(`${texts}delete`),
            icon: <IconTrash />,
            onSelect: () => actions.remove(row),
          };
          const shortcuts = [...(canWrite ? [copy] : []), ...(deletion ? [remove] : [])];

          return (
            <tr
              key={row.id}
              onClick={view}
              className="group/row cursor-pointer hover:bg-[var(--surface-subtle)] max-lg:flex max-lg:flex-wrap max-lg:items-center max-lg:gap-x-4 max-lg:gap-y-2 max-lg:px-4 max-lg:py-3"
            >
              <td className={`${CELL} max-lg:w-[calc(100%-3.5rem)]`}>
                <Link
                  href={address}
                  onClick={(event) => event.stopPropagation()}
                  className={`text-sm font-medium break-words ${inline && finished ? 'text-[var(--text-secondary)]' : ''}`}
                >
                  <bdi>{row.title}</bdi>
                </Link>
                <Details row={row} />
              </td>
              {row.cells.map((cell, index) => {
                const status = inline && cell.kind === 'status' && statuses?.find(({ value }) => value === cell.text);

                return (
                  <td
                    key={index}
                    onClick={status && changes ? (event) => event.stopPropagation() : undefined}
                    className={`${CELL} max-lg:order-2 ${!inline && index === 0 ? 'max-lg:basis-full' : ''} ${
                      columns[index]?.wide ? 'max-lg:hidden' : ''
                    } ${columns[index]?.extra ? 'max-xl:hidden' : ''}`}
                  >
                    {!status ? (
                      <RecordCell cell={cell} statuses={statuses ?? []} compact />
                    ) : changes ? (
                      <Menu
                        label={t('core.records.status_of', { name: row.title, status: moduleText(status.label) })}
                        text={<StatusName status={status} />}
                        choices={choices(false)}
                      />
                    ) : (
                      <StatusName status={status} />
                    )}
                  </td>
                );
              })}
              <td
                onClick={(event) => event.stopPropagation()}
                className="cursor-default max-lg:order-1 max-lg:ms-auto max-lg:self-start lg:pe-3"
              >
                <span className="flex justify-end gap-0.5 transition-opacity max-lg:hidden lg:opacity-0 lg:group-focus-within/row:opacity-100 lg:group-hover/row:opacity-100 [@media(hover:none)]:opacity-100">
                  {!inline && (
                    <IconButton label={t('core.records.view')} onClick={view}>
                      <IconEye />
                    </IconButton>
                  )}
                  {!inline && changes && (
                    <Menu label={t('core.records.change_status')} icon={<IconCircle />} choices={choices(false)} />
                  )}
                  {shortcuts.map((shortcut) => (
                    <IconButton key={shortcut.id} label={shortcut.label} onClick={shortcut.onSelect}>
                      {shortcut.icon}
                    </IconButton>
                  ))}
                </span>
                {(changes || shortcuts.length > 0) && (
                  <Menu
                    className="lg:hidden"
                    label={t('core.records.actions')}
                    icon={<IconMore />}
                    choices={[
                      { id: 'view', label: t('core.records.view'), icon: <IconEye />, onSelect: view },
                      ...(changes ? choices(true) : []),
                      ...shortcuts,
                    ]}
                  />
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** What comes below the name: the code, the marks, and the tags. */
function Details({ row }: { row: Row }) {
  if (!row.code && !row.marks?.length && !row.tags?.length) return null;

  return (
    <span className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--text-secondary)]">
      {row.code && (
        <span dir="ltr" className="font-mono whitespace-nowrap tabular-nums">
          {row.code}
        </span>
      )}
      {row.marks?.map((mark, index) => (
        <MarkText key={index} mark={mark} />
      ))}
      {!!row.tags?.length && (
        <span className="flex flex-wrap gap-1.5">
          {row.tags.map((tag) => (
            <Tag key={tag.id} name={tag.name} color={tag.color} />
          ))}
        </span>
      )}
    </span>
  );
}

function MarkText({ mark }: { mark: Mark }) {
  const label = mark.label ? moduleText(mark.label) : '';
  // An icon with only a label is a warning, such as a high priority.
  const look =
    !mark.icon || mark.text ? '' : `font-medium ${mark.tone ? TONES[mark.tone] : 'text-[var(--text-primary)]'}`;

  return (
    <span title={mark.text && label} className={`inline-flex min-w-0 items-center gap-1 tabular-nums ${look}`}>
      {mark.icon && <ModuleIcon name={mark.icon} className="size-3.5 shrink-0" />}
      {mark.text && label && <span className="sr-only">{label}</span>}
      <bdi className="min-w-0 break-words">{mark.text || label}</bdi>
    </span>
  );
}
