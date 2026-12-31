import { useEffect, useRef, useState, type ReactNode } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  Drawer,
  GuestViewShell,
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
import { CheckingLink, EntryLayout, useLinkToken } from '../layouts/EntryLayout';
import type { GuestProps } from '../layouts/GuestLayout';
import { FormDrawer } from '../records/FormDrawer';
import { CARD, H2, LINK, MUTED } from '../records/look';
import type { Letter } from '../records/paper/paper';
import { Sheets } from '../records/paper/Sheets';

const PATH = '/g/sign';
// A page says that it is still on the screen this often, while it is.
const BEAT = 15_000;

/** What a link opens: signings.Guest. */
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
  paper?: Letter & { title: string; code: string; version: number };
}

interface GuestSignProps {
  step: '' | 'again' | 'dead';
  link?: SignLink;
  minutes: number;
  max: number;
}

/** The page of who signs a document by a link of their own (EM-111). */
export default function GuestSign({ step, link, minutes, max }: GuestSignProps) {
  const opening = useLinkToken(PATH);

  if (opening) {
    return (
      <EntryLayout title={t('core.sign.page')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!link || step) {
    return (
      <EntryLayout title={t(step === 'again' ? 'core.guest.again_title' : 'core.guest.dead_title')}>
        <p className="text-sm">{t(step === 'again' ? 'core.sign.again_help' : 'core.sign.dead_help')}</p>
      </EntryLayout>
    );
  }
  if (link.state === 'old' || link.state === 'late' || link.state === 'done') {
    return (
      <EntryLayout title={t(`core.sign.gone_${link.state}`)}>
        <p className="text-sm">
          {t(`core.sign.gone_${link.state}_help`, { date: link.until ? formatDate(link.until) : '' })}
        </p>
      </EntryLayout>
    );
  }
  if (link.locked || !link.paper) return <Unlock hint={link.hint ?? ''} minutes={minutes} />;

  return <Reading link={link} paper={link.paper} minutes={minutes} max={max} />;
}

/** Asks for a code before the document, for an agency that chose so. */
function Unlock({ hint, minutes }: { hint: string; minutes: number }) {
  const [code, setCode] = useState('');
  const [sent, setSent] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const post = (path: string, body: Record<string, string>, done?: () => void) => {
    setBusy(true);
    router.post(`${PATH}/${path}`, body, {
      preserveState: true,
      onSuccess: () => {
        setError('');
        done?.();
      },
      onError: (errors) => setError(Object.values(errors)[0] ?? ''),
      onFinish: () => setBusy(false),
    });
  };
  const ask = () =>
    post('code', {}, () => {
      setSent(true);
      setCode('');
    });

  if (!sent) {
    return (
      <EntryLayout title={t('core.sign.locked')}>
        <p className="text-sm break-words">{t('core.sign.locked_help', { email: hint })}</p>
        {error && <Notice tone="danger">{error}</Notice>}
        <Button variant="primary" className="min-h-11 w-full" disabled={busy} onClick={ask}>
          {t('core.guest.send_code')}
        </Button>
      </EntryLayout>
    );
  }

  return (
    <EntryLayout title={t('core.guest.code_title')}>
      <form
        noValidate
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          post('prove', { code });
        }}
      >
        <p className="text-sm break-words">{t('core.guest.code_help', { email: hint, minutes })}</p>
        <CodeField value={code} error={error} onChange={setCode} />
        <Button type="submit" variant="primary" className="min-h-11 w-full" disabled={busy || code.length < 6}>
          {t('core.guest.continue')}
        </Button>
      </form>
      <Button variant="ghost" className="-ms-3" disabled={busy} onClick={ask}>
        {t('core.guest.send_again')}
      </Button>
    </EntryLayout>
  );
}

function CodeField({ value, error, hint, onChange }: CodeFieldProps) {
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
function useVisits(on: boolean) {
  const text = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!on) return;
    const tell = () => {
      const box = text.current?.getBoundingClientRect();
      if (document.hidden || !box?.height) return;
      const percent = Math.round((100 * (window.innerHeight - box.top)) / box.height);
      // Nobody reads worse because the server did not hear of it.
      fetch(`${PATH}/visits`, {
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
  }, [on]);

  return text;
}

const TOLD: Partial<Record<SignLink['state'], [MessageKey, MessageKey]>> = {
  turn: ['core.sign.turn', 'core.sign.turn_help'],
  paused: ['core.sign.paused', 'core.sign.paused_help'],
  asked: ['core.sign.told', 'core.sign.asked_help'],
  refused: ['core.sign.told', 'core.sign.refused_help'],
};

type ReadingProps = Pick<GuestSignProps, 'minutes' | 'max'> & {
  link: SignLink;
  paper: NonNullable<SignLink['paper']>;
};

function Reading({ link, paper, minutes, max }: ReadingProps) {
  const { agency, user } = usePage<GuestProps>().props;
  const [open, setOpen] = useState<'sign' | 'say'>();
  const may = link.state === 'sign';
  const text = useVisits(link.visits && ['sign', 'turn', 'paused'].includes(link.state));
  const top = useRef<HTMLDivElement>(null);
  const close = () => setOpen(undefined);
  const done = () => {
    close();
    top.current?.scrollIntoView({ block: 'start' });
  };
  const told = TOLD[link.state];
  const download = (
    <a href={`${PATH}/file`} download className={`inline-flex min-h-11 items-center gap-2 ${LINK}`}>
      <IconDownload className="size-4" />
      {t(link.copy ? 'core.sign.copy_download' : 'core.sign.download')}
    </a>
  );

  return (
    <GuestViewShell
      agencyName={agency.name}
      agencyLogo={agency.logo}
      scopeLabel={link.name ?? ''}
      expiresLabel={link.until ? t('core.guest.until', { date: formatDate(link.until) }) : ''}
      pageTitle={paper.title}
      pageSubtitle={
        may
          ? t('core.sign.read_then_sign', {
              name: (link.name ?? '').split(' ')[0],
              date: link.until ? formatDate(link.until) : '',
            })
          : undefined
      }
    >
      <div ref={top} className="space-y-4">
        {link.state === 'signed' && (
          <Told title={t('core.sign.done')}>
            {link.on && t('core.sign.done_on', { at: formatDateTime(link.on, user.timeZone) })}{' '}
            {t(link.all ? 'core.sign.done_all' : 'core.sign.done_waits')}
            {link.ip && (
              <span className={`mt-1 block text-xs ${MUTED}`}>
                {t('core.sign.done_kept', { name: link.name ?? '', ip: link.ip, browser: link.browser ?? '' })}
              </span>
            )}
          </Told>
        )}
        {told && <Told title={t(told[0])}>{t(told[1])}</Told>}
        {download}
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
        <Sheets letter={paper} code={`${paper.code}, ${t('core.signing.version', { number: paper.version })}`} />
      </div>
      {may && (
        <div className="sticky bottom-0 z-10 -mx-4 flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] bg-[var(--surface-canvas)] px-4 py-3 sm:mx-0 sm:px-0">
          <Button variant="primary" className="min-h-11" onClick={() => setOpen('sign')}>
            {t('core.sign.sign')}
          </Button>
          <Button variant="ghost" className="min-h-11" onClick={() => setOpen('say')}>
            {t('core.sign.ask_or_refuse')}
          </Button>
        </div>
      )}
      {open === 'sign' && <SignForm link={link} minutes={minutes} onClose={close} onDone={done} />}
      {open === 'say' && <SayForm max={max} onClose={close} onDone={done} />}
    </GuestViewShell>
  );
}

function Told({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section role="status" className={`${CARD} space-y-1 p-5 text-sm`}>
      <h2 className={H2}>{title}</h2>
      <p>{children}</p>
    </section>
  );
}

interface FormProps {
  onClose: () => void;
  onDone: () => void;
}

function useSay(word: string, onDone: () => void) {
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  return {
    errors,
    busy,
    setErrors,
    say: (body: Record<string, string | boolean>) => {
      setBusy(true);
      router.post(`${PATH}/${word}`, body, {
        preserveScroll: true,
        preserveState: true,
        onSuccess: onDone,
        onError: setErrors,
        onFinish: () => setBusy(false),
      });
    },
  };
}

function SignForm({ link, minutes, onClose, onDone }: FormProps & { link: SignLink; minutes: number }) {
  const [name, setName] = useState('');
  const [number, setNumber] = useState('');
  const [agrees, setAgrees] = useState(false);
  const [code, setCode] = useState('');
  const [sent, setSent] = useState(false);
  const { errors, busy, setErrors, say } = useSay('signatures', onDone);
  const document = link.document ? moduleText(link.document) : '';
  const ask = () =>
    router.post(
      `${PATH}/code`,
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
      onSubmit={() => say({ name, document: number, agrees, code })}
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
      <p className={`text-xs ${MUTED}`}>{t('core.sign.something_wrong')}</p>
    </FormDrawer>
  );
}

function SayForm({ max, onClose, onDone }: FormProps & { max: number }) {
  const [kind, setKind] = useState<'asks' | 'refusals'>('asks');
  const [why, setWhy] = useState('');
  const { errors, busy, say } = useSay(kind, onDone);

  return (
    <Drawer
      title={t('core.sign.ask_or_refuse')}
      onClose={onClose}
      footer={
        <>
          <Button variant="primary" disabled={busy} onClick={() => say({ why })}>
            {t('core.sign.send_run')}
          </Button>
          <Button variant="ghost" onClick={onClose}>
            {t('core.form.cancel')}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        {(errors.signing || errors.form) && <Notice tone="danger">{errors.signing || errors.form}</Notice>}
        <fieldset className="space-y-3">
          <legend className="mb-2 text-sm font-medium">{t('core.sign.what')}</legend>
          {(['asks', 'refusals'] as const).map((one) => (
            <label key={one} className="flex items-start gap-3 text-start text-sm">
              <input
                type="radio"
                name="kind"
                checked={kind === one}
                onChange={() => setKind(one)}
                className="mt-0.5 size-4 shrink-0 accent-[var(--accent-solid)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
              />
              <span>
                {t(`core.sign.what_${one}`)}
                <span className={`block text-xs ${MUTED}`}>{t(`core.sign.what_${one}_help`)}</span>
              </span>
            </label>
          ))}
        </fieldset>
        <TextAreaField
          label={t('core.sign.tell_why')}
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
