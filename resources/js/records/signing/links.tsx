import { useState } from 'react';
import {
  Button,
  CheckboxField,
  Notice,
  SelectField,
  TextAreaField,
  TextField,
  formatDate,
  t,
} from '../../../../web/ui-kit';
import { FormDrawer } from '../FormDrawer';
import { CARD, MUTED } from '../look';
import { WhyDrawer, useSend, wrong, type DrawerProps } from './drawers';
import { roleOf, type Order, type Person, type Send, type Version } from './signing';

/** The clients and the witnesses before the agency, as they usually sign. */
const usual = (people: Person[]) =>
  people
    .map((person, at) => ({ person, at }))
    .sort((a, b) => Number(a.person.side === 'agency') - Number(b.person.side === 'agency') || a.at - b.at);

const BY_LINK = 'link';

/** Sends a version for people to sign it: who receives a link, until when, and with which message. */
export function SendDrawer({ home, page, now, send: first, onClose }: DrawerProps & { now: Version; send: Send }) {
  const [emails, setEmails] = useState(first.emails);
  const [ways, setWays] = useState(() => now.people.map(() => BY_LINK));
  const [order, setOrder] = useState<Order>(page.links?.order ?? 'last');
  const [until, setUntil] = useState(first.until);
  const [message, setMessage] = useState('');
  const [code, setCode] = useState(page.links?.code ?? first.code);
  const [reading, setReading] = useState(false);
  const { errors, busy, send } = useSend(home, onClose);
  const people = usual(now.people);
  const several = people.length > 1;
  const by = people.filter(({ person, at }) => !person.on && person.side !== 'agency' && ways[at] === BY_LINK);
  const used = by.map(({ at }) => emails[at].trim().toLowerCase()).filter(Boolean);
  const swap = (list: string[], at: number, value: string) => list.map((one, other) => (other === at ? value : one));
  const dirty =
    message !== '' || until !== first.until || emails.some((one, at) => one !== first.emails[at]) || ways.includes('');

  return (
    <FormDrawer
      title={t('core.sign.send')}
      submitLabel={t('core.sign.send_run')}
      processing={busy}
      dirty={dirty}
      onSubmit={() =>
        send('/sendings', {
          seen: page.seen,
          sending: {
            to: by.map(({ at }) => ({ person: at, email: emails[at].trim() })),
            order: several ? order : 'all',
            code,
            until,
            message,
          },
        })
      }
      onClose={onClose}
    >
      {wrong(errors)}
      {errors.to && <Notice tone="danger">{errors.to}</Notice>}
      <p className="text-sm">{t(several ? 'core.sign.send_each' : 'core.sign.send_one')}</p>
      <ul className="divide-y divide-[var(--border-subtle)] border-y border-[var(--border-subtle)]">
        {people.map(({ person, at }) => (
          <li key={at} className="space-y-3 py-4">
            <div className="min-w-0 text-sm break-words">
              <bdi className="block font-medium">{person.name}</bdi>
              <span className={`block text-xs ${MUTED}`}>{roleOf(person)}</span>
            </div>
            {person.on ? (
              <p className={`text-sm ${MUTED}`}>{t('core.sign.send_signed', { date: formatDate(person.on) })}</p>
            ) : person.side === 'agency' ? (
              <p className={`text-sm ${MUTED}`}>
                {t(first.here[at] ? 'core.sign.send_here' : 'core.sign.send_no_account')}
              </p>
            ) : (
              <div className="grid items-start gap-4 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
                <TextField
                  label={t('core.clients.email')}
                  aria-label={`${t('core.clients.email')}: ${person.name}`}
                  type="email"
                  dir="ltr"
                  autoComplete="off"
                  maxLength={254}
                  disabled={!ways[at]}
                  value={emails[at]}
                  error={errors[`email.${at}`]}
                  onChange={(event) => setEmails(swap(emails, at, event.target.value))}
                />
                <SelectField
                  label={t('core.sign.way')}
                  aria-label={`${t('core.sign.way')}: ${person.name}`}
                  value={ways[at]}
                  onChange={(event) => setWays(swap(ways, at, event.target.value))}
                >
                  <option value={BY_LINK}>{t('core.sign.way_link')}</option>
                  <option value="">{t('core.sign.way_outside')}</option>
                </SelectField>
              </div>
            )}
          </li>
        ))}
      </ul>
      {new Set(used).size < used.length && <Notice tone="warning">{t('core.sign.same_people')}</Notice>}
      {several && people.some(({ person }) => person.side === 'agency') && (
        <SelectField
          label={t('core.sign.order')}
          value={order}
          error={errors.order}
          onChange={(event) => setOrder(event.target.value as Order)}
        >
          {(['last', 'all', 'first'] as const).map((one) => (
            <option key={one} value={one}>
              {t(`core.sign.order_${one}`)}
            </option>
          ))}
        </SelectField>
      )}
      {!several && <p className={`text-sm ${MUTED}`}>{t('core.sign.send_alone')}</p>}
      <TextField
        type="date"
        label={t('core.sign.until', { count: several ? 2 : 1 })}
        hint={t('core.sign.until_help')}
        min={page.today}
        max={first.last}
        value={until}
        error={errors.until}
        onChange={(event) => setUntil(event.target.value)}
      />
      <div className="space-y-2">
        <TextAreaField
          label={t('core.sign.message')}
          hint={t('core.sign.message_help')}
          rows={2}
          maxLength={first.max}
          value={message}
          error={errors.message}
          onChange={(event) => setMessage(event.target.value)}
        />
        <Button variant="ghost" className="-ms-3" aria-expanded={reading} onClick={() => setReading(!reading)}>
          {t(reading ? 'core.sign.mail_hide' : 'core.sign.mail_show')}
        </Button>
        {reading && <MailPreview mail={first.mail} message={message} until={until} />}
      </div>
      <CheckboxField
        label={t('core.sign.code_ask')}
        hint={t('core.sign.code_ask_help')}
        checked={code}
        onChange={(event) => setCode(event.target.checked)}
      />
      {!code && <Notice tone="warning">{t('core.sign.code_none')}</Notice>}
      <p className="rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-sm">
        {t('core.sign.send_word', { count: people.length })}
      </p>
    </FormDrawer>
  );
}

function MailPreview({ mail, message, until }: { mail: Send['mail']; message: string; until: string }) {
  const lines = (text: string) =>
    text
      .split(/\n\s*\n/)
      .filter((one) => one.trim())
      .map((one, at) => (
        <p key={at} className="break-words whitespace-pre-line">
          {one}
        </p>
      ));

  return (
    <div className={`${CARD} space-y-3 p-4 text-sm`}>
      <p className="font-semibold break-words">{mail.subject}</p>
      {lines(mail.body)}
      {lines(message)}
      <p>
        <span className="inline-block rounded-md border border-[var(--text-primary)] px-4 py-2 font-semibold">
          {mail.action}
        </span>
      </p>
      <p className={`text-xs ${MUTED}`}>{mail.footnote.replace('{until}', until ? formatDate(until) : '')}</p>
    </div>
  );
}

/** Gives somebody another link, at another e-mail. */
export function MoveDrawer({ home, page, person, at, onClose }: DrawerProps & { person: Person; at: number }) {
  const [email, setEmail] = useState('');
  const { errors, busy, send } = useSend(home, onClose);

  return (
    <FormDrawer
      title={t('core.sign.move')}
      submitLabel={t('core.sign.move_run')}
      processing={busy}
      dirty={email !== ''}
      onSubmit={() => send('/emails', { seen: page.seen, people: [at], email: email.trim() })}
      onClose={onClose}
    >
      {wrong(errors)}
      <p className="text-sm">{t('core.sign.move_about', { name: person.name })}</p>
      <TextField
        label={t('core.sign.move_to')}
        type="email"
        dir="ltr"
        autoComplete="off"
        maxLength={254}
        value={email}
        error={errors.email}
        onChange={(event) => setEmail(event.target.value)}
      />
      <p className={`text-xs ${MUTED}`}>{t('core.sign.move_kept')}</p>
    </FormDrawer>
  );
}

/** Keeps the text as it is, and says why to who asked for another one. */
export function AnswerDrawer({ home, page, name, at, onClose }: DrawerProps & { name: string; at: number }) {
  return (
    <WhyDrawer
      home={home}
      path="/answers"
      body={{ seen: page.seen, people: [at] }}
      title={t('core.sign.answer')}
      run={t('core.sign.send_run')}
      label={t('core.sign.answer_to', { name })}
      hint={t('core.sign.answer_help')}
      onClose={onClose}
    />
  );
}

/** Asks the server for a new link of somebody, which it says only once. */
export async function linkOf(home: string, person: number): Promise<string> {
  const response = await fetch(`${home}/links`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ person }),
    redirect: 'manual',
  });
  const said = response.ok ? ((await response.json()) as { link?: string }) : {};
  if (!said.link) throw new Error(`The link answered ${response.status}`);

  return said.link;
}
