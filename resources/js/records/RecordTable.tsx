import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Avatar,
  Button,
  IconButton,
  IconChevronDown,
  IconChevronUp,
  IconCircle,
  IconCopy,
  IconEye,
  IconHome,
  IconMore,
  IconTrash,
  Menu,
  ModuleIcon,
  Tag,
  moduleText,
  t,
  type MenuChoice,
} from '../../../web/ui-kit';
import { IconName } from './IconName';
import { hourChoices, useHours } from '../hours/Hours';
import { WaitsFor } from './flow/Waiting';
import { PartOf, Share } from './PartOf';
import { Seen } from './showing/Seen';
import { Small } from './reviews/Picture';
import { CommentsSign, MarkText, RecordCell, RepeatSign, StatusIcon, StatusName, TimeSign } from './RecordCell';
import { nameOf, optionText, type Cell, type Kind, type List, type Row } from './types';
import { choicesOf, listedParts } from './parts';
import type { RecordActions } from './useRecordActions';
import { AskDrawer, type AskOf } from './asks/AskDrawer';

interface RecordTableProps {
  kind: Kind;
  columns: NonNullable<List['columns']>;
  rows: Row[];
  actions: RecordActions;
  /** The records that show their parts below them, for a list that keeps them inside. */
  open?: ReadonlySet<string>;
  onOpen?: (id: string) => void;
  /** Absent when there is nothing that the person may do to many records. */
  selection?: Selection;
  /** What the lines do, for records that have no page of their own. */
  acts?: (row: Row) => LineActs;
  drawLast?: DrawLast;
}

/** Draws the last column in another way, such as a switch. A phone has it beside the name. */
export type DrawLast = (row: Row) => ReactNode;

export interface LineActs {
  /** In place of going to the page of the record. */
  open?: () => void;
  shortcuts: MenuChoice[];
  /** The other choices of the menu on phones. */
  more: MenuChoice[];
}

interface Selection {
  marked: ReadonlySet<string>;
  /** On a phone the boxes show only while the person selects. */
  picking: boolean;
  onToggle: (id: string, range: boolean) => void;
  onMark: (ids: string[], on: boolean) => void;
}

// The same in every group of the list, so that the columns stay in line.
const WIDTHS: Partial<Record<Cell['kind'], string>> = {
  status: 'w-44',
  people: 'w-28',
  date: 'w-32',
  none: 'w-32',
  number: 'w-24',
};
const CELL = 'lg:px-3 lg:py-2.5';

/**
 * Which columns wait for a wider screen. One or two custom fields come beside the others. With more, whoever chose
 * them wants to see them, and those of the kind of record are the ones that wait. Phones have no columns.
 */
function looksOf(columns: NonNullable<List['columns']>): string[] {
  const customs = columns.filter((column) => column.text).length;
  const others = ['', '', '', 'lg:max-2xl:hidden', 'lg:max-2xl:hidden', 'lg:max-[105rem]:hidden'][customs];
  let at = 0;

  return columns.map((column) => {
    if (!column.text) return others;
    at++;

    return customs < 3 || at > 3 ? 'lg:max-xl:hidden' : '';
  });
}

/** Records, one per line. On a phone each one becomes a block. */
export function RecordTable({
  kind,
  columns,
  rows,
  actions,
  open,
  onOpen,
  selection,
  acts,
  drawLast,
}: RecordTableProps) {
  const hours = useHours();
  const { path, texts, statuses, canWrite, inline, deletion } = kind;
  const [asking, setAsking] = useState<{ id: string; ask: AskOf }>();
  const own = kind.module !== 'core'; // The Core has no generic copies or deletions.
  const picking = !!selection?.picking;
  const look = looksOf(columns);
  const lines = rows.flatMap((row) => [
    { row, inside: false },
    ...(open?.has(row.id) ? listedParts(row).map((part) => ({ row: part as Row, inside: true })) : []),
  ]);
  const ids = lines.map(({ row }) => row.id);
  const chosen = ids.filter((id) => selection?.marked.has(id)).length;
  const all = selection && (
    <Check
      label={t('core.bulk.select_all', { count: ids.length })}
      checked={chosen === ids.length}
      some={chosen > 0}
      onChange={() => selection.onMark(ids, chosen !== ids.length)}
    />
  );

  const table = (
    <table className={`w-full text-start text-[13px] max-lg:block ${inline ? 'lg:table-fixed' : ''}`}>
      {inline && (
        <colgroup className="max-lg:hidden">
          {selection && <col className="w-11" />}
          <col />
          {rows[0]?.cells.map((cell, index) => (
            <col key={index} className={`${columns[index]?.text ? 'w-32' : WIDTHS[cell.kind]} ${look[index]}`} />
          ))}
          <col className={kind.reviews ? 'w-14' : 'w-28'} />
        </colgroup>
      )}
      <thead className="max-lg:hidden">
        <tr className="border-b border-[var(--border-subtle)] text-xs text-[var(--text-secondary)]">
          {selection && <td className="w-11">{all}</td>}
          <th scope="col" className={`px-3 py-2.5 text-start font-medium ${selection ? 'lg:ps-1' : 'ps-4'}`}>
            {t('core.records.name')}
          </th>
          {columns.map((column, index) => (
            <th
              key={column.text ?? column.label}
              scope="col"
              className={`px-3 py-2.5 text-start font-medium ${look[index]} ${column.extra && !column.text ? 'max-xl:hidden' : ''}`}
            >
              {nameOf(column)}
            </th>
          ))}
          <th scope="col" className={own ? 'w-40' : acts ? 'w-20' : 'w-4'}>
            <span className="sr-only">{t('core.records.actions')}</span>
          </th>
        </tr>
      </thead>
      <tbody className="divide-y divide-[var(--border-subtle)] max-lg:block">
        {picking && (
          <tr className="flex items-center text-xs text-[var(--text-secondary)] lg:hidden">
            <td>{all}</td>
            <td>{t('core.bulk.select_all', { count: ids.length })}</td>
          </tr>
        )}
        {lines.map(({ row, inside }) => {
          const address = row.href ?? `${path}/${row.id}`;
          const marked = !!selection?.marked.has(row.id);
          const line = acts?.(row);
          const view = line?.open ?? (() => router.visit(address));
          const changes = !!statuses && !kind.reviews && (canWrite || !!row.own);
          const choices = (mark: boolean) =>
            choicesOf(statuses ?? [], row.status).map((status) => ({
              id: status.value,
              label: mark ? t('core.records.mark_as', { status: optionText(status) }) : optionText(status),
              icon: <StatusIcon status={status} />,
              checked: status.value === row.status,
              onSelect: () => actions.setStatus(row, status),
            }));
          const copy = {
            id: 'copy',
            label: own && kind.copies ? moduleText(`${texts}copy`) : '',
            icon: <IconCopy />,
            onSelect: () => actions.copy(row),
          };
          const remove = {
            id: 'delete',
            label: deletion ? moduleText(`${texts}delete`) : '',
            icon: <IconTrash />,
            onSelect: () => actions.remove(row),
          };
          const [timer, log] = row.time?.can
            ? hourChoices(hours, {
                key: texts.slice(0, -1),
                id: row.id,
                title: row.title,
                whole: row.part_of?.title,
              })
            : [];
          // The time of what is finished is still logged by hand.
          const clocks = timer && !(row.muted && !hours?.isOn({ key: texts.slice(0, -1), id: row.id })) ? [timer] : [];
          const generic = [
            ...(own && canWrite && kind.copies && !kind.reviews ? [copy] : []),
            ...(deletion && !row.stays ? [remove] : []),
          ];
          const shortcuts = line?.shortcuts ?? [...clocks, ...generic];

          return (
            <tr
              key={row.id}
              onClick={picking ? (event) => selection?.onToggle(row.id, event.shiftKey) : view}
              className={`group/row cursor-pointer max-lg:flex max-lg:flex-wrap max-lg:items-center max-lg:gap-x-4 max-lg:gap-y-2 max-lg:px-4 max-lg:py-3 ${marked ? 'bg-[var(--surface-subtle)]' : 'hover:bg-[var(--surface-subtle)]'}`}
            >
              {selection && (
                <td
                  onClick={(event) => event.stopPropagation()}
                  className={`cursor-default ${picking ? 'max-lg:-ms-4 max-lg:-me-4 max-lg:self-start' : 'max-lg:hidden'}`}
                >
                  <Check
                    label={t('core.bulk.select_one', { name: row.title })}
                    checked={marked}
                    onChange={(range) => selection.onToggle(row.id, range)}
                  />
                </td>
              )}
              <td
                className={`${CELL} ${selection ? 'lg:ps-1' : 'lg:ps-4'} ${picking ? 'max-lg:w-[calc(100%-6rem)]' : drawLast ? 'max-lg:w-[calc(100%-5rem)]' : 'max-lg:w-[calc(100%-3.5rem)]'}`}
              >
                <span className="flex min-w-0 items-center gap-3">
                  {inside ? (
                    <span className="ms-3 inline-flex size-5 shrink-0 items-center justify-center self-start text-[var(--text-secondary)]">
                      <ModuleIcon name="list-tree" className="size-3.5" />
                    </span>
                  ) : (
                    <Picture row={row} covers={kind.reviews} />
                  )}
                  <span className="min-w-0 flex-1">
                    {row.for && !inside && (
                      <span className="block text-[11px] leading-4 break-words text-[var(--text-secondary)]">
                        <bdi>{row.for.text ?? moduleText(row.for.label ?? '')}</bdi>
                      </span>
                    )}
                    <Link
                      href={address}
                      onClick={(event) => {
                        if (picking)
                          event.preventDefault(); // The line itself takes it.
                        else event.stopPropagation();
                        if (line?.open && !picking) {
                          event.preventDefault();
                          line.open();
                        }
                      }}
                      className={`text-sm font-medium break-words ${row.muted ? 'text-[var(--text-secondary)]' : ''}`}
                    >
                      <bdi>{row.title}</bdi>
                    </Link>
                    {(row.within || row.stage) && (
                      <span className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs break-words text-[var(--text-secondary)]">
                        {row.within && (
                          <IconName icon={row.within_icon} small>
                            <bdi>{row.within}</bdi>
                          </IconName>
                        )}
                        {row.stage && <Tag name={row.stage.name} color={row.stage.color} />}
                      </span>
                    )}
                    {row.part_of && !inside && (
                      <span className="mt-0.5 flex text-xs">
                        <PartOf whole={row.part_of} texts={texts} />
                      </span>
                    )}
                    {row.waits && (
                      <span className="mt-0.5 block">
                        <WaitsFor waits={row.waits} icon />
                      </span>
                    )}
                    <Details row={row} texts={texts}>
                      {!(onOpen && listedParts(row).length) && (
                        <Share record={row} statuses={statuses ?? []} texts={texts} />
                      )}
                      {onOpen && listedParts(row).length > 0 && (
                        <button
                          type="button"
                          aria-expanded={!!open?.has(row.id)}
                          onClick={(event) => {
                            event.stopPropagation();
                            onOpen(row.id);
                          }}
                          className="inline-flex min-h-6 items-center gap-1 rounded hover:text-[var(--text-primary)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] max-lg:min-h-10"
                        >
                          <Share record={row} statuses={statuses ?? []} texts={texts} />
                          {open?.has(row.id) ? (
                            <IconChevronUp className="size-3.5" />
                          ) : (
                            <IconChevronDown className="size-3.5" />
                          )}
                        </button>
                      )}
                    </Details>
                  </span>
                </span>
              </td>
              {row.cells.map((cell, index) => {
                const status =
                  inline &&
                  !kind.reviews && // Its situation comes from the decisions.
                  cell.kind === 'status' &&
                  statuses?.find(({ value }) => value === cell.text);
                const drawn = index === row.cells.length - 1 && drawLast?.(row);

                return (
                  <td
                    key={index}
                    onClick={drawn || (status && changes) ? (event) => event.stopPropagation() : undefined}
                    className={`${CELL} ${drawn ? 'cursor-default max-lg:order-1 max-lg:ms-auto lg:py-0' : `max-lg:order-2 ${drawLast && index === 0 ? 'max-lg:ps-11' : ''}`} ${!inline && !drawLast && index === 0 ? 'max-lg:basis-full' : ''} ${
                      columns[index]?.text
                        ? cell.kind === 'none'
                          ? 'max-lg:hidden'
                          : 'break-words max-lg:text-xs'
                        : `${columns[index]?.wide ? 'max-lg:hidden' : ''} ${columns[index]?.extra ? 'max-xl:hidden' : ''}`
                    } ${look[index]}`}
                  >
                    {columns[index]?.text && (
                      <span className="me-1 text-[var(--text-secondary)] lg:hidden">{columns[index].text}:</span>
                    )}
                    {drawn ? (
                      drawn
                    ) : !status ? (
                      <RecordCell
                        cell={cell}
                        statuses={statuses ?? []}
                        compact={!kind.reviews || cell.kind !== 'status'}
                      />
                    ) : changes ? (
                      <Menu
                        label={t('core.records.status_of', {
                          name: row.title,
                          status: optionText(status),
                        })}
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
                className={`cursor-default ${row.turn ? 'max-lg:order-last' : 'max-lg:order-1 max-lg:self-start'} max-lg:ms-auto lg:pe-3 ${picking ? 'max-lg:hidden' : ''}`}
              >
                <div className="flex items-center justify-end gap-1">
                  {row.turn && (
                    <Button
                      className="min-h-9 text-[13px] whitespace-nowrap max-md:min-h-11 lg:order-last"
                      aria-label={`${moduleText(row.turn.label)}: ${row.title}`}
                      onClick={() => {
                        const ask = kind.asks?.find(({ name }) => name === row.turn?.ask);
                        if (ask) setAsking({ id: row.id, ask });
                      }}
                    >
                      {moduleText(row.turn.label)}
                    </Button>
                  )}
                  <span className="flex justify-end gap-0.5 transition-opacity max-lg:hidden lg:opacity-0 lg:group-focus-within/row:opacity-100 lg:group-hover/row:opacity-100 [@media(hover:none)]:opacity-100">
                    {!inline && own && (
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
                  {(changes || shortcuts.length > 0) && (own || line) && (
                    <Menu
                      className="lg:hidden"
                      label={t('core.records.actions')}
                      icon={<IconMore />}
                      choices={[
                        ...(line
                          ? line.more
                          : [
                              {
                                id: 'view',
                                label: t('core.records.view'),
                                icon: <IconEye />,
                                onSelect: view,
                              },
                            ]),
                        ...clocks,
                        ...(log ? [log] : []),
                        ...(changes ? choices(true) : []),
                        ...(line?.shortcuts ?? generic),
                      ]}
                    />
                  )}
                </div>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );

  return (
    <>
      {table}
      {asking && (
        <AskDrawer
          address={`${path}/${asking.id}`}
          texts={texts}
          ask={asking.ask}
          onClose={() => setAsking(undefined)}
        />
      )}
    </>
  );
}

/** The client of a record, or the person that it is, before its name. A record without one has an empty place, so that names align. */
function Picture({ row, covers }: { row: Row; covers?: boolean }) {
  if (covers) return <Small src={row.cover} className="h-14 w-12" />;
  const cell = row.for ?? row.picture;
  if (!cell) return null;
  if (cell.kind === 'client') return <Avatar name={cell.text ?? ''} image={cell.image} square large />;
  if (cell.kind === 'person') return <Avatar name={cell.text ?? ''} image={cell.image} team large />;

  return (
    <span
      aria-hidden="true"
      title={moduleText(cell.label ?? '')}
      className="inline-flex size-8 shrink-0 items-center justify-center rounded-[6px] border border-dashed border-[var(--border-strong)] text-[var(--text-tertiary)]"
    >
      <IconHome />
    </span>
  );
}

interface CheckProps {
  label: string;
  checked: boolean;
  some?: boolean;
  onChange: (range: boolean) => void;
}

/** A box with room for a finger around it. With Shift it takes everything since the last one. */
function Check({ label, checked, some = false, onChange }: CheckProps) {
  const element = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (element.current) element.current.indeterminate = some && !checked;
  });

  return (
    <label className="inline-flex h-11 w-11 cursor-pointer items-center justify-center align-middle">
      <input
        ref={element}
        type="checkbox"
        aria-label={label}
        checked={checked}
        onChange={() => {}}
        onClick={(event) => onChange(event.shiftKey)}
        className="size-4 accent-[var(--accent-solid)]"
      />
    </label>
  );
}

/** What comes below the name: the code, the marks, and the tags. */
function Details({ row, texts, children }: { row: Row; texts: string; children?: ReactNode }) {
  if (
    !row.code &&
    !row.marks?.length &&
    !row.tags?.length &&
    !row.parts?.length &&
    !row.repeats &&
    !row.comments &&
    !row.portal &&
    !row.time?.spent
  )
    return null;

  return (
    <span className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[var(--text-secondary)]">
      {row.code && (
        <span dir="ltr" className="font-mono whitespace-nowrap tabular-nums">
          {row.code}
        </span>
      )}
      {row.portal === 'shown' && <Seen />}
      {row.portal === 'held' && <span>{moduleText(`${texts}portal_held`)}</span>}
      {row.repeats && <RepeatSign />}
      {row.marks?.map((mark, index) => (
        <MarkText key={index} mark={mark} />
      ))}
      {children}
      <TimeSign time={row.time} />
      <CommentsSign count={row.comments} />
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
