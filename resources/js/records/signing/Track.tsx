import { useState, type ReactNode } from 'react';
import { Link, router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  IconAlert,
  IconCheck,
  TextField,
  formatDate,
  formatDateTime,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { CARD, H2, MUTED, PRIMARY_LINK } from '../look';
import { inTurn } from '../queue';
import { linkOf } from './links';
import { ProofFacts } from './ProofFacts';
import { TO_SIGN, roleOf, whereAndWhen, type Links, type Mail, type Person, type SigningPage } from './signing';

interface TrackCardProps {
  home: string;
  page: SigningPage;
  links: Links;
  person: Person;
  at: number;
  onMove: () => void;
  onRegister: () => void;
  onVoid?: () => void;
}

const MAILS: Record<
  Mail['kind'],
  Record<Mail['state'], `core.sign.mail_${Mail['kind']}_${'waiting' | 'sent' | 'failed'}`>
> = {
  invite: states('invite'),
  reminder: states('reminder'),
  answer: states('answer'),
  copy: states('copy'),
};

function states<K extends Mail['kind']>(kind: K) {
  return {
    waiting: `core.sign.mail_${kind}_waiting`,
    sent: `core.sign.mail_${kind}_sent`,
    failed: `core.sign.mail_${kind}_failed`,
    refused: `core.sign.mail_${kind}_failed`,
  } as const;
}

/** Somebody who signs, with what they did since the agency sent the document. */
export function TrackCard({ home, page, links, person, at, onMove, onRegister, onVoid }: TrackCardProps) {
  const { user } = usePage<SharedProps>().props;
  const [said, setSaid] = useState<{ text: string; bad?: boolean }>();
  const [shown, setShown] = useState('');
  const [busy, setBusy] = useState(false);
  const { track } = person;
  const when = (instant?: string) => (instant ? formatDateTime(instant, user.timeZone) : '');
  const may = (step: SigningPage['steps'][number]) => page.steps.includes(step);
  const open = links.open && !links.ask && !person.on;
  const waits = page.state === 'waiting' && !person.on;
  const mails = track?.mails ?? [];

  const remind = () => {
    setBusy(true);
    inTurn((done) =>
      router.post(
        `${home}/reminders`,
        { seen: page.seen, people: [at] },
        {
          preserveScroll: true,
          preserveState: true,
          onSuccess: () => setSaid(undefined),
          onError: (errors) => setSaid({ text: Object.values(errors)[0] ?? '', bad: true }),
          onFinish: () => {
            setBusy(false);
            done();
          },
        },
      ),
    );
  };
  const copy = async () => {
    setBusy(true);
    try {
      const link = await linkOf(home, at);
      try {
        await navigator.clipboard.writeText(link);
        setSaid({ text: t('core.sign.copied') });
      } catch {
        setShown(link); // The browser does not let the page write there.
      }
    } catch {
      setSaid({ text: t('core.sign.copy_failed'), bad: true });
    }
    setBusy(false);
  };

  return (
    <section className={`${CARD} space-y-3 p-5 text-sm`}>
      <div className="min-w-0 break-words">
        <h3 className={H2}>
          <bdi>{person.name}</bdi>
        </h3>
        <p className={`text-xs ${MUTED}`}>{roleOf(person)}</p>
        {track && (
          <p className={`mt-0.5 text-xs ${MUTED}`}>
            <bdi dir="ltr">{track.email}</bdi>
          </p>
        )}
        {person.voided?.map((one) => (
          <p key={one.at} className={`mt-1 text-xs ${MUTED}`}>
            <del>{whereAndWhen(one)}</del> {t('core.signing.voided', { why: one.why ?? '' })}
          </p>
        ))}
      </div>
      <ul className="space-y-2.5">
        {mails.map((mail, index) => (
          <Fact
            key={`${mail.kind}-${index}`}
            sign={mail.state === 'sent' ? 'done' : mail.state === 'waiting' ? 'none' : 'warning'}
            title={t(MAILS[mail.kind][mail.state])}
            when={when(mail.at)}
          >
            {mail.state === 'refused' || mail.state === 'failed'
              ? t('core.sign.mail_failed_help')
              : mail.seen && t('core.sign.mail_seen', { at: when(mail.seen) })}
          </Fact>
        ))}
        {!!track?.count && (
          <Fact sign="done" title={t('core.sign.opened')} when={when(track.first)}>
            {t('core.sign.opened_times', { count: track.count, minutes: Math.round(track.seconds / 60) })}
          </Fact>
        )}
        {track?.now && !person.on && (
          <Fact sign="done" title={t('core.sign.open_now')}>
            {t('core.sign.open_at', { percent: track.percent })}
          </Fact>
        )}
        {track?.quiet && (
          <Fact sign="warning" title={t('core.sign.not_opened')}>
            {t('core.sign.not_opened_help')}
          </Fact>
        )}
        {person.on ? (
          <Fact
            sign="done"
            title={
              person.proof
                ? t(person.proof.secondFactor ? 'core.sign.signed_here' : 'core.sign.signed_link')
                : t('core.signing.signed_on', { date: formatDate(person.on) })
            }
            when={person.proof && when(person.proof.at)}
          >
            {person.proof ? (
              !person.proof.secondFactor && t(person.proof.code ? 'core.sign.with_code' : 'core.sign.without_code')
            ) : (
              <>
                {person.place && `${moduleText(person.place)}. `}
                {t('core.sign.by_team')} {onVoid && <TextButton onClick={onVoid}>{t('core.signing.void')}</TextButton>}
              </>
            )}
          </Fact>
        ) : (
          <Fact
            sign={person.refused ? 'warning' : 'none'}
            title={t(
              person.refused
                ? 'core.signing.refused_person'
                : links.open && !links.ask && !person.turn && (track || person.here)
                  ? 'core.sign.waits_turn'
                  : person.mine
                    ? 'core.sign.your_turn'
                    : track || person.here
                      ? 'core.sign.not_yet_signed'
                      : 'core.sign.signs_outside',
            )}
          >
            {waits && track && links.code && t('core.sign.code_later')}
          </Fact>
        )}
      </ul>
      {person.proof && (
        <div className="border-t border-[var(--border-subtle)] pt-3">
          <ProofFacts
            person={person}
            proof={person.proof}
            version={page.now!.number}
            document={page.document ? moduleText(page.document) : ''}
          />
        </div>
      )}
      {(open || (waits && !track && !person.here)) && (
        <div className="flex flex-wrap gap-2">
          {person.mine && (
            <Link href={TO_SIGN} className={PRIMARY_LINK}>
              {t('core.sign.read_and_sign')}
            </Link>
          )}
          {track && person.turn && may('remind') && (
            <Button disabled={busy} onClick={remind}>
              {t('core.sign.remind')}
            </Button>
          )}
          {track && may('send') && (
            <Button variant="ghost" disabled={busy} onClick={() => void copy()}>
              {t('core.sign.copy')}
            </Button>
          )}
          {track && may('move') && (
            <Button variant="ghost" onClick={onMove}>
              {t('core.sign.move')}
            </Button>
          )}
          {!track && !person.here && may('sign') && <Button onClick={onRegister}>{t('core.signing.register')}</Button>}
        </div>
      )}
      {said && (
        <p role="status" className={`text-xs ${said.bad ? 'text-[var(--status-danger)]' : ''}`}>
          {said.text}
        </p>
      )}
      {shown && (
        <Dialog title={t('core.sign.copy')} onClose={() => setShown('')}>
          <TextField
            label={t('core.sign.link_of', { name: person.name })}
            dir="ltr"
            readOnly
            value={shown}
            hint={t('core.sign.link_help')}
            onFocus={(event) => event.target.select()}
          />
          <div className="flex justify-end">
            <Button onClick={() => setShown('')}>{t('core.files.close')}</Button>
          </div>
        </Dialog>
      )}
    </section>
  );
}

const TextButton = ({ onClick, children }: { onClick: () => void; children: ReactNode }) => (
  <button
    type="button"
    onClick={onClick}
    className="min-h-6 rounded text-[var(--text-primary)] underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-[var(--accent-solid)]"
  >
    {children}
  </button>
);

interface FactProps {
  sign: 'done' | 'none' | 'warning';
  title: string;
  when?: string;
  children?: ReactNode;
}

function Fact({ sign, title, when, children }: FactProps) {
  return (
    <li className="flex items-start gap-2.5">
      <span aria-hidden className="mt-0.5 flex size-4 shrink-0 items-center justify-center">
        {sign === 'done' ? (
          <IconCheck className="size-4 text-[var(--status-positive)]" />
        ) : sign === 'warning' ? (
          <IconAlert className="size-4 text-[var(--status-warning)]" />
        ) : (
          <span className="size-2.5 rounded-full border border-[var(--border-strong)]" />
        )}
      </span>
      <div className="min-w-0 flex-1 break-words">
        <p>
          {title}
          {when && <span className={`text-xs tabular-nums ${MUTED}`}> {when}</span>}
        </p>
        {children && <div className={`text-xs ${MUTED}`}>{children}</div>}
      </div>
    </li>
  );
}
