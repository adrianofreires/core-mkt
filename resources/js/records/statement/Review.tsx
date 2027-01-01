import { useState, type ReactNode } from 'react';
import { Button, Notice, formatDate, formatMoney, moduleText, t } from '../../../../web/ui-kit';
import { TEXT_BUTTON } from '../import/parts';
import { CARD, H2, MUTED } from '../look';
import { Options } from '../Options';
import type { Option } from '../types';
import { answer, balanceAfter, common, type Answers } from './answers';
import type { BankFile } from './bank';
import { SKIP, type Match, type Part, type Reading, type Sent } from './server';
import { MANY, free, uses, type Picked } from './several';
import { SeveralDrawer } from './SeveralDrawer';

interface ReviewProps {
  path: string;
  /** The start of the keys of the texts of the module. */
  texts: string;
  picked: Picked;
  onPick: (answer: string, pick: Picked[string]) => void;
  sent: Sent;
  file: BankFile;
  reading: Reading;
  account: string;
  answers: Answers;
  onAnswers: (answers: Answers) => void;
  refused?: { row: number; message: string };
  busy: boolean;
  error: string;
  onChange: () => void;
  /** Reads the same file again, because something changed in the meantime. */
  onAgain: () => void;
  onSend: () => void;
}

const PAGE = 50;

/** Each movement of the bank, with what the system thinks that it is. Nothing changes until the person confirms. */
export function Review(props: ReviewProps) {
  const { sent, file, reading, account, answers, onAnswers, refused, busy, onSend } = props;
  const [also, setAlso] = useState({ at: -1, count: 0 });
  const [several, setSeveral] = useState(-1);

  const by = (...states: Match['state'][]) =>
    reading.lines.flatMap((line, at) => (states.includes(line.state) ? [at] : []));
  const fresh = by('new');
  const there = by('there');
  const left = by('left');
  const known = by('known');
  const out = by('out');
  const used = uses(answers);
  const waiting = fresh.filter((at) => !answers[at]).length;
  const count = fresh.length - waiting;
  const changed = [...there, ...left].filter((at) => answers[at] !== reading.lines[at].answer).length;

  const choose = (at: number, value: string) => {
    const next = answer(reading, answers, at, value);
    setAlso({ at, count: next.also });
    onAnswers(next.answers);
  };
  const pick = (answer: string, parts: Part[], why: string) => {
    props.onPick(answer, { parts, why });
    choose(several, answer);
    setSeveral(-1);
  };
  const line = (at: number) => (
    <Line
      key={at}
      sent={sent.lines[at]}
      currency={reading.currency}
      match={reading.lines[at]}
      // What another line already is cannot be this one too.
      own={(reading.lines[at].options ?? []).filter((one) => free(reading, answers, used, at, one.value))}
      shared={common(reading, sent.lines[at].amount)}
      value={answers[at] ?? ''}
      many={moduleText(`${props.texts}statement_many_${sent.lines[at].amount > 0 ? 'in' : 'out'}`)}
      pick={props.picked[answers[at]]}
      onChange={(value) => (value === MANY ? setSeveral(at) : choose(at, value))}
      also={also.at === at ? also.count : 0}
      error={refused?.row === at ? refused.message : ''}
    />
  );

  const here = balanceAfter(reading, sent, answers, props.picked);
  const money = (amount: number) => formatMoney(amount, reading.currency);
  const day = formatDate(reading.until);
  const same = here === sent.balance;

  return (
    <div className="max-w-5xl space-y-5 text-start">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <bdi className="font-medium break-all">{sent.name}</bdi>
        <bdi className={MUTED}>{account}</bdi>
        <button type="button" onClick={props.onChange} className={`${TEXT_BUTTON} ${MUTED}`}>
          {t('core.import.change_file')}
        </button>
      </div>
      {several >= 0 && (
        <SeveralDrawer
          path={props.path}
          texts={props.texts}
          sent={sent}
          at={several}
          currency={reading.currency}
          value={answers[several]?.startsWith(MANY) ? answers[several] : ''}
          isFree={(value) => free(reading, answers, used, several, value)}
          onClose={() => setSeveral(-1)}
          onUse={pick}
        />
      )}
      {reading.notes.map((note) =>
        note.tone === 'warning' ? (
          <Notice key={note.key} tone="warning">
            {moduleText(note.key, note.values)}
          </Notice>
        ) : (
          <p key={note.key} className={`${CARD} px-4 py-3 text-sm`}>
            {moduleText(note.key, note.values)}
          </p>
        ),
      )}

      <section className={CARD}>
        <div className={`px-4 py-3 ${fresh.length > 0 ? 'border-b border-[var(--border-subtle)]' : ''}`}>
          <h2 className={H2}>{t('core.statement.new', { count: fresh.length })}</h2>
          {fresh.length > 0 && <p className={`mt-0.5 max-w-[70ch] text-sm ${MUTED}`}>{t('core.statement.new_help')}</p>}
        </div>
        <Paged rows={fresh}>{line}</Paged>
      </section>

      {there.length > 0 && (
        <Folded
          title={t('core.statement.there', { count: there.length })}
          about={t('core.statement.there_help')}
          open={there.includes(refused?.row ?? -1)}
        >
          <Paged rows={there}>{line}</Paged>
        </Folded>
      )}
      {left.length > 0 && (
        <Folded title={t('core.statement.left', { count: left.length })} about={t('core.statement.left_help')}>
          <Paged rows={left}>{line}</Paged>
        </Folded>
      )}
      {out.length > 0 && (
        <Folded title={t('core.statement.out', { count: out.length })}>
          <Paged rows={out}>
            {(at) => (
              <li key={at} className="px-4 py-3 text-sm">
                <Movement sent={sent.lines[at]} currency={reading.currency} />
                <Why match={reading.lines[at]} />
              </li>
            )}
          </Paged>
        </Folded>
      )}
      {(known.length > 0 || file.balances > 0 || file.unread > 0) && (
        <ul className={`space-y-1 text-sm ${MUTED}`}>
          {known.length > 0 && <li>{t('core.statement.known', { count: known.length })}</li>}
          {file.balances > 0 && <li>{t('core.statement.balances', { count: file.balances })}</li>}
          {file.unread > 0 && <li>{t('core.statement.unread', { count: file.unread })}</li>}
        </ul>
      )}

      <section className={`${CARD} space-y-1 p-4 text-sm`} aria-live="polite">
        <h2 className={H2}>{t('core.statement.balance')}</h2>
        {!sent.balance_on ? (
          <>
            <p>{t('core.statement.balance_here', { here: money(here), day })}</p>
            <p className={MUTED}>{t('core.statement.balance_unknown')}</p>
          </>
        ) : same ? (
          <p>{t('core.statement.balance_same', { here: money(here), day })}</p>
        ) : (
          <>
            <p>
              {t('core.statement.balance_other', {
                bank: money(sent.balance),
                here: money(here),
                apart: money(Math.abs(here - sent.balance)),
                day,
              })}
            </p>
            <p className={MUTED}>
              {waiting > 0
                ? t('core.statement.balance_waiting', { count: waiting })
                : t('core.statement.balance_check')}
            </p>
          </>
        )}
      </section>

      {refused && (
        <div className="space-y-2">
          <Notice tone="danger">{refused.message}</Notice>
          <Button disabled={busy} onClick={props.onAgain}>
            {t('core.statement.again')}
          </Button>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        {count + there.length + changed > 0 && (
          <Button variant="primary" disabled={busy} onClick={onSend}>
            {count > 0 ? t('core.statement.confirm', { count }) : t('core.statement.confirm_none')}
          </Button>
        )}
        {waiting > 0 && <p className={`text-sm ${MUTED}`}>{t('core.statement.waiting', { count: waiting })}</p>}
      </div>
    </div>
  );
}

interface LineProps {
  sent: Sent['lines'][number];
  currency: string;
  match: Match;
  own: Option[];
  shared: Option[];
  value: string;
  /** The choice of many records, and those of the answer. */
  many: string;
  pick?: Picked[string];
  onChange: (value: string) => void;
  /** How many other lines took the same answer. */
  also: number;
  error: string;
}

function Line({ sent, currency, match, own, shared, value, many, pick, onChange, also, error }: LineProps) {
  return (
    <li className="grid gap-x-6 gap-y-2 px-4 py-3 text-sm lg:grid-cols-[1fr_22rem] lg:items-start">
      <Movement sent={sent} currency={currency} />
      <div className="space-y-1">
        <select
          aria-label={t('core.statement.what', {
            text: sent.text || formatDate(sent.day),
          })}
          aria-invalid={error ? true : undefined}
          value={value.startsWith(MANY) ? MANY : value}
          onChange={(event) => onChange(event.target.value)}
          className="w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)]"
        >
          <option value="">{t('core.statement.choose')}</option>
          <Options options={own} />
          <option value={MANY}>{many}</option>
          <Options options={shared} />
          <option value={SKIP}>{t('core.statement.skip')}</option>
        </select>
        {value.startsWith(MANY) && (
          <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] px-3 py-2">
            <ul className="space-y-1">
              {pick?.parts.map((one) => (
                <li key={one.value} className="flex justify-between gap-3">
                  <bdi className="min-w-0 break-words">{one.text}</bdi>
                  <span className="whitespace-nowrap tabular-nums">{formatMoney(one.amount, currency)}</span>
                </li>
              ))}
            </ul>
            {pick?.why && <p className={`mt-1 ${MUTED}`}>{pick.why}</p>}
            <button type="button" onClick={() => onChange(MANY)} className={`${TEXT_BUTTON} ${MUTED}`}>
              {t('core.statement.many_change')}
            </button>
          </div>
        )}
        {error ? (
          <p className="text-xs text-[var(--status-danger)]">{error}</p>
        ) : also > 0 ? (
          <p role="status" className={`text-xs ${MUTED}`}>
            {t('core.statement.also', { count: also })}
          </p>
        ) : (
          value === (match.answer ?? '') && <Why match={match} />
        )}
      </div>
    </li>
  );
}

const Why = ({ match }: { match: Match }) =>
  match.why && <p className={`text-xs ${MUTED}`}>{moduleText(match.why.key, match.why.values)}</p>;

const Movement = ({ sent, currency }: Pick<LineProps, 'sent' | 'currency'>) => (
  <div className="flex min-w-0 flex-wrap items-baseline gap-x-4 gap-y-0.5">
    <span className={`w-32 shrink-0 whitespace-nowrap tabular-nums ${MUTED}`}>{formatDate(sent.day)}</span>
    <bdi className="min-w-0 flex-1 basis-40 break-words">{sent.text || t('core.statement.no_text')}</bdi>
    <span className="ms-auto whitespace-nowrap font-medium tabular-nums">{formatMoney(sent.amount, currency)}</span>
  </div>
);

interface FoldedProps {
  title: string;
  about?: string;
  open?: boolean;
  children: ReactNode;
}

const Folded = ({ title, about, open = false, children }: FoldedProps) => (
  <details className={CARD} open={open || undefined}>
    <summary className="cursor-pointer px-4 py-3 text-sm font-medium">{title}</summary>
    {about && <p className={`max-w-[70ch] px-4 pb-3 text-sm ${MUTED}`}>{about}</p>}
    <div className="border-t border-[var(--border-subtle)]">{children}</div>
  </details>
);

function Paged({ rows, children }: { rows: number[]; children: (at: number) => ReactNode }) {
  const [shown, setShown] = useState(PAGE);
  const more = rows.length - shown;

  return (
    <>
      <ul className="divide-y divide-[var(--border-subtle)]">{rows.slice(0, shown).map(children)}</ul>
      {more > 0 && (
        <div className="border-t border-[var(--border-subtle)] p-3 text-center">
          <Button variant="ghost" onClick={() => setShown(shown + PAGE)}>
            {t('core.board.show_more', { count: more })}
          </Button>
        </div>
      )}
    </>
  );
}
