import { useEffect, useRef, useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconButton,
  IconFilter,
  IconX,
  ModuleIcon,
  TabLinks,
  formatNumber,
  moduleText,
  t,
  useDismiss,
} from '../../../web/ui-kit';
import { BulkDialog, LeftOut, type BulkAnswer } from './BulkDialog';
import { CHOICE } from './Choices';
import { FilterPanel, SAVED } from './FilterPanel';
import { chosenOf, chosenText, queryOf, usedOf, type Chosen } from './filters';
import { useHold } from './fresh';
import { CARD, FLOATING, H2, INPUT, MUTED } from './look';
import { Amounts } from '../money/Amounts';
import { inTurn } from './queue';
import { TONES } from './RecordCell';
import { RecordTable, type DrawLast, type LineActs } from './RecordTable';
import { listedParts } from './parts';
import { nameOf, type Bulk, type List, type Listing, type Period, type Row, type View } from './types';
import { useRecordActions } from './useRecordActions';
import { BoardView } from './boards/BoardView';
import { ViewSwitch } from './boards/ViewSwitch';
import { Covers, LookSwitch, type Look } from './reviews/Covers';

// The most records that one change takes: modules.MaxBulk.
const MOST = 500;
const NOTHING: ReadonlySet<string> = new Set();

// How the person looks at records with images, until they leave.
let lastLook: Look = 'list';

const onPhone = () => window.matchMedia('(width < 48rem)').matches;

interface RecordListingProps extends Listing {
  list: List;
  /** The address of an action that creates a record from its name alone. */
  quickAdd?: string;
  /** The title of a group whose name is not a text, such as a day. */
  groupTitle?: (name: string) => string;
  acts?: (row: Row) => LineActs;
  drawLast?: DrawLast;
  /** A button exports everything that passes the filters, in place of a box to select each record. */
  exportsAll?: boolean;
  /** The name of the list, when it is another one of the same records: sdk.SideList. */
  side?: string;
}

/**
 * The records of a module, with their search, their filters, and what a person does to many of them. The
 * module chooses the filters, the columns, and the changes.
 */
export function RecordListing(props: RecordListingProps) {
  const {
    list,
    search = '',
    laterPage,
    quickAdd,
    with: within,
    listKey = '',
    saved = [],
    groupTitle,
    acts,
    drawLast,
    exportsAll,
    side,
    ...rest
  } = props;
  const { view, board, period, ...kind } = rest;
  const { url } = usePage();
  const [here, parameters = ''] = url.split('?');
  const tab = new URLSearchParams(parameters).get('tab') ?? undefined;
  const filters = list.filters ?? [];
  const actions = useRecordActions(kind);

  const [look, setLook] = useState(lastLook);
  const covers = !!kind.reviews && look === 'covers';
  const [text, setText] = useState(search);
  // What the person chose shows at once, and then the server says the same.
  const [choosing, setChoosing] = useState<Chosen>();
  const [panel, setPanel] = useState<string>();
  const [marked, setMarked] = useState(NOTHING);
  // Those that show their parts.
  const [open, setOpen] = useState(NOTHING);
  const [picking, setPicking] = useState(false);
  const [sheet, setSheet] = useState(false);
  const [asking, setAsking] = useState<{ action: Bulk; ids: string[] }>();
  const [result, setResult] = useState<BulkAnswer>();
  const [failed, setFailed] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const box = useRef<HTMLDivElement>(null);
  const last = useRef('');
  useEffect(() => () => clearTimeout(timer.current), []);
  useDismiss(box, panel !== undefined, () => setPanel(undefined));

  // The rows that someone is choosing do not change under them.
  useHold(marked.size > 0 || picking);

  const chosen = choosing ?? chosenOf(filters);
  const used = usedOf(filters, chosen);
  const say = (name: string, count: number) => moduleText(`${kind.texts}${name}`, { count });
  const parts = list.parts ?? 0;
  const wholes = say('count', list.total - parts);
  const counted = parts
    ? list.total > parts
      ? t('core.parts.both', { wholes, parts: say('count_parts', parts) })
      : say('count_parts', parts)
    : wholes;
  // The month and the day of the calendar stay while the person searches in it.
  const looking = { view, period: parameters.includes('at=') ? period : period && { ...period, at: '' } };
  const query = (now: Chosen, words: string, after?: string, place: { view?: View; period?: Period } = looking) =>
    queryOf(filters, now, { tab, search: words, after, ...place }).toString();

  const stop = () => {
    setMarked(NOTHING);
    setPicking(false);
  };
  const visit = (now: Chosen, words = text.trim(), after?: string, place = looking) => {
    clearTimeout(timer.current);
    // What the person no longer sees is never changed.
    setMarked(NOTHING);
    setResult(undefined);
    const address = query(now, words, after, place);
    router.get(
      address ? `${here}?${address}` : here,
      {},
      {
        preserveState: true,
        preserveScroll: !after,
        replace: !after && place.view === view,
        onFinish: () => setChoosing(undefined),
      },
    );
  };
  const choose = (now: Chosen) => {
    setChoosing(now);
    visit(now);
  };
  const clear = () => {
    setText('');
    setChoosing({});
    visit({}, '');
  };

  const groups = (list.groups ?? [{ name: '', label: '', count: list.total }])
    .map((group) => ({ ...group, rows: list.rows.filter((row) => (row.group ?? '') === group.name) }))
    .filter((group) => group.rows.length > 0);
  const order = groups.flatMap((group) =>
    group.rows.flatMap((row) => [row.id, ...(open.has(row.id) ? listedParts(row).map((part) => part.id) : [])]),
  );
  const everything = exportsAll ? kind.bulk.find(({ name }) => name === 'export') : undefined;
  const selectable = kind.bulk.length > 0 && !exportsAll;
  const whole = marked.size > 0 && marked.size === order.length && order.every((id) => marked.has(id));
  // Nobody knows here the state of a record of another page.
  const elsewhere = [...marked].some((id) => !order.includes(id));
  const shown = list.rows.flatMap((row) => [row, ...listedParts(row)]);
  const offered = kind.bulk.filter(
    ({ only }) => !only || elsewhere || shown.some((row) => marked.has(row.id) && row.state === only),
  );

  const mark = (ids: string[], on: boolean) => {
    const next = new Set(marked);
    for (const id of ids) {
      if (on) next.add(id);
      else next.delete(id);
    }
    setMarked(next);
    setResult(undefined);
  };
  const toggle = (id: string, range: boolean) => {
    const from = order.indexOf(last.current);
    const to = order.indexOf(id);
    mark(range && from >= 0 ? order.slice(Math.min(from, to), Math.max(from, to) + 1) : [id], !marked.has(id));
    last.current = id;
  };
  // The IDs of what passes the filters, also on the other pages.
  const reachEverything = async (then: (ids: string[]) => void) => {
    const all = new URLSearchParams(query(chosen, search));
    for (const [name, value] of Object.entries(within ?? {})) all.set(`with.${name}`, value);
    if (side) all.set('list', side);
    setFailed(false);
    try {
      const response = await fetch(`${kind.path}/ids?${all}`, { headers: { Accept: 'application/json' } });
      if (!response.ok) throw new Error(`The list answered ${response.status}`);
      const { ids } = (await response.json()) as { ids: string[] };
      then(ids);
    } catch {
      setFailed(true);
    }
  };

  return (
    <div className="space-y-4">
      {(!!list.sums?.length || !!list.notes?.length) && <ListSums sums={list.sums ?? []} notes={list.notes ?? []} />}
      {list.tabs && (
        <TabLinks
          label={t('core.records.lists')}
          linkComponent={Link}
          current={list.tab ?? ''}
          tabs={list.tabs.map((one, index) => ({
            id: one.name,
            label: moduleText(one.label),
            count: one.count,
            href: addressOf(here, { ...(index > 0 && { tab: one.name }), ...(view && { view }) }),
          }))}
        />
      )}

      <div className="flex flex-wrap items-center gap-2">
        <form
          role="search"
          className="min-w-0 max-w-md flex-1 max-md:basis-full"
          onSubmit={(event) => {
            event.preventDefault();
            visit(chosen);
          }}
        >
          <input
            type="search"
            name="search"
            aria-label={t('core.records.search')}
            placeholder={moduleText(`${kind.texts}search_help`)}
            autoComplete="off"
            maxLength={100}
            value={text}
            onChange={(event) => {
              const { value } = event.target;
              setText(value);
              clearTimeout(timer.current);
              timer.current = setTimeout(() => visit(chosen, value.trim()), 400);
            }}
            className={`min-h-10 w-full placeholder:text-[var(--text-secondary)] max-md:min-h-11 ${INPUT}`}
          />
        </form>
        {kind.views && (
          <ViewSwitch
            views={kind.views}
            value={view}
            onChange={(next) => {
              stop();
              visit(chosen, text.trim(), undefined, { view: next, period: undefined });
            }}
          />
        )}
        {kind.reviews && (
          <LookSwitch
            value={look}
            onChange={(next) => {
              lastLook = next;
              stop();
              setLook(next);
            }}
          />
        )}
        {selectable && !covers && order.length > 0 && (
          <Button
            className="min-h-11 lg:hidden"
            onClick={() => {
              setResult(undefined);
              if (picking) stop();
              else setPicking(true);
            }}
          >
            {picking ? t('core.bulk.select_cancel') : t('core.bulk.select')}
          </Button>
        )}
        {filters.length > 0 && (
          <div className="ms-auto flex items-center gap-2">
            <div ref={box} className="relative">
              <Button
                className="min-h-10 max-md:min-h-11"
                aria-expanded={panel !== undefined}
                onClick={() => {
                  if (panel !== undefined) setPanel(undefined);
                  else setPanel(onPhone() ? '' : saved.length > 0 && used.length === 0 ? SAVED : filters[0].name);
                }}
              >
                <IconFilter />
                {t('core.records.filters')}
                {used.length > 0 && <span className="tabular-nums">({formatNumber(used.length)})</span>}
              </Button>
              {panel !== undefined && (
                <FilterPanel
                  filters={filters}
                  chosen={chosen}
                  onChange={choose}
                  saved={saved}
                  listKey={listKey}
                  records={counted}
                  at={panel}
                  onOpen={setPanel}
                  onClose={() => setPanel(undefined)}
                />
              )}
            </div>
            {everything && list.total > 0 && (
              <Button
                className="min-h-10 max-md:min-h-11"
                onClick={() => reachEverything((ids) => setAsking({ action: everything, ids }))}
              >
                {t('core.records.export_action')}
              </Button>
            )}
          </div>
        )}
      </div>

      {used.length > 0 && (
        <ul aria-label={t('core.filters.active')} className="flex flex-wrap items-center gap-2">
          {used.map((filter) => (
            <li
              key={filter.name}
              className="inline-flex max-w-full items-center rounded-md border border-[var(--border-subtle)] bg-[var(--surface-base)] text-[13px]"
            >
              <button
                type="button"
                onClick={() => setPanel(filter.name)}
                className="min-h-8 min-w-0 truncate rounded-s-md ps-2.5 pe-1 hover:bg-[var(--surface-subtle)] max-md:min-h-10"
              >
                <span className={MUTED}>{nameOf(filter)}:</span> {chosenText(filter, chosen[filter.name])}
              </button>
              <button
                type="button"
                aria-label={t('core.filters.remove', { filter: nameOf(filter) })}
                onClick={() => choose({ ...chosen, [filter.name]: [] })}
                className={`inline-flex size-8 shrink-0 items-center justify-center rounded-e-md hover:bg-[var(--surface-subtle)] hover:text-[var(--text-primary)] max-md:size-10 ${MUTED}`}
              >
                <IconX className="size-3.5" />
              </button>
            </li>
          ))}
          {used.length > 1 && (
            <li>
              <Button variant="ghost" className="min-h-8 text-[13px]" onClick={() => choose({})}>
                {t('core.filters.clear')}
              </Button>
            </li>
          )}
          <li className={`ms-auto text-[13px] tabular-nums max-md:hidden ${MUTED}`}>{counted}</li>
        </ul>
      )}

      {whole && list.total > order.length && (
        <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-center text-sm">
          {say('page_selected', order.length)}{' '}
          <button
            type="button"
            className="font-medium underline underline-offset-4"
            onClick={() => reachEverything((ids) => setMarked(new Set(ids)))}
          >
            {list.total > MOST ? t('core.bulk.select_first', { count: MOST }) : say('select_all', list.total)}
          </button>
        </p>
      )}
      {failed && (
        <p role="alert" className="text-sm text-[var(--status-danger)]">
          {t('core.bulk.failed')}
        </p>
      )}

      {view && board && period && (
        <BoardView
          key={view}
          kind={kind}
          view={view}
          board={board}
          period={period}
          shows={(status) => {
            const values = chosen.status ?? [];
            const final = kind.statuses?.find((one) => one.value === status)?.final;

            return values.length === 0 || values.includes(status) || (!final && values.includes('open'));
          }}
          onShow={(status) => choose({ ...chosen, status: [...(chosen.status ?? []), status] })}
          onPeriod={(next) => visit(chosen, search, undefined, { view, period: next })}
        />
      )}
      {groups.map((group) => (
        <section
          key={group.name}
          aria-label={group.label ? (groupTitle?.(group.name) ?? moduleText(group.label)) : undefined}
          className="space-y-2"
        >
          {group.label && (
            <h2 className={`flex items-baseline gap-2 text-start ${H2}`}>
              {groupTitle?.(group.name) ?? moduleText(group.label)}
              {!groupTitle && (
                <span className={`text-xs font-normal tabular-nums ${MUTED}`}>{formatNumber(group.count)}</span>
              )}
            </h2>
          )}
          {covers ? (
            <Covers kind={kind} rows={group.rows} />
          ) : (
            <div className={CARD}>
              <RecordTable
                kind={kind}
                columns={list.columns ?? []}
                rows={group.rows}
                actions={actions}
                acts={acts}
                drawLast={drawLast}
                open={list.nested ? open : undefined}
                onOpen={
                  list.nested
                    ? (id) => {
                        const next = new Set(open);
                        if (!next.delete(id)) next.add(id);
                        else
                          mark(
                            list.rows
                              .filter((row) => row.id === id)
                              .flatMap((row) => listedParts(row).map((part) => part.id)),
                            false,
                          );
                        setOpen(next);
                      }
                    : undefined
                }
                selection={
                  selectable ? { marked, picking, onToggle: toggle, onMark: (rows, on) => mark(rows, on) } : undefined
                }
              />
              {quickAdd && <QuickAdd address={quickAdd} label={moduleText(`${kind.texts}create`)} />}
            </div>
          )}
        </section>
      ))}
      {!view && groups.length === 0 && (
        <div className={CARD}>
          <div className="space-y-3 px-5 py-12 text-center text-sm">
            <p className={MUTED}>{moduleText(list.empty)}</p>
            {(used.length > 0 || search) && <Button onClick={clear}>{t('core.records.clear_filters')}</Button>}
          </div>
          {quickAdd && <QuickAdd address={quickAdd} label={moduleText(`${kind.texts}create`)} />}
        </div>
      )}

      {list.hint && <p className={`text-start text-xs ${MUTED}`}>{moduleText(list.hint, list.hint_values)}</p>}
      {(laterPage || list.more) && (
        <div className="flex gap-2">
          {laterPage && <Button onClick={() => visit(chosen)}>{t('core.records.first_page')}</Button>}
          {list.more && (
            <Button onClick={() => visit(chosen, search, groups.at(-1)?.rows.at(-1)?.id)}>
              {t('core.records.next_page')}
            </Button>
          )}
        </div>
      )}

      {result && marked.size === 0 && !picking && (
        <Outcome
          result={result}
          selectLeft={(count) => say('select_left', count)}
          onSelect={(ids) => {
            setResult(undefined);
            setMarked(new Set(ids));
          }}
          onClose={() => setResult(undefined)}
        />
      )}
      {(marked.size > 0 || picking) && (
        <div
          role="toolbar"
          aria-label={t('core.bulk.toolbar')}
          className={`flex max-w-full flex-wrap items-center gap-1 text-sm max-md:w-full ${FLOATING}`}
        >
          <span aria-live="polite" className="px-2.5 font-medium whitespace-nowrap tabular-nums">
            {say('selected', marked.size)}
          </span>
          <span className="flex flex-wrap items-center gap-0.5 border-s border-[var(--border-subtle)] ps-1 max-md:hidden">
            {offered.map((action) => (
              <button
                key={action.name}
                type="button"
                disabled={marked.size === 0}
                onClick={() => setAsking({ action, ids: [...marked] })}
                className="inline-flex min-h-9 items-center gap-2 rounded-md px-2.5 font-medium whitespace-nowrap hover:bg-[var(--surface-subtle)] focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)] disabled:opacity-50"
              >
                <ModuleIcon name={action.icon} className={`size-4 shrink-0 ${MUTED}`} />
                {moduleText(action.label)}
              </button>
            ))}
          </span>
          <Button className="ms-auto min-h-11 md:hidden" disabled={marked.size === 0} onClick={() => setSheet(true)}>
            {t('core.bulk.choose_action')}
          </Button>
          <IconButton label={t('core.bulk.clear')} onClick={stop}>
            <IconX />
          </IconButton>
        </div>
      )}
      {sheet && (
        <Dialog title={say('selected', marked.size)} onClose={() => setSheet(false)}>
          <div className="-mx-2">
            {offered.map((action) => (
              <button
                key={action.name}
                type="button"
                className={CHOICE}
                onClick={() => {
                  setSheet(false);
                  setAsking({ action, ids: [...marked] });
                }}
              >
                <ModuleIcon name={action.icon} className={`size-4 shrink-0 ${MUTED}`} />
                {moduleText(action.label)}
              </button>
            ))}
          </div>
          <Button variant="ghost" onClick={() => setSheet(false)}>
            {t('core.form.cancel')}
          </Button>
        </Dialog>
      )}
      {asking && (
        <BulkDialog
          path={kind.path}
          texts={kind.texts}
          action={asking.action}
          ids={asking.ids}
          customs={filters.some((filter) => filter.text)}
          onClose={() => setAsking(undefined)}
          onDone={(answer) => {
            setAsking(undefined);
            stop();
            setResult(answer);
            router.reload();
          }}
        />
      )}
      {actions.dialog}
    </div>
  );
}

/** What the records add up to, above the list. */
function ListSums({ sums, notes }: { sums: NonNullable<List['sums']>; notes: NonNullable<List['notes']> }) {
  return (
    <section className="space-y-2 text-start">
      <dl className="grid gap-4 sm:grid-cols-3">
        {sums.map((sum) => (
          <div key={sum.label} className={`${CARD} p-4`}>
            <dt className={`text-xs ${MUTED}`}>{moduleText(sum.label)}</dt>
            <dd className="mt-1 text-xl font-semibold tabular-nums">
              <Amounts all={sum.amounts ?? []} />
            </dd>
            <dd className={`mt-0.5 text-xs ${TONES[sum.tone ?? '']}`}>{moduleText(sum.about.key, sum.about.values)}</dd>
          </div>
        ))}
      </dl>
      {notes.map((note, at) => (
        <p key={at} className={`text-sm ${TONES[note.tone ?? '']}`}>
          {moduleText(note.key, note.values)}
        </p>
      ))}
    </section>
  );
}

function addressOf(path: string, parameters: Record<string, string>): string {
  const query = new URLSearchParams(parameters).toString();

  return query ? `${path}?${query}` : path;
}

interface OutcomeProps {
  result: BulkAnswer;
  selectLeft: (count: number) => string;
  onSelect: (ids: string[]) => void;
  onClose: () => void;
}

/** What a change to many records did. It stays at the bottom, where the person asked for it. */
function Outcome({ result, selectLeft, onSelect, onClose }: OutcomeProps) {
  const left = result.left.flatMap((reason) => reason.ids);

  return (
    <div role="status" className={`max-w-full min-w-[min(100%,30rem)] space-y-2 text-start ${FLOATING}`}>
      <p className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md bg-[var(--status-positive-soft)] px-3 py-2 text-sm text-[var(--status-positive)]">
        <span className="flex-1">{result.notice ?? t('core.bulk.left_past', { count: left.length })}</span>
        {left.length > 0 && (
          <button type="button" className="underline underline-offset-4" onClick={() => onSelect(left)}>
            {selectLeft(left.length)}
          </button>
        )}
        <button type="button" aria-label={t('core.bulk.dismiss')} onClick={onClose}>
          <IconX />
        </button>
      </p>
      {left.length > 0 && <LeftOut left={result.left} past />}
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
