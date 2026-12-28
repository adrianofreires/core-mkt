import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import { Button, IconCheck, ModuleIcon, formatList, formatNumber, moduleText, t } from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { LeftOut, type Left } from '../records/BulkDialog';
import { ColumnsStep, NEW, NONE, type Place } from '../records/import/ColumnsStep';
import {
  MAX_NAME,
  byKind,
  byRole,
  drafts as draftsOf,
  guessKind,
  guessMap,
  knownNames,
  orderOf,
  personFor,
  statusFor,
  unique,
  type Kind,
  type Order,
} from '../records/import/convert';
import { Steps, TEXT_BUTTON } from '../records/import/parts';
import { batchOf, prepare, type Into, type Ready } from '../records/import/prepare';
import { MAX_BYTES, Unreadable, plain, read, type Found } from '../records/import/read';
import { ReviewStep } from '../records/import/ReviewStep';
import { SendStep } from '../records/import/SendStep';
import { findKnown, findPeople, send, type Count, type Past, type Refused } from '../records/import/server';
import { Undo } from '../records/import/Undo';
import { CARD, MUTED, PRIMARY_LINK } from '../records/look';
import { TONES } from '../records/RecordCell';
import { nameOf, optionText, type Field, type Option } from '../records/types';

interface ImportProps {
  /** The address of the list that the person came from, and the key of its kind. */
  path: string;
  kind: string;
  kinds: Kind[];
  clients: string[];
  createsClients: boolean;
  past: Past[];
  max: number;
  days: number;
}

interface Open {
  name: string;
  found: Found;
  /** Who of the team has each address of the file. */
  emails: Record<string, string>;
}

const START: Place = { mode: NEW, name: '', client: '' };
const isPerson = (option: Option) => option.as === 'person';
// Those with a date, which is 03/04 in one country and 04/03 in another.
const DATED: Field['kind'][] = ['date', 'moment', 'period'];
const NOTHING = new Set<number>();
const EMPTY = { headers: [], rows: [], lines: [] };

/** Brings records from a file of another tool. The browser reads the file, and the server checks each value. */
export default function RecordImport({
  path,
  kind: asked,
  kinds,
  clients,
  createsClients,
  past,
  max,
  days,
}: ImportProps) {
  const { user } = usePage<SharedProps>().props;
  const [step, setStep] = useState(0);
  const [file, setFile] = useState<Open>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [key, setKey] = useState(asked);
  const [map, setMap] = useState<string[]>([]);
  const [open, setOpen] = useState(false);
  const [order, setOrder] = useState<Order>();
  const [place, setPlace] = useState(START);
  const [picked, setPicked] = useState<Record<string, string>>({});
  const [keepFinished, setKeepFinished] = useState(true);
  const [keepArchived, setKeepArchived] = useState(false);
  const [fixes, setFixes] = useState<Record<string, string>>({});
  const [out, setOut] = useState(NOTHING);
  const [again, setAgain] = useState(false);
  const [known, setKnown] = useState<{ of: string; at: Set<number> }>();
  const [refused, setRefused] = useState<Refused[]>([]);
  const [made, setMade] = useState<{
    id: string;
    text: string;
    path: string;
    list: string;
    counts: Count[];
    undone?: Left[];
  }>();
  const [undoing, setUndoing] = useState(false);
  const sent = useRef({ id: '', of: '' });

  const kind = kinds.find((one) => one.key === key) ?? kinds[0];
  const table = file?.found.table ?? EMPTY;

  const move = (to: number) => {
    setStep(to);
    setError('');
    scrollTo(0, 0);
  };

  /** Starts again from the columns, with what the names of the file suggest. */
  const start = (found: Found, next: Kind) => {
    setKey(next.key);
    setMap(guessMap(found.table, next));
    setOpen(false);
    setPicked({});
    setFixes({});
    setOut(NOTHING);
    setAgain(false);
    setKeepFinished(true);
    setKeepArchived(false);
    setRefused([]);
    const title = found.title.trim();
    setPlace({
      mode: NEW,
      name: [...title.slice(0, 1).toLocaleUpperCase(), ...title.slice(1)].slice(0, MAX_NAME).join(''),
      client: clients.find((name) => plain(title).includes(plain(name))) ?? '',
    });
  };

  const take = async (chosen: File) => {
    setError('');
    setBusy(true);
    try {
      if (chosen.size > MAX_BYTES) throw new Unreadable('core.import.too_big');
      const found = await read(chosen.name, new Uint8Array(await chosen.arrayBuffer()), knownNames(kinds));
      const lines = found.table.rows.length;
      if (lines > max)
        throw new Unreadable('core.import.too_many', { count: formatNumber(lines), max: formatNumber(max) });
      const emails = unique(
        found.table.rows.flatMap((row) => row.flatMap((cell) => cell.match(/[^\s,;<>()[\]]+@[^\s,;<>()[\]]+/g) ?? [])),
      );
      const people =
        emails.length > 0 &&
        kinds.some((one) => one.fields.some((field) => field.kind === 'people' || field.options?.some(isPerson)));
      setFile({
        name: chosen.name,
        found,
        emails: people ? (await findPeople(path, emails.map((one) => one.toLowerCase()).slice(0, 1000))).people : {},
      });
      setOrder(undefined);
      setMade(undefined);
      start(found, guessKind(found.table, kinds, asked));
      move(1);
    } catch (reason) {
      setError(reason instanceof Unreadable ? reason.message : t('core.import.unreadable'));
    }
    setBusy(false);
  };

  const dates = useMemo(() => {
    const names = new Set(kind.fields.filter((field) => DATED.includes(field.kind)).map((field) => field.name));

    return orderOf(table.rows.flatMap((row) => row.filter((_, at) => names.has(map[at]))));
  }, [table, map, kind]);
  const drafts = useMemo(
    () =>
      draftsOf({
        table,
        kind,
        map,
        order: order ?? dates.order,
        zone: user.timeZone,
        fixes,
        emails: file?.emails,
        picked,
      }),
    [table, kind, map, order, dates, user.timeZone, fixes, file, picked],
  );

  const people = byKind(kind, 'people')?.options ?? [];
  const matches = useMemo(() => {
    const names = unique(drafts.flatMap((draft) => draft.people));

    return new Map(names.map((name) => [plain(name), personFor(name, people, file?.emails ?? {})]));
  }, [drafts, people, file]);
  const matchOf = (name: string) => matches.get(plain(name)) ?? { id: '', sure: false };
  const intoField = byRole(kind, 'into');
  const fromFile = !!intoField && map.includes(intoField.name) && drafts.some((draft) => draft.into);

  const prepared = useMemo(() => {
    // The names that differ only in accents and capitals are one, as they were on the second step.
    const statuses = new Map(unique(drafts.map((draft) => draft.status)).map((name) => [plain(name), name]));
    const chosen = new Map(
      Object.entries(picked).map(([name, value]) => {
        const [what, ...rest] = name.split(':');

        return [`${what}:${plain(rest.join(':'))}`, value];
      }),
    );
    const takers = new Map(kind.takers.toReversed().map((one) => [plain(optionText(one)), one]));
    const created = new Map<string, Into>();
    const intoOf = (name: string, client: string): Into | null => {
      if (place.mode === NONE) return null;
      if (place.mode !== NEW) return { id: place.mode, name: '', client: '' };
      const wanted = fromFile ? name : place.name.trim();
      if (!wanted) return null;
      const exists = takers.get(plain(wanted));
      if (exists) return { id: exists.value, name: optionText(exists), client: exists.detail ?? '' };
      const one = created.get(plain(wanted)) ?? { id: '', name: wanted, client };
      one.client ||= client;
      created.set(plain(wanted), one);

      return one;
    };

    return prepare(drafts, table, kind, {
      statusOf: (name) => chosen.get(`status:${plain(name)}`) ?? statusFor(statuses.get(plain(name)) ?? name, kind),
      personOf: (name) => chosen.get(`person:${plain(name)}`) ?? matchOf(name).id,
      intoOf,
      client: drafts.some((draft) => draft.client) ? '' : place.client,
      keepFinished,
      keepArchived,
      out,
    });
  }, [drafts, table, kind, picked, place, fromFile, matches, keepFinished, keepArchived, out]);

  // Asks the server which rows already exist, among those that are not inside another one.
  const lookup = useMemo(() => {
    const email = byRole(kind, 'email')?.name;
    const names = new Set([kind.fields[0].name, email]);
    const tops = prepared.rows.filter((row) => row.whole < 0 && row.name);
    const { batch, at } = batchOf(kind, tops, '', '-');
    for (const row of batch.rows)
      row.values = Object.fromEntries(Object.entries(row.values).filter(([name]) => names.has(name)));

    return { batch, at, of: JSON.stringify(batch) };
  }, [prepared, kind]);
  const reviewing = step === 2 && !made;
  useEffect(() => {
    if (!reviewing || !lookup.at.length || known?.of === lookup.of) return;
    let live = true;
    findKnown(kind.path, lookup.batch)
      .then((answer) => live && setKnown({ of: lookup.of, at: new Set(answer.known.map((one) => lookup.at[one])) }))
      .catch(() => live && setError(t('core.import.failed')));

    return () => {
      live = false;
    };
  }, [reviewing, lookup.of]);

  const checking = reviewing && lookup.at.length > 0 && known?.of !== lookup.of;
  const exists = (row: Ready) => !!known?.at.has(row.whole >= 0 ? row.whole : row.at);
  const whole = refused.filter((one) => one.row < 0);
  const wrongOf = (row: Ready) => [
    ...row.wrong,
    ...refused
      .filter((one) => one.row === row.at)
      .map((one) => {
        const field = kind.fields.find((other) => other.name === one.field);

        return {
          column: map.indexOf(one.field),
          text: field ? `${nameOf(field)}: ${one.message}` : one.message,
        };
      }),
  ];
  const broken = prepared.rows
    .map((row) => ({ row, wrong: wrongOf(row) }))
    .filter((one) => one.wrong.length > 0 && (again || !exists(one.row)));
  const bad = new Set(broken.map((one) => one.row.at));
  const same = prepared.rows.filter((row) => row.whole < 0 && exists(row));
  const going = prepared.rows.filter((row) => !bad.has(row.at) && (again || !exists(row)));

  const taker = kinds.find((one) => one.key === kind.into);
  const created = unique(going.flatMap((row) => (row.into && !row.into.id ? [row.into.name] : [])));
  const unknown = unique(going.map((row) => (row.into ? (row.into.id ? '' : row.into.client) : row.client))).filter(
    (name) => !clients.some((one) => plain(one) === plain(name)),
  );
  const wholes = going.filter((row) => row.whole < 0).length;
  const parts = going.length - wholes;
  const sum = formatList(
    [
      created.length > 0 && taker && moduleText(`${taker.texts}count`, { count: created.length }),
      unknown.length > 0 && createsClients && t('core.client.count', { count: unknown.length }),
      wholes > 0 && moduleText(`${kind.texts}count`, { count: wholes }),
      parts > 0 && moduleText(`${kind.texts}count_parts`, { count: parts }),
    ].filter((one) => typeof one === 'string'),
  );

  const outside = unique(going.flatMap((row) => row.outside));
  const unread = table.headers.filter(
    (name, at) =>
      !map[at] && !(plain(name) === 'assignee' && byKind(kind, 'people')) && table.rows.some((row) => row[at]),
  );
  // A part of another record never lacks a field.
  const wanted = kind.fields.filter((field) => field.wanted);
  const incomplete = going.filter((row) => row.whole < 0 && wanted.some((field) => !row.values[field.name]));
  const lacking = wanted.filter((field) => incomplete.some((row) => !row.values[field.name]));
  const notes: ReactNode[] = [
    incomplete.length > 0 &&
      t('core.fields.import_incomplete', { count: incomplete.length, fields: formatList(lacking.map(nameOf)) }),
    outside.length > 0 &&
      t('core.import.note_outside', {
        records: moduleText(`${kind.texts}count`, { count: going.filter((row) => row.outside.length).length }),
        names: some(outside),
      }),
    !!file?.found.left.length && t('core.import.note_left', { what: formatList(file.found.left) }),
    unread.length > 0 && t('core.import.note_columns', { count: unread.length, names: some(unread) }),
    unknown.length > 0 &&
      (createsClients
        ? t('core.import.note_clients', { count: unknown.length, names: some(unknown) })
        : t('core.import.note_no_clients', { names: some(unknown) })),
  ].filter(Boolean);

  const change =
    <Value,>(set: (value: Value) => void) =>
    (value: Value) => {
      setRefused([]);
      setError('');
      set(value);
    };

  const submit = () => {
    if (!file) return;
    const { batch, at } = batchOf(kind, going, '', file.name);
    // The same request sent again, after a lost answer, imports once.
    const of = JSON.stringify(batch);
    if (sent.current.of !== of) sent.current = { id: crypto.randomUUID(), of };
    batch.id = sent.current.id;
    setBusy(true);
    setError('');
    setRefused([]);
    send(kind.path, batch)
      .then((answer) => {
        if (answer.errors.length) {
          setRefused(answer.errors.map((one) => ({ ...one, row: one.row < 0 ? -1 : at[one.row] })));

          return;
        }
        setMade({
          id: batch.id,
          text: sum,
          path: kind.path,
          list: kind.into ? `${kind.path}?tab=all` : kind.path,
          counts: answer.counts,
        });
        router.reload({ only: ['past', 'kinds', 'clients'] });
        scrollTo(0, 0);
      })
      .catch(() => setError(t('core.import.failed')))
      .finally(() => setBusy(false));
  };

  const restart = () => {
    setMade(undefined);
    setFile(undefined);
    setKnown(undefined);
    move(0);
  };

  let content: ReactNode;
  if (made) content = <Made {...made} days={days} onUndo={() => setUndoing(true)} onAgain={restart} />;
  else if (step === 0 || !file)
    content = (
      <SendStep
        kinds={kinds}
        asked={asked}
        past={past}
        max={max}
        days={days}
        zone={user.timeZone}
        error={error}
        busy={busy}
        onFile={take}
      />
    );
  else
    content = (
      <div className="max-w-5xl space-y-5 text-start">
        <Steps at={step} />
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
          <bdi className="font-medium break-all">{file.name}</bdi>
          <span className={MUTED}>
            {file.found.tool} · {t('core.import.lines', { count: table.rows.length })}
          </span>
          <button
            type="button"
            onClick={() => (step === 1 ? restart() : move(1))}
            className={`${TEXT_BUTTON} ${MUTED}`}
          >
            {step === 1 ? t('core.import.change_file') : t('core.import.back_to_columns')}
          </button>
        </div>
        {step === 1 ? (
          <ColumnsStep
            table={table}
            kinds={kinds}
            kind={kind}
            onKind={(next) => start(file.found, kinds.find((one) => one.key === next) ?? kind)}
            map={map}
            onMap={change(setMap)}
            open={open}
            onOpen={() => setOpen(true)}
            drafts={drafts}
            dates={{ ...dates, order: order ?? dates.order }}
            onOrder={change(setOrder)}
            place={place}
            onPlace={change(setPlace)}
            clients={clients}
            picked={picked}
            onPick={(name, value) => change(setPicked)({ ...picked, [name]: value })}
            personFor={matchOf}
            finished={prepared.finished}
            archived={prepared.archived}
            keepFinished={keepFinished}
            onKeepFinished={change(setKeepFinished)}
            keepArchived={keepArchived}
            onKeepArchived={change(setKeepArchived)}
            onNext={() => move(2)}
          />
        ) : (
          <ReviewStep
            table={table}
            kind={kind}
            going={going}
            broken={checking ? [] : broken}
            known={checking ? [] : same}
            again={again}
            onAgain={change(setAgain)}
            sum={sum}
            notes={notes}
            fixes={fixes}
            onFix={(name, value) => change(setFixes)({ ...fixes, [name]: value })}
            out={out.size}
            onOut={(rows) => change(setOut)(new Set([...out, ...rows]))}
            onAllBack={() => change(setOut)(NOTHING)}
            checking={checking}
            busy={busy}
            failed={error || whole.map((one) => one.message).join(' ')}
            onSend={submit}
          />
        )}
      </div>
    );

  return (
    <AgencyLayout
      title={t('core.import.title')}
      actions={
        <Link href={path} className={`text-sm underline underline-offset-4 ${MUTED}`}>
          {t('core.import.back')}
        </Link>
      }
    >
      {content}
      {made && undoing && (
        <Undo
          past={made}
          onClose={() => setUndoing(false)}
          onDone={(left) => {
            setMade({ ...made, undone: left });
            router.reload({ only: ['past', 'kinds', 'clients'] });
          }}
        />
      )}
    </AgencyLayout>
  );
}

/** The first names of a list, and how many more there are. */
function some(names: string[]): string {
  const more = names.length - 5;

  return `${names.slice(0, 5).join(', ')}${more > 0 ? ` ${t('core.bulk.and_more', { count: more })}` : ''}`;
}

interface MadeProps {
  text: string;
  /** The list with everything that came in. */
  list: string;
  days: number;
  undone?: Left[];
  onUndo: () => void;
  onAgain: () => void;
}

/** What the import brought, or what stayed after the person took it back. */
function Made({ text, list, days, undone, onUndo, onAgain }: MadeProps) {
  return (
    <div role="status" className={`${CARD} max-w-3xl space-y-4 p-5`}>
      <div className="flex items-start gap-3">
        {undone ? (
          <span className={MUTED}>
            <ModuleIcon name="undo" className="mt-0.5 size-5" />
          </span>
        ) : (
          <IconCheck className={`mt-0.5 size-5 shrink-0 ${TONES.positive}`} />
        )}
        <div>
          <h2 className="text-lg font-semibold tracking-tight">
            {undone ? t('core.import.undone') : t('core.import.done')}
          </h2>
          <p className="mt-1 text-sm">
            {undone
              ? undone.length
                ? t('core.import.undone_left')
                : t('core.import.undone_all')
              : t('core.import.came_in', { what: text })}
          </p>
        </div>
      </div>
      {undone && undone.length > 0 && <LeftOut left={undone} open past />}
      {!undone && <p className={`max-w-[70ch] text-sm ${MUTED}`}>{t('core.import.done_help', { days })}</p>}
      <div className="flex flex-wrap gap-2">
        {!undone && (
          <>
            <Link href={list} className={PRIMARY_LINK}>
              {t('core.import.see')}
            </Link>
            <Button onClick={onUndo}>{t('core.import.undo_import')}</Button>
          </>
        )}
        <Button variant={undone ? 'primary' : 'ghost'} onClick={onAgain}>
          {t('core.import.another')}
        </Button>
      </div>
    </div>
  );
}
