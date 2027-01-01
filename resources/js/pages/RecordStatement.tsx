import { useRef, useState } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  IconCheck,
  Notice,
  SelectField,
  formatDateTime,
  formatNumber,
  moduleText,
  t,
} from '../../../web/ui-kit';
import { AgencyLayout, type SharedProps } from '../layouts/AgencyLayout';
import { LeftOut, type Left } from '../records/BulkDialog';
import { orderOf, type Order } from '../records/import/convert';
import { DropFile, Section } from '../records/import/parts';
import { MAX_BYTES, Unreadable, decode, read, type Table } from '../records/import/read';
import { TakeBack } from '../records/import/Undo';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../records/look';
import { suggested, type Answers } from '../records/statement/answers';
import {
  KNOWN,
  enough,
  guess,
  isOfx,
  movements,
  ofx,
  withoutHeader,
  type BankFile,
  type Role,
} from '../records/statement/bank';
import { Columns } from '../records/statement/Columns';
import { Review } from '../records/statement/Review';
import { MANY, type Picked } from '../records/statement/several';
import {
  readStatement,
  saveStatement,
  undoStatement,
  type PastStatement,
  type Reading,
  type Sent,
} from '../records/statement/server';
import type { Option, Said } from '../records/types';

interface StatementProps {
  /** The address of the list, and the start of the keys of its texts. */
  path: string;
  texts: string;
  accounts: Option[];
  past: PastStatement[];
  /** The account that the person came from, or empty. */
  account: string;
  max: number;
  days: number;
}

interface Seen {
  sent: Sent;
  file: BankFile;
  reading: Reading;
}

/** Compares the records with the file of a bank. The browser reads it, and only its movements reach the server. */
export default function RecordStatement({ path, texts, accounts, past, account: asked, max, days }: StatementProps) {
  const { user } = usePage<SharedProps>().props;
  const input = useRef<HTMLInputElement>(null);
  const [account, setAccount] = useState(
    accounts.some((one) => one.value === asked) ? asked : accounts.length === 1 ? accounts[0].value : '',
  );
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [table, setTable] = useState<{ name: string; table: Table }>();
  const [seen, setSeen] = useState<Seen>();
  const [answers, setAnswers] = useState<Answers>({});
  const [picked, setPicked] = useState<Picked>({});
  const [refused, setRefused] = useState<{ row: number; message: string }>();
  const [made, setMade] = useState<{
    id: string;
    said: Said[];
    undone?: Left[];
  }>();
  const [undoing, setUndoing] = useState<string>();
  const request = useRef({ id: '', of: '' });

  const chosen = accounts.find((one) => one.value === account);
  const currency = chosen?.detail ?? '';

  /** Asks what the lines are. "before" are the answers of the person for the same file. */
  const compare = async (sent: Sent, file: BankFile, before?: Answers) => {
    const { reading, refused: why } = await readStatement(path, sent);
    if (!reading)
      throw new Unreadable('core.statement.failed', {
        why: why?.message ?? '',
      });
    setAnswers(suggested(reading, sent, before));
    setPicked((known) => ({
      ...known,
      ...Object.fromEntries(
        reading.lines.flatMap(({ answer, parts }) => (answer && parts ? [[answer, { parts }]] : [])),
      ),
    }));
    setSeen({ sent, file, reading });
    setRefused(undefined);
    scrollTo(0, 0);
  };

  const attempt = async (run: () => Promise<void>) => {
    setBusy(true);
    setError('');
    try {
      await run();
    } catch (reason) {
      setError(reason instanceof Unreadable ? reason.message.trim() : t('core.statement.unreadable'));
    }
    setBusy(false);
  };

  const open = (name: string, file: BankFile) => {
    if (!file.lines.length) throw new Unreadable('core.statement.empty');
    if (file.lines.length > max)
      throw new Unreadable('core.statement.too_many', {
        count: formatNumber(file.lines.length),
        max: formatNumber(max),
      });
    const { source, balance, balance_on, lines } = file;

    return compare(
      {
        account,
        name,
        currency: file.currency,
        source,
        balance,
        balance_on,
        lines,
      },
      file,
    );
  };

  const take = (chosen: File) =>
    attempt(async () => {
      if (chosen.size > MAX_BYTES) throw new Unreadable('core.import.too_big');
      const bytes = new Uint8Array(await chosen.arrayBuffer());
      const text = decode(bytes);
      if (isOfx(text)) return open(chosen.name, ofx(text, currency));
      const found = withoutHeader((await read(chosen.name, bytes, KNOWN)).table);
      const roles = guess(found);
      const days = orderOf(found.rows.map((row) => row[roles.indexOf('date')] ?? ''));
      // The person only answers what the file does not say.
      if (enough(roles) && roles.includes('text') && days.sure)
        return open(chosen.name, movements(found, roles, days.order, currency));
      setTable({ name: chosen.name, table: found });
      scrollTo(0, 0);
    });

  const restart = () => {
    setSeen(undefined);
    setTable(undefined);
    setMade(undefined);
    setError('');
    setRefused(undefined);
    scrollTo(0, 0);
  };

  const confirm = () => {
    if (!seen) return;
    const of = JSON.stringify([seen.sent, answers]);
    // The same request sent again, after a lost answer, counts once.
    if (request.current.of !== of) request.current = { id: crypto.randomUUID(), of };
    setBusy(true);
    setError('');
    setRefused(undefined);
    saveStatement(path, request.current.id, seen.sent, answers)
      .then((answer) => {
        if (answer.refused) {
          setRefused(answer.refused);

          return;
        }
        setMade({ id: answer.id ?? '', said: answer.said ?? [] });
        router.reload({ only: ['past'] });
        scrollTo(0, 0);
      })
      .catch(() => setError(t('core.import.failed')))
      .finally(() => setBusy(false));
  };

  /** The answers for the same file again. Many records that the server refused have changed, so the person chooses them again. */
  const kept = () =>
    Object.fromEntries(
      Object.entries(answers).filter(([at, answer]) => +at !== refused?.row || !answer.startsWith(MANY)),
    );

  const undo = undoing && (
    <TakeBack
      question={t('core.statement.undo_question')}
      help={t('core.statement.undo_help')}
      confirm={t('core.statement.undo')}
      done={t('core.statement.undone')}
      run={() => undoStatement(path, undoing)}
      onClose={() => setUndoing(undefined)}
      onDone={(left) => {
        if (made?.id === undoing) setMade({ ...made, undone: left });
        router.reload({ only: ['past'] });
      }}
    />
  );

  let content;
  if (made)
    content = (
      <section className={`${CARD} max-w-2xl space-y-4 p-5 text-sm`}>
        <h2 className={`flex items-center gap-2 ${H2}`}>
          <IconCheck className="size-5 text-[var(--status-positive)]" />
          {made.undone ? t('core.statement.undone') : t('core.statement.done')}
        </h2>
        {made.undone ? (
          made.undone.length > 0 ? (
            <LeftOut
              left={made.undone}
              open
              title={t('core.import.stayed', {
                count: made.undone.reduce((sum, one) => sum + one.count, 0),
              })}
            />
          ) : (
            <p>{t('core.statement.undone_all')}</p>
          )
        ) : (
          <>
            <ul className="list-disc space-y-1 ps-5">
              {made.said.map((one) => (
                <li key={one.key}>{moduleText(one.key, one.values)}</li>
              ))}
            </ul>
            <p className={MUTED}>{t('core.statement.done_help', { days })}</p>
          </>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Link href={path} className={PRIMARY_LINK}>
            {t('core.statement.go_list')}
          </Link>
          <Button onClick={restart}>{t('core.statement.another')}</Button>
          {!made.undone && (
            <Button variant="ghost" onClick={() => setUndoing(made.id)}>
              {t('core.import.undo')}
            </Button>
          )}
        </div>
      </section>
    );
  else if (seen)
    content = (
      <Review
        {...seen}
        path={path}
        texts={texts}
        picked={picked}
        onPick={(answer, pick) => setPicked({ ...picked, [answer]: pick })}
        account={chosen?.text ?? ''}
        answers={answers}
        onAnswers={(next) => {
          setRefused(undefined);
          setAnswers(next);
        }}
        refused={refused}
        busy={busy}
        error={error}
        onChange={restart}
        onAgain={() => attempt(() => compare(seen.sent, seen.file, kept()))}
        onSend={confirm}
      />
    );
  else if (table)
    content = (
      <Columns
        name={table.name}
        table={table.table}
        currency={currency}
        busy={busy}
        error={error}
        onChange={restart}
        onNext={(roles: Role[], order: Order) =>
          attempt(() => open(table.name, movements(table.table, roles, order, currency)))
        }
      />
    );
  else
    content = (
      <div className="max-w-4xl space-y-5">
        <p className={`max-w-[70ch] text-start text-sm ${MUTED}`}>{moduleText(`${texts}statement_about`)}</p>
        {accounts.length === 0 ? (
          <p className={`${CARD} p-4 text-sm`}>{t('core.statement.no_account')}</p>
        ) : (
          <>
            <div className="sm:max-w-md">
              <SelectField
                label={t('core.statement.account')}
                value={account}
                onChange={(event) => setAccount(event.target.value)}
              >
                {!account && <option value="">{t('core.statement.choose_account')}</option>}
                {accounts.map((one) => (
                  <option key={one.value} value={one.value}>
                    {one.text}
                  </option>
                ))}
              </SelectField>
            </div>
            {account && (
              <DropFile
                about={t('core.statement.formats', { max: formatNumber(max) })}
                accept=".ofx,.csv,.tsv,.txt,.xlsx"
                input={input}
                busy={busy}
                error={error}
                onFile={take}
              />
            )}
            <Section title={t('core.statement.where')} about={t('core.statement.where_help')} />
          </>
        )}
        {past.length > 0 && (
          <Section title={t('core.statement.past', { days })}>
            <ul className="divide-y divide-[var(--border-subtle)]">
              {past.map((one) => (
                <li key={one.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-sm">
                  <span className="min-w-0 flex-1 basis-60">
                    <bdi className="block font-medium break-all">{one.file}</bdi>
                    <span className={MUTED}>
                      <bdi>{one.account}</bdi> · {formatDateTime(one.at, user.timeZone)}
                    </span>
                  </span>
                  {one.undone ? (
                    <span className={MUTED}>{t('core.import.undone_short')}</span>
                  ) : (
                    <Button variant="ghost" onClick={() => setUndoing(one.id)}>
                      {t('core.import.undo')}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          </Section>
        )}
      </div>
    );

  return (
    <AgencyLayout
      title={moduleText(`${texts}statement`)}
      actions={
        <Link href={path} className={`text-sm underline underline-offset-4 ${MUTED}`}>
          {t('core.import.back')}
        </Link>
      }
    >
      {error && seen && <Notice tone="danger">{error}</Notice>}
      {content}
      {undo}
    </AgencyLayout>
  );
}
