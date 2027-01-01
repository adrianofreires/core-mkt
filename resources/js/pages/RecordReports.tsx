import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, router } from '@inertiajs/react';
import {
  Button,
  Drawer,
  currencyName,
  formatAmount,
  formatMoney,
  formatNumber,
  formatTenths,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { PageLinks } from '../hours/PageLinks';
import type { Page } from '../hours/types';
import { AgencyLayout } from '../layouts/AgencyLayout';
import { TurnButtons, useTurns } from '../records/asks/Turns';
import type { Turn } from '../records/asks/asks';
import { dayAs } from '../records/boards/days';
import { FileDrawer, type ReportFile } from '../records/FileDrawer';
import { useFresh } from '../records/fresh';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../records/look';
import {
  ChoiceField,
  Says,
  Segments,
  StatementCard,
  type Go,
  type Say,
  type Statement,
  type SumsChoice,
} from '../records/Statements';
import { TONES } from '../records/RecordCell';
import type { Kind, Said, Tone } from '../records/types';

interface Named {
  name: string;
  label: string;
}

interface Explanation {
  label: Said;
  lines: Said[];
}

interface Measure {
  label: string;
  amount?: number;
  permille?: number;
  about: Said;
  explain?: Explanation;
}

interface Cell {
  amount?: number;
  permille?: number;
  ratio?: number;
  texts?: Said[];
  tone?: Tone;
  empty?: boolean;
}

interface Detail {
  statements: Statement[];
  notes: Said[];
  go?: Go;
}

interface Row {
  kind?: 'group' | 'part' | 'sum' | 'aside';
  label?: Said;
  text?: string;
  number?: string;
  about?: Said;
  folds?: boolean;
  /** A group has none. */
  cells: Cell[] | null;
  go?: Go;
  tag?: Say;
  detail?: Detail;
}

interface Table {
  label: Said;
  about?: Said;
  whole?: boolean;
  columns: { month?: string; label?: Said; text?: string; about?: Said; words?: boolean }[];
  rows: Row[];
}

/** Numbers side by side, in one currency: sdk.Report. */
interface Report {
  title: Said;
  about?: Said;
  currency: string;
  currencies: string[];
  start?: Say;
  choices?: SumsChoice[];
  more?: SumsChoice[];
  blocks: {
    title?: Said;
    says?: Say[];
    measures?: Measure[];
    table?: Table;
    explain?: Explanation;
    lines?: Said[];
    steps?: Check[];
    /** The main button of the page, and the others. */
    act?: Turn;
    turns?: Turn[];
  }[];
}

/** Something to look at before the person goes on, which stops nobody: sdk.Check. */
interface Check {
  text: Said;
  about?: Said;
  done?: boolean;
  turns?: Turn[];
  go?: Go;
}

interface RecordReportsProps extends Kind {
  report: Report;
  modes: Named[];
  mode: string;
  tabs: Named[];
  tab: string;
  pages?: Page[];
  heading: string;
  /** Nothing where a mode has no button for it. */
  file?: ReportFile;
}

const said = (text: Said) => moduleText(text.key, text.values);

/** One of the pages with the numbers of a module side by side: sdk.Reports. */
export default function RecordReports({
  report,
  modes,
  mode,
  tabs,
  tab,
  pages,
  heading,
  file,
  ...kind
}: RecordReportsProps) {
  const { path, module } = kind;
  const { title, about, currency, currencies, start, choices = [], more = [], blocks } = report;
  useFresh(['report'], module);
  const { start: ask, drawer } = useTurns('', kind.texts, []);
  const base = `${path}/reports`;
  const [filing, setFiling] = useState(false);
  const at = (changed: Record<string, string>) => {
    const chosen = Object.fromEntries([...choices, ...more].map(({ name, value }) => [name, value]));
    const usual = { mode: mode === modes[0].name ? '' : mode, view: tab === tabs[0].name ? '' : tab };
    const now = { ...usual, ...chosen, currency: currencies.length > 1 ? currency : '', ...changed };
    const query = new URLSearchParams(Object.entries(now).filter(([, value]) => value)).toString();

    return `${base}${query && `?${query}`}`;
  };
  // What is chosen stays when the person changes the mode or the page, and the other one ignores what it does not have.
  const segments = (label: string, name: string, all: Named[], now: string) =>
    all.length > 1 && (
      <Segments
        label={label}
        all={all.map((one, place) => ({
          value: one.name,
          name: moduleText(one.label),
          href: at({ [name]: place === 0 ? '' : one.name }),
        }))}
        now={now}
      />
    );
  const choose = (choice: SumsChoice) =>
    choice.buttons ? (
      <Labelled key={choice.name} label={moduleText(choice.label)}>
        <Segments
          label={moduleText(choice.label)}
          all={choice.options.map(({ value, text, label }) => ({
            value,
            name: text || moduleText(label ?? ''),
            href: at({ [choice.name]: value }),
          }))}
          now={choice.value}
        />
      </Labelled>
    ) : (
      <ChoiceField
        key={choice.name}
        choice={choice}
        onChange={(value) => router.get(at({ [choice.name]: value }), {}, { preserveScroll: true })}
      />
    );
  const picker = currencies.length > 1 && (
    <Labelled label={t('core.overview.currency')}>
      <Segments
        label={t('core.overview.currency')}
        all={currencies.map((one) => ({ value: one, name: currencyName(one), href: at({ currency: one }) }))}
        now={currency}
      />
    </Labelled>
  );

  return (
    <AgencyLayout title={moduleText(heading)} subtitle={moduleText(`${kind.texts}reports_about`)}>
      <div className="space-y-4 text-start">
        {pages && <PageLinks pages={pages} current={base} />}
        <div className="flex flex-wrap items-center justify-between gap-3">
          {segments(moduleText(`${kind.texts}reports_title`), 'view', tabs, tab) || <span />}
          {modes.length > 1 && (
            <div className="flex items-center gap-2">
              <span aria-hidden="true" className={`text-xs ${MUTED}`}>
                {t('core.reports.mode')}
              </span>
              {segments(t('core.reports.mode'), 'mode', modes, mode)}
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1 basis-60">
            <h2 className="text-lg font-semibold">{said(title)}</h2>
            {about && <p className={`text-sm ${MUTED}`}>{said(about)}</p>}
          </div>
          {file && !start && <Button onClick={() => setFiling(true)}>{moduleText(file.label)}</Button>}
        </div>
        {start && (
          <section className={`${CARD} space-y-4 p-6`}>
            <p className="max-w-prose text-sm">{said(start.text)}</p>
            {start.go && (
              <Link href={start.go.href} className={`inline-block ${PRIMARY_LINK}`}>
                {said(start.go.label)}
              </Link>
            )}
          </section>
        )}
        {(choices.length > 0 || (more.length === 0 && picker)) && (
          <div className="flex flex-wrap items-end gap-3">
            {choices.map(choose)}
            {more.length === 0 && picker}
          </div>
        )}
        {more.length > 0 && (
          <Folded label={t('core.reports.more')}>
            {more.map(choose)}
            {picker}
          </Folded>
        )}
        {blocks.map(({ title: heads, says, measures, table, explain, lines, steps, act, turns }, place) => (
          <div key={place}>
            {heads && <h3 className="mb-3 pt-3 font-semibold">{said(heads)}</h3>}
            {says && <Says says={says} title={t('core.reports.says')} />}
            {measures && <Measures measures={measures} currency={currency} />}
            {table && <TableCard key={`${mode} ${said(table.label)}`} table={table} currency={currency} />}
            {explain && <Explain explain={explain} />}
            {steps && <Checks steps={steps} start={ask} />}
            {lines && (
              <div className="mt-3 max-w-prose space-y-1 text-sm">
                {lines.map((line, at) => (
                  <p key={at}>{said(line)}</p>
                ))}
              </div>
            )}
            {(act || turns) && (
              <div className="mt-3 flex flex-wrap gap-2">
                {act && (
                  <Button variant="primary" onClick={() => ask(act)}>
                    {moduleText(act.label)}
                  </Button>
                )}
                {turns && <TurnButtons turns={turns} start={ask} />}
              </div>
            )}
          </div>
        ))}
      </div>
      {drawer}
      {file && filing && (
        <FileDrawer
          file={file}
          path={`${base}/file`}
          given={{
            ...Object.fromEntries([...choices, ...more].map(({ name, value }) => [name, value])),
            currency: currencies.length > 1 ? currency : '',
          }}
          onClose={() => setFiling(false)}
        />
      )}
    </AgencyLayout>
  );
}

function Checks({ steps, start }: { steps: Check[]; start: (turn: Turn) => void }) {
  return (
    <ul className={`${CARD} divide-y divide-[var(--border-subtle)]`}>
      {steps.map(({ text, about, done, turns, go }, place) => (
        <li key={place} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3 text-sm">
          <div className="min-w-0 flex-1 basis-60">
            <p className="flex flex-wrap items-center gap-2">
              <span className={`text-xs ${done ? TONES.positive : TONES.warning}`}>
                {t(done ? 'core.reports.done' : 'core.reports.to_see')}
              </span>
              <span className={done ? '' : 'font-medium'}>{said(text)}</span>
            </p>
            {about && <p className={MUTED}>{said(about)}</p>}
          </div>
          {turns && <TurnButtons turns={turns} start={start} />}
          {go && (
            <Link href={go.href} className="inline-flex min-h-11 items-center underline underline-offset-4">
              {said(go.label)}
            </Link>
          )}
        </li>
      ))}
    </ul>
  );
}

function Labelled({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <p aria-hidden="true" className="mb-1 text-sm font-medium">
        {label}
      </p>
      {children}
    </div>
  );
}

/** What a small screen keeps closed until somebody asks for it. */
function Folded({ label, children }: { label: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className="min-h-11 text-sm underline underline-offset-4 md:hidden"
      >
        {label}
      </button>
      <div className={`flex-wrap items-end gap-3 md:flex ${open ? 'flex' : 'hidden'}`}>{children}</div>
    </div>
  );
}

function Explain({ explain: { label, lines } }: { explain: Explanation }) {
  return (
    <details className="text-sm">
      <summary className={`w-fit cursor-pointer underline-offset-4 hover:underline ${MUTED}`}>{said(label)}</summary>
      <div className="mt-2 max-w-prose space-y-2">
        {lines.map((line) => (
          <p key={line.key}>{said(line)}</p>
        ))}
      </div>
    </details>
  );
}

function Measures({ measures, currency }: { measures: Measure[]; currency: string }) {
  return (
    <dl className={`grid gap-4 ${measures.length > 1 ? 'grid-cols-2 xl:grid-cols-4' : ''}`}>
      {measures.map(({ label, amount, permille, about, explain }) => (
        <div key={label} className={`${CARD} p-4`}>
          <dt className={measures.length > 1 ? `text-xs ${MUTED}` : H2}>{moduleText(label)}</dt>
          <dd
            className={`mt-1 text-xl font-semibold tabular-nums ${(permille ?? 0) < 0 ? 'text-[var(--status-danger)]' : ''}`}
          >
            {amount !== undefined ? (
              formatMoney(amount, currency)
            ) : permille !== undefined ? (
              formatTenths(permille)
            ) : (
              <None />
            )}
          </dd>
          <dd className={measures.length > 1 ? `mt-0.5 text-xs ${MUTED}` : 'mt-1 text-sm'}>{said(about)}</dd>
          {explain && (
            <dd className="mt-3">
              <Explain explain={explain} />
            </dd>
          )}
        </div>
      ))}
    </dl>
  );
}

function None() {
  return (
    <>
      <span aria-hidden="true">–</span>
      <span className="sr-only">{t('core.reports.none')}</span>
    </>
  );
}

const STICKY = 'sticky start-0 z-10 max-w-40 min-w-32 px-3 py-2 text-start align-top sm:max-w-64 sm:min-w-44';

function TableCard({ table: { label, about, whole, columns, rows }, currency }: { table: Table; currency: string }) {
  const [open, setOpen] = useState<string[]>([]);
  const [seen, setSeen] = useState<Row>();
  const box = useRef<HTMLDivElement>(null);
  // The latest months are what a person looks for first, and a small screen does not have room for all.
  useEffect(() => {
    const { current } = box;
    if (current && columns.some(({ month }) => month)) {
      const end = current.scrollWidth - current.clientWidth;
      current.scrollLeft = getComputedStyle(current).direction === 'rtl' ? -end : end;
    }
  }, [columns.length]);
  const years = new Set(columns.flatMap(({ month }) => month?.slice(0, 4) ?? []));
  const nameOf = (row: Row) => row.text || (row.label ? said(row.label) : '');
  let inside = '';
  const shown = rows.flatMap((row) => {
    if (row.kind !== 'part') {
      inside = row.folds ? nameOf(row) : '';
    }

    return row.kind === 'part' && inside && !open.includes(inside) ? [] : [row];
  });

  return (
    <section className={CARD}>
      {about && <p className={`px-4 py-3 text-xs ${MUTED}`}>{said(about)}</p>}
      <div
        ref={box}
        className="relative overflow-x-auto rounded-b-lg"
        tabIndex={0}
        role="region"
        aria-label={said(label)}
      >
        <table className={`w-full border-collapse tabular-nums ${columns.length > 7 ? 'text-xs' : 'text-sm'}`}>
          <caption className="sr-only">{said(label)}</caption>
          <thead>
            <tr className="border-y border-[var(--border-subtle)]">
              <th scope="col" className={`${STICKY} bg-[var(--surface-base)]`}>
                <span className="sr-only">{t('core.reports.line')}</span>
              </th>
              {columns.map(({ month, label: name, text, about: note, words }, at) => (
                <th
                  key={at}
                  scope="col"
                  className={`px-1.5 py-2 align-top font-medium last:pe-3 ${words ? 'text-start' : 'text-end'} ${month ? 'whitespace-nowrap' : ''}`}
                >
                  {month
                    ? dayAs(month, { month: 'short', year: years.size > 1 ? '2-digit' : undefined }).replace('.', '')
                    : text || (name && said(name))}
                  {note && <span className={`block text-[11px] font-normal ${MUTED}`}>{said(note)}</span>}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {shown.map((row, at) => {
              const { kind, number, folds, go, about: note, cells, tag, detail } = row;
              const key = nameOf(row);
              const surface = kind === 'sum' ? 'bg-[var(--surface-subtle)]' : 'bg-[var(--surface-base)]';
              const name = (
                <>
                  {number && <bdi className={MUTED}>{number}. </bdi>}
                  <bdi>{nameOf(row)}</bdi>
                </>
              );

              if (kind === 'group') {
                return (
                  <tr key={key} className="border-b border-[var(--border-subtle)] bg-[var(--surface-subtle)]">
                    <th scope="colgroup" colSpan={columns.length + 1} className="px-3 py-2.5 text-start font-semibold">
                      <span className="sticky start-3 inline-block max-w-[calc(100vw-4rem)]">
                        {name}
                        {note && <span className={`block text-xs font-normal ${MUTED}`}>{said(note)}</span>}
                      </span>
                    </th>
                  </tr>
                );
              }

              return (
                <tr
                  key={`${key} ${row.text ?? ''} ${at}`}
                  className={`border-b border-[var(--border-subtle)] last:border-0 ${surface}`}
                >
                  <th
                    scope="row"
                    className={`${STICKY} ${surface} break-words ${kind === 'part' ? 'ps-6 font-normal' : kind === 'aside' ? 'font-normal' : 'font-medium'} ${kind === 'sum' ? 'font-semibold' : ''}`}
                  >
                    {folds ? (
                      <button
                        type="button"
                        aria-expanded={open.includes(key)}
                        onClick={() => setOpen(open.includes(key) ? open.filter((one) => one !== key) : [...open, key])}
                        className="text-start underline decoration-[var(--border-strong)] underline-offset-4 max-md:min-h-11"
                      >
                        {name}
                      </button>
                    ) : detail ? (
                      <button
                        type="button"
                        aria-haspopup="dialog"
                        onClick={() => setSeen(row)}
                        className="text-start underline decoration-[var(--border-strong)] underline-offset-4 max-md:min-h-11"
                      >
                        {name}
                      </button>
                    ) : go ? (
                      <Link
                        href={go.href}
                        title={said(go.label)}
                        className="underline decoration-[var(--border-strong)] underline-offset-4 max-md:inline-block max-md:min-h-11"
                      >
                        {name}
                        <span className="sr-only">. {said(go.label)}</span>
                      </Link>
                    ) : (
                      name
                    )}
                    {note && <span className={`block text-xs font-normal ${MUTED}`}>{said(note)}</span>}
                    {tag && (
                      <span className={`block text-xs font-normal ${TONES[tag.tone ?? '']}`}>{said(tag.text)}</span>
                    )}
                  </th>
                  {(cells ?? []).map(({ amount, permille, ratio, texts, tone, empty }, place) => (
                    <td
                      key={place}
                      className={`px-1.5 py-2 align-top last:pe-3 ${columns[place].words ? 'min-w-20 text-start' : 'text-end whitespace-nowrap'} ${kind === 'sum' ? 'font-semibold' : ''} ${
                        tone === 'danger' ? 'text-[var(--status-danger)]' : amount === 0 ? MUTED : ''
                      }`}
                    >
                      {amount !== undefined && <bdi dir="ltr">{formatAmount(amount, currency, whole)}</bdi>}
                      {permille !== undefined && (
                        <bdi dir="ltr" className={amount === undefined ? '' : `block text-[11px] font-normal ${MUTED}`}>
                          {formatTenths(permille)}
                        </bdi>
                      )}
                      {ratio !== undefined && (
                        <bdi dir="ltr">{formatNumber(ratio / 100, undefined, 2).replace('-', '−')}</bdi>
                      )}
                      {texts?.map((text) => (
                        <span
                          key={text.key}
                          className={`block ${amount === undefined ? '' : `text-[11px] font-normal ${MUTED}`}`}
                        >
                          {said(text)}
                        </span>
                      ))}
                      {amount === undefined && permille === undefined && ratio === undefined && !texts && !empty && (
                        <None />
                      )}
                    </td>
                  ))}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {seen?.detail && (
        <Drawer title={nameOf(seen)} onClose={() => setSeen(undefined)}>
          <div className="space-y-4">
            {seen.detail.statements.map((one) => (
              <StatementCard key={one.label.key} statement={one} currency={currency} />
            ))}
            {seen.detail.notes.map((note) => (
              <p key={note.key} className="text-sm">
                {said(note)}
              </p>
            ))}
            {seen.detail.go && (
              <Link href={seen.detail.go.href} className="inline-block text-sm underline underline-offset-4">
                {said(seen.detail.go.label)}
              </Link>
            )}
          </div>
        </Drawer>
      )}
    </section>
  );
}
