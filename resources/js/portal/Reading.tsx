import { useEffect, useRef, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  CheckboxField,
  Drawer,
  IconDownload,
  Notice,
  TextAreaField,
  TextField,
  formatDate,
  formatDateTime,
  moduleText,
  t,
  type MessageKey,
} from '../../../web/ui-kit';
import type { GuestProps } from '../layouts/GuestLayout';
import { FormDrawer } from '../records/FormDrawer';
import { useHold } from '../records/fresh';
import { CARD, H2, LINK, MUTED } from '../records/look';
import type { Letter } from '../records/paper/paper';
import { Sheets } from '../records/paper/Sheets';
import { Messages } from '../records/showing/Messages';
import type { ClientTalk } from '../records/showing/types';

// A page says that it is still on the screen this often, while it is.
const BEAT = 15_000;

/** The text of a document: signings.GuestPaper. */
export type OutPaper = Letter & { title: string; code: string; version: number };

/** What the page of who signs has, by a link or in the portal: signings.Guest. */
export interface SignLink {
  state: 'sign' | 'turn' | 'paused' | 'asked' | 'refused' | 'signed' | 'old' | 'late' | 'done';
  /** It asks for a code before the document. */
  locked: boolean;
  hint?: string;
  until?: string;
  name?: string;
  job?: string;
  for?: string;
  /** The key of the name of a document that the person writes, if the text has theirs. */
  document?: string;
  code: boolean;
  phrase?: string;
  /** The agency sees when the page is open. */
  visits: boolean;
  /** When they signed. */
  on?: string;
  ip?: string;
  browser?: string;
  alone: boolean;
  all: boolean;
  copy: boolean;
  paper?: OutPaper;
  /** What they and the agency wrote. Missing for who does not take part, such as a witness. */
  talk?: ClientTalk;
}

export function CodeField({ value, error, hint, onChange }: CodeFieldProps) {
  return (
    <TextField
      label={t('core.guest.code')}
      name="code"
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={6}
      dir="ltr"
      required
      value={value}
      error={error}
      hint={hint}
      onChange={(event) => onChange(event.target.value.replace(/\D/g, ''))}
      className="text-center font-mono text-lg tracking-[.4em]"
    />
  );
}

interface CodeFieldProps {
  value: string;
  error?: string;
  hint?: string;
  onChange: (code: string) => void;
}

/** Says every few seconds that the document is on the screen, and how far down the person is. */
function useVisits(path: string, on: boolean) {
  const text = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!on) return;
    const tell = () => {
      const box = text.current?.getBoundingClientRect();
      if (document.hidden || !box?.height) return;
      const percent = Math.round((100 * (window.innerHeight - box.top)) / box.height);
      // Nobody reads worse because the server did not hear of it.
      fetch(`${path}/visits`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify({ percent: Math.min(100, Math.max(0, percent)) }),
      }).catch(() => undefined);
    };
    tell();
    const beat = setInterval(tell, BEAT);
    document.addEventListener('visibilitychange', tell);

    return () => {
      clearInterval(beat);
      document.removeEventListener('visibilitychange', tell);
    };
  }, [path, on]);

  return text;
}

const TOLD: Partial<Record<SignLink['state'], [MessageKey, MessageKey]>> = {
  turn: ['core.sign.turn', 'core.sign.turn_help'],
  paused: ['core.sign.paused', 'core.sign.paused_help'],
  asked: ['core.sign.told', 'core.sign.asked_help'],
  refused: ['core.sign.told', 'core.sign.refused_help'],
};

interface ReadingProps {
  /** Its own address: that of the links, or one of the portal. */
  path: string;
  link: SignLink;
  paper: OutPaper;
  minutes: number;
  max: number;
  /** The person is signed in to the portal, where the document stays. */
  portal?: boolean;
  /** Somebody of the agency only looks. */
  looking?: boolean;
}

/** A document for who signs it: its text, and the three things that they may do. */
export function Reading({ path, link, paper, minutes, max, portal, looking }: ReadingProps) {
  const { user } = usePage<GuestProps>().props;
  const [open, setOpen] = useState<'sign' | 'talk' | 'refuse'>();
  const may = link.state === 'sign';
  const text = useVisits(path, link.visits && !looking && ['sign', 'turn', 'paused'].includes(link.state));
  const top = useRef<HTMLDivElement>(null);
  const close = () => setOpen(undefined);
  const done = () => {
    close();
    top.current?.scrollIntoView({ block: 'start' });
  };
  const told = TOLD[link.state];
  const talks = !!link.talk;

  return (
    <>
      <div ref={top} className="space-y-4">
        {link.state === 'signed' && (
          <Told title={t('core.sign.done')}>
            {link.on && t('core.sign.done_on', { at: formatDateTime(link.on, user.timeZone) })}{' '}
            {t(link.all ? 'core.sign.done_all' : 'core.sign.done_waits')}
            {portal && ` ${t('core.sign.stays_portal')}`}
            {link.ip && (
              <span className={`mt-1 block text-xs ${MUTED}`}>
                {t('core.sign.done_kept', { name: link.name ?? '', ip: link.ip, browser: link.browser ?? '' })}
              </span>
            )}
          </Told>
        )}
        {told && (
          <Told title={t(told[0])}>{t(portal && link.state === 'refused' ? 'core.sign.refused_portal' : told[1])}</Told>
        )}
        <a href={`${path}/file`} download className={`inline-flex min-h-11 items-center gap-2 ${LINK}`}>
          <IconDownload className="size-4" />
          {t(link.copy ? 'core.sign.copy_download' : 'core.sign.download')}
        </a>
        {link.visits && may && (
          <details className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
            <summary className="min-h-8 cursor-pointer rounded focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]">
              {t('core.sign.seen')}
            </summary>
            <p className="mt-1">{t('core.sign.seen_help')}</p>
          </details>
        )}
      </div>
      <div ref={text}>
        <Paper paper={paper} />
      </div>
      {!looking && (may || talks) && (
        <div className="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-canvas)] px-4 py-3 sm:mx-0 sm:px-0">
          {may && (
            <Button variant="primary" className="min-h-11" onClick={() => setOpen('sign')}>
              {t('core.sign.sign')}
            </Button>
          )}
          {link.state === 'asked' && (
            <p className={`basis-full text-sm sm:basis-auto ${MUTED}`}>{t('core.sign.talk_waits')}</p>
          )}
          {talks && (
            <Button className="min-h-11" onClick={() => setOpen('talk')}>
              {t('core.sign.talk')}
            </Button>
          )}
          {may && (
            <Button variant="ghost" className="min-h-11" onClick={() => setOpen('refuse')}>
              {t('core.sign.refuse')}
            </Button>
          )}
        </div>
      )}
      {open === 'sign' && <SignForm path={path} link={link} minutes={minutes} onClose={close} onDone={done} />}
      {open === 'talk' && link.talk && (
        <TalkForm path={path} talk={link.talk} asks={may} max={max} onClose={close} onDone={done} />
      )}
      {open === 'refuse' && <RefuseForm path={path} talks={talks} max={max} onClose={close} onDone={done} />}
    </>
  );
}

export const Paper = ({ paper }: { paper: OutPaper }) => (
  <Sheets letter={paper} code={`${paper.code}, ${t('core.signing.version', { number: paper.version })}`} />
);

function Told({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section role="status" className={`${CARD} space-y-1 p-5 text-sm`}>
      <h2 className={H2}>{title}</h2>
      <p>{children}</p>
    </section>
  );
}

interface FormProps {
  path: string;
  onClose: () => void;
  onDone: () => void;
}

function useSay(path: string, onDone: () => void) {
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  return {
    errors,
    busy,
    setErrors,
    say: (word: string, body: Record<string, string | boolean>) => {
      setBusy(true);
      router.post(`${path}/${word}`, body, {
        preserveScroll: true,
        preserveState: true,
        onSuccess: () => {
          setErrors({});
          onDone();
        },
        onError: setErrors,
        onFinish: () => setBusy(false),
      });
    },
  };
}

function SignForm({ path, link, minutes, onClose, onDone }: FormProps & { link: SignLink; minutes: number }) {
  const [name, setName] = useState('');
  const [number, setNumber] = useState('');
  const [agrees, setAgrees] = useState(false);
  const [code, setCode] = useState('');
  const [sent, setSent] = useState(false);
  const { errors, busy, setErrors, say } = useSay(path, onDone);
  const document = link.document ? moduleText(link.document) : '';
  const ask = () =>
    router.post(
      `${path}/code`,
      {},
      {
        preserveScroll: true,
        preserveState: true,
        onSuccess: () => {
          setSent(true);
          setCode('');
          setErrors({});
        },
        onError: (wrong) => setErrors({ code: Object.values(wrong)[0] ?? '' }),
      },
    );
  const above = errors.signing || errors.form;

  return (
    <FormDrawer
      title={t('core.sign.sign_title')}
      submitLabel={t('core.sign.sign')}
      processing={busy}
      blocked={link.code && code.length < 6}
      dirty={false}
      onSubmit={() => say('signatures', { name, document: number, agrees, code })}
      onClose={onClose}
    >
      {above && <Notice tone="danger">{above}</Notice>}
      <p className="text-sm break-words">
        {link.for
          ? t(link.job ? 'core.sign.for_as' : 'core.sign.for', { company: link.for, job: link.job ?? '' })
          : t('core.sign.for_self')}
      </p>
      <TextField
        label={t('core.sign.name')}
        hint={t('core.sign.name_help', { name: link.name ?? '' })}
        autoComplete="name"
        maxLength={160}
        value={name}
        error={errors.name}
        onChange={(event) => setName(event.target.value)}
      />
      {document && (
        <TextField
          label={document}
          hint={t('core.sign.document_help')}
          autoComplete="off"
          maxLength={40}
          value={number}
          error={errors.document}
          onChange={(event) => setNumber(event.target.value)}
        />
      )}
      <div className="space-y-1.5">
        <label className="flex items-start gap-3 text-start text-sm">
          <input
            type="checkbox"
            checked={agrees}
            aria-invalid={errors.agrees ? true : undefined}
            onChange={(event) => setAgrees(event.target.checked)}
            className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
          />
          <span className="min-w-0 break-words">{link.phrase}</span>
        </label>
        {errors.agrees && (
          <p role="alert" className="text-xs text-[var(--status-danger)]">
            {errors.agrees}
          </p>
        )}
      </div>
      {link.code &&
        (sent ? (
          <div className="space-y-1">
            <CodeField
              value={code}
              error={errors.code}
              hint={t('core.guest.code_help', { email: link.hint ?? '', minutes })}
              onChange={setCode}
            />
            <Button variant="ghost" className="-ms-3" onClick={ask}>
              {t('core.guest.send_again')}
            </Button>
          </div>
        ) : (
          <div className="space-y-2">
            <p className="text-sm break-words">{t('core.sign.code_needed', { email: link.hint ?? '' })}</p>
            {errors.code && (
              <p role="alert" className="text-xs text-[var(--status-danger)]">
                {errors.code}
              </p>
            )}
            <Button className="min-h-11" onClick={ask}>
              {t('core.guest.send_code')}
            </Button>
          </div>
        ))}
      <p className={`text-xs ${MUTED}`}>{t('core.sign.kept')}</p>
      <p className={`text-xs ${MUTED}`}>{t(link.talk ? 'core.sign.something_wrong' : 'core.sign.wrong_witness')}</p>
    </FormDrawer>
  );
}

type TalkFormProps = FormProps & { talk: ClientTalk; asks: boolean; max: number };

/** The conversation with the agency. Only who could sign now may say that they need a change first. */
function TalkForm({ path, talk, asks, max, onClose, onDone }: TalkFormProps) {
  const { agency, user } = usePage<GuestProps>().props;
  const [text, setText] = useState('');
  const [change, setChange] = useState(false);
  const { errors, busy, say } = useSay(path, () => {
    setText('');
    if (change) onDone();
  });
  const above = errors.signing || errors.form;
  useHold(text !== '');

  return (
    <Drawer
      title={t('core.sign.talk')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={() => say(change ? 'asks' : 'talks', { why: text })}>
            {t('core.portal.send')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        {above && <Notice tone="danger">{above}</Notice>}
        <Messages
          talk={talk}
          agency={agency}
          timeZone={user.timeZone}
          empty={t('core.sign.talk_none')}
          onEarlier={() => router.reload({ data: { messages: talk.messages.length + 100 } })}
        />
        <TextAreaField
          label={t('core.portal.your_message')}
          rows={4}
          maxLength={max}
          value={text}
          error={errors.why}
          onChange={(event) => setText(event.target.value)}
        />
        {asks && (
          <CheckboxField
            label={t('core.sign.talk_change')}
            hint={t('core.sign.talk_change_help')}
            checked={change}
            onChange={(event) => setChange(event.target.checked)}
          />
        )}
        <p className={`text-xs ${MUTED}`}>{t('core.sign.talk_kept')}</p>
      </div>
    </Drawer>
  );
}

function RefuseForm({ path, talks, max, onClose, onDone }: FormProps & { talks: boolean; max: number }) {
  const [why, setWhy] = useState('');
  const { errors, busy, say } = useSay(path, onDone);
  const above = errors.signing || errors.form;

  return (
    <Drawer
      title={t('core.sign.refuse_title')}
      onClose={onClose}
      footer={
        <>
          <Button variant="danger" disabled={busy} onClick={() => say('refusals', { why })}>
            {t('core.sign.refuse_run')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5 text-sm">
        {above && <Notice tone="danger">{above}</Notice>}
        <p>{t('core.sign.refuse_help')}</p>
        {talks && <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2">{t('core.sign.refuse_talk')}</p>}
        <TextAreaField
          label={t('core.sign.refuse_why')}
          rows={4}
          maxLength={max}
          value={why}
          error={errors.why}
          onChange={(event) => setWhy(event.target.value)}
        />
      </div>
    </Drawer>
  );
}

/** What the page says below its title, while the person may sign. */
export const readFirst = (link: SignLink, portal?: boolean) =>
  link.state === 'sign'
    ? t(portal ? 'core.sign.read_then_sign_here' : 'core.sign.read_then_sign', {
        name: (link.name ?? '').split(' ')[0],
        date: link.until ? formatDate(link.until) : '',
      })
    : undefined;
