import { useState, type FormEvent, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconCheck,
  IconEye,
  IconUndo,
  SelectField,
  TextAreaField,
  TextField,
  currentLocale,
  formatChoice,
  formatDate,
  formatDateTime,
  formatList,
  t,
} from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { ACTION } from '../comments/Entry';
import { stamp } from '../comments/talk';
import { useHold } from '../fresh';
import { MUTED } from '../look';
import { Wrong } from './dialogs';
import { FOCUS, PLAIN_LINK } from './Picture';
import type { ClientNote, Outward, Received, Review, Sent } from './review';
import { signed } from './SendDrawer';
import { Num } from './Stage';

const KEEP = { preserveScroll: true, preserveState: true };
const LINK_DAYS = 7;

/** What the client has of the last version, or what they answered about it. */
export const outNow = (review: Review): Sent | undefined => {
  const last = review.client?.sendings.at(-1);

  return last && !last.backAt && last.version === review.version && review.state.startsWith('client')
    ? last
    : undefined;
};

/** Whom the client side waits for, or what it decided. */
export function OutState({ review, short, children }: { review: Review; short: boolean; children?: ReactNode }) {
  const out = outNow(review);
  if (!out) return null;
  const missing = review.client!.missing.map(({ name }) => name);
  const approved = out.answers.filter(({ kind }) => kind === 'approve').map(({ name }) => name);
  if (out.state === 'client') {
    const names = out.needsAll ? formatList(missing) : formatChoice(missing);

    return (
      <div className="space-y-1">
        <p className="flex items-start gap-2">
          <IconEye className="mt-0.5 size-4 shrink-0" />
          <span>
            {out.due
              ? t('core.reviews.out_waiting_until', { names, date: formatDate(out.due) })
              : t('core.reviews.out_waiting', { names })}
          </span>
        </p>
        {approved.length > 0 && (
          <p className={`ps-6 ${MUTED}`}>
            {t('core.reviews.out_already', { names: formatList(approved), count: approved.length })}
          </p>
        )}
        {children}
      </div>
    );
  }
  const asked = out.answers.findLast(({ kind }) => kind === 'change');

  return (
    <div className="space-y-1">
      <p className="flex items-start gap-2">
        {asked ? <IconUndo className="mt-0.5 size-4 shrink-0" /> : <IconCheck className="mt-0.5 size-4 shrink-0" />}
        <span>
          {asked
            ? asked.reasons.length > 0
              ? t('core.reviews.is_changes', { name: asked.name, reasons: formatList(asked.reasons) })
              : t('core.reviews.is_changes_only', { name: asked.name })
            : t('core.reviews.out_approved', {
                names: formatList(approved),
                count: approved.length,
                version: out.version,
              })}
        </span>
      </p>
      {asked?.message && !short && <p className={`ps-6 break-words whitespace-pre-line ${MUTED}`}>{asked.message}</p>}
    </div>
  );
}

/** How the e-mail reached each one who has not answered, and one more reminder a day (EM-92). */
export function HeardBy({ address, client, timeZone }: { address: string; client: Outward; timeZone: string }) {
  const { errors } = usePage<{ errors: { form?: string } }>().props;
  const [busy, setBusy] = useState(false);
  const known = client.missing.filter(({ heard }) => heard);
  if (known.length === 0) return null;
  const post = (path: string) =>
    router.post(
      `${address}/client/${path}`,
      {},
      { ...KEEP, onStart: () => setBusy(true), onFinish: () => setBusy(false) },
    );

  return (
    <div className="space-y-2 ps-6">
      <ul className={`space-y-1 text-xs ${MUTED}`}>
        {known.map(({ id, name, link, heard, heardAt }) => (
          <li key={id} className="break-words">
            <bdi className="font-medium">{name}</bdi>
            {': '}
            {t(`core.reviews.heard_${heard!}`, {
              link: String(link),
              when: heardAt ? stamp(heardAt, timeZone, currentLocale()) : '',
            })}
            {client.registers && (heard === 'refused' || heard === 'failed') && (
              <>
                {'. '}
                <button type="button" disabled={busy} className={PLAIN_LINK} onClick={() => post(`mails/${id}`)}>
                  {t('core.reviews.heard_again')}
                </button>
              </>
            )}
          </li>
        ))}
      </ul>
      {client.reminded ? (
        <p className={`text-xs ${MUTED}`}>
          {t('core.reviews.reminded_at', { time: stamp(client.reminded, timeZone, currentLocale()) })}
        </p>
      ) : (
        client.reminds && (
          <Button disabled={busy} onClick={() => post('reminder')}>
            {t('core.reviews.remind')}
          </Button>
        )
      )}
      <Wrong text={errors.form ?? ''} />
    </div>
  );
}

interface ClientSideProps {
  address: string;
  client: Outward;
  agency: string;
  timeZone: string;
  active: string;
  onPick: (one: ClientNote) => void;
  where: (one: ClientNote) => string;
}

/** The answers of the client and the conversation with them, which is never that of the team. */
export function ClientSide({ address, client, agency, timeZone, active, onPick, where }: ClientSideProps) {
  const answers = client.sendings
    .flatMap((one) => one.answers.map((said) => ({ ...said, version: one.version })))
    .reverse();
  const last = client.sendings.at(-1);

  return (
    <>
      {answers.length > 0 ? (
        <ul className="divide-y divide-[var(--border-subtle)]">
          {answers.map((one, key) => (
            <Answer key={key} one={one} timeZone={timeZone} />
          ))}
        </ul>
      ) : (
        last && (
          <p className="p-4 text-sm">
            {last.backAt
              ? t('core.reviews.out_left')
              : t('core.reviews.out_no_answer', { when: formatDateTime(last.at, timeZone) })}
          </p>
        )
      )}
      {client.notes.length > 0 ? (
        <ul className="border-t border-[var(--border-subtle)]">
          {client.notes.map((one) => (
            <NoteLine
              key={one.id}
              one={one}
              address={`${address}/client/notes/${one.id}`}
              client={client}
              agency={agency}
              timeZone={timeZone}
              active={active === one.id}
              where={where(one)}
              onPick={() => onPick(one)}
            />
          ))}
        </ul>
      ) : (
        <p className={`border-t border-[var(--border-subtle)] px-4 py-5 text-sm ${MUTED}`}>
          {t('core.reviews.out_no_comments')}
        </p>
      )}
    </>
  );
}

function Answer({ one, timeZone }: { one: Received & { version: number }; timeZone: string }) {
  return (
    <li className="p-4 text-sm">
      <p className="font-medium break-words">{t(`core.reviews.someone_${one.kind}`, { name: one.name })}</p>
      <p className={`text-xs ${MUTED}`}>
        {[
          t('core.reviews.version', { version: one.version }),
          formatDateTime(one.at, timeZone),
          t(`core.reviews.via_${one.via}`, { name: one.by ?? '' }),
        ].join(' · ')}
      </p>
      {one.reasons.length > 0 && <p className="mt-1.5">{formatList(one.reasons)}</p>}
      {one.message && <p className="mt-1 break-words whitespace-pre-line">{one.message}</p>}
    </li>
  );
}

interface NoteLineProps {
  one: ClientNote;
  address: string;
  client: Outward;
  agency: string;
  timeZone: string;
  active: boolean;
  where: string;
  onPick: () => void;
}

function NoteLine({ one, address, client, agency, timeZone, active, where, onPick }: NoteLineProps) {
  const [text, setText] = useState<string>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useHold(text !== undefined);
  const said = (note: ClientNote) => (
    <p className="break-words">
      <bdi className="font-medium">{note.name || t('core.showing.team', { agency })}</bdi>{' '}
      <time dateTime={note.at} className={`text-xs tabular-nums ${MUTED}`}>
        {stamp(note.at, timeZone, currentLocale())}
      </time>
    </p>
  );
  const send = (event: FormEvent) => {
    event.preventDefault();
    if (!text?.trim()) return;
    setBusy(true);
    router.post(
      address,
      { text },
      {
        ...KEEP,
        onSuccess: () => setText(undefined),
        onError: (errors) => setError(Object.values(errors)[0] ?? ''),
        onFinish: () => setBusy(false),
      },
    );
  };

  return (
    <li
      aria-current={active || undefined}
      className={`flex items-start gap-2.5 border-b border-[var(--border-subtle)] px-4 py-3.5 text-sm last:border-0 ${active ? 'bg-[var(--surface-subtle)]' : ''}`}
    >
      <button
        type="button"
        aria-label={t('core.reviews.see_place', { number: one.number ?? 0 })}
        onClick={onPick}
        className={`rounded-full ${FOCUS}`}
      >
        <Num number={one.number} done={one.resolved} on={active} />
      </button>
      <div className="min-w-0 flex-1">
        {said(one)}
        <p className={`text-xs ${MUTED}`}>{where}</p>
        <p className="mt-1 break-words whitespace-pre-line">{one.text}</p>
        {one.replies?.map((reply) => (
          <div key={reply.id} className="mt-2.5 border-s-2 border-[var(--border-subtle)] ps-3">
            {said(reply)}
            <p className="mt-0.5 break-words whitespace-pre-line">{reply.text}</p>
          </div>
        ))}
        {text !== undefined ? (
          <form noValidate className="mt-2 space-y-2" onSubmit={send}>
            <p className={`text-xs ${MUTED}`}>{signed('out_reads', client, agency)}</p>
            <textarea
              autoFocus
              aria-label={t('core.reviews.out_reply')}
              rows={2}
              maxLength={client.max}
              value={text}
              onChange={(event) => {
                setText(event.target.value);
                setError('');
              }}
              className={`w-full rounded-md border border-[var(--border-strong)] bg-[var(--surface-base)] px-3 py-2 text-sm ${FOCUS}`}
            />
            <Wrong text={error} />
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={busy || !text.trim()}>
                {t('core.reviews.out_reply')}
              </Button>
              <Button variant="ghost" onClick={() => setText(undefined)}>
                {t('core.form.cancel')}
              </Button>
            </div>
          </form>
        ) : (
          <p className="mt-1.5 flex flex-wrap gap-x-4">
            {one.resolved && <span className={`py-1.5 text-xs ${MUTED}`}>{t('core.reviews.resolved')}</span>}
            {client.speaks && !one.resolved && (
              <button type="button" className={ACTION} onClick={() => setText('')}>
                {t('core.reviews.out_reply')}
              </button>
            )}
            {client.speaks && (
              <button
                type="button"
                className={ACTION}
                onClick={() => router.put(`${address}/resolved`, { resolved: !one.resolved }, KEEP)}
              >
                {t(one.resolved ? 'core.reviews.open_again' : 'core.reviews.resolve')}
              </button>
            )}
          </p>
        )}
      </div>
    </li>
  );
}

interface AskProps {
  address: string;
  onClose: () => void;
}

/** Writes down an answer that came by another way. The record says that it came from the team. */
export function RegisterDialog({ address, review, onClose }: AskProps & { review: Review }) {
  const { missing, max } = review.client!;
  const [contact, setContact] = useState(missing[0]?.id ?? '');
  const [kind, setKind] = useState('approve');
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  return (
    <Dialog title={t('core.reviews.register')} onClose={onClose}>
      <form
        noValidate
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!message.trim()) return setError(t('core.reviews.register_how'));
          setBusy(true);
          router.post(
            `${address}/client/answers`,
            { contact, kind, message, seen: review.version },
            {
              ...KEEP,
              onSuccess: onClose,
              onError: (errors) => setError(Object.values(errors)[0] ?? ''),
              onFinish: () => setBusy(false),
            },
          );
        }}
      >
        <p className={`text-sm ${MUTED}`}>{t('core.reviews.register_help')}</p>
        <SelectField
          label={t('core.reviews.register_who')}
          value={contact}
          onChange={(event) => setContact(event.target.value)}
        >
          {missing.map(({ id, name }) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={t('core.reviews.register_what')}
          value={kind}
          onChange={(event) => setKind(event.target.value)}
        >
          <option value="approve">{t('core.reviews.register_approve')}</option>
          <option value="change">{t('core.reviews.register_change')}</option>
        </SelectField>
        <TextAreaField
          label={t('core.reviews.register_told')}
          rows={3}
          maxLength={max}
          value={message}
          error={error}
          onChange={(event) => {
            setMessage(event.target.value);
            setError('');
          }}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
          <Button variant="primary" type="submit" disabled={busy}>
            {t('core.reviews.register_save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export function TakeBackDialog({ address, onClose }: AskProps) {
  const [error, setError] = useState('');

  return (
    <Dialog title={t('core.reviews.out_take_question')} onClose={onClose}>
      <p className="text-sm">{t('core.reviews.out_take_help')}</p>
      <Wrong text={error} />
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.records.go_back')}
        </Button>
        <Button
          variant="primary"
          onClick={() =>
            router.delete(`${address}/client`, {
              ...KEEP,
              onSuccess: onClose,
              onError: (errors) => setError(Object.values(errors)[0] ?? ''),
            })
          }
        >
          {t('core.reviews.out_take')}
        </Button>
      </div>
    </Dialog>
  );
}

/** A link that the browser did not put on the clipboard, for the person to copy. */
export function LinkDialog({ name, link, onClose }: { name: string; link: string; onClose: () => void }) {
  return (
    <Dialog title={t('core.reviews.out_link', { name })} onClose={onClose}>
      <TextField
        label={t('core.reviews.out_link', { name })}
        dir="ltr"
        readOnly
        value={link}
        hint={t('core.reviews.out_link_help', { name, days: LINK_DAYS })}
        onFocus={(event) => event.target.select()}
      />
      <div className="flex justify-end">
        <Button onClick={onClose}>{t('core.files.close')}</Button>
      </div>
    </Dialog>
  );
}

/** Asks the server for a link of a contact, which it says only once. */
export async function linkOf(address: string, contact: string): Promise<string> {
  const response = await fetch(`${address}/client/links`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ contact }),
    redirect: 'manual',
  });
  const said = response.ok ? ((await response.json()) as { link?: string }) : {};
  if (!said.link) throw new Error(`The link answered ${response.status}`);

  return said.link;
}

export const useAgency = () => usePage<SharedProps>().props.agency;
