import { useState, type ReactNode } from 'react';
import {
  AgencyMark,
  Avatar,
  Button,
  IconMore,
  IconTrash,
  Menu,
  TextAreaField,
  currentLocale,
  t,
} from '../../../../web/ui-kit';
import { stamp } from '../comments/talk';
import { useHold } from '../fresh';
import { MUTED } from '../look';
import type { ClientMessage, ClientTalk } from './types';

interface MessagesProps {
  talk: ClientTalk;
  agency: { name: string; logo: string };
  timeZone: string;
  empty: string;
  onEarlier: () => void;
  /** Says who is of the client, for the team. */
  names?: boolean;
  onErase?: (id: string) => void;
}

/** What the agency and a client wrote to each other, the oldest first. */
export function Messages({ talk, agency, timeZone, empty, onEarlier, names, onErase }: MessagesProps) {
  if (talk.messages.length === 0) return <p className={`text-sm ${MUTED}`}>{empty}</p>;

  return (
    <>
      {talk.earlier && (
        <Button variant="ghost" className="-ms-3" onClick={onEarlier}>
          {t('core.showing.earlier')}
        </Button>
      )}
      <ul className="space-y-4">
        {talk.messages.map((one) => (
          <Bubble
            key={one.id}
            one={one}
            agency={agency}
            timeZone={timeZone}
            about={names && one.client ? t('core.showing.client') : undefined}
            onErase={onErase && one.mine && !one.client && !one.gone && !one.mark ? () => onErase(one.id) : undefined}
          />
        ))}
      </ul>
    </>
  );
}

interface BubbleProps {
  one: ClientMessage;
  agency: { name: string; logo: string };
  timeZone: string;
  about?: string;
  onErase?: () => void;
}

function Bubble({ one, agency, timeZone, about, onErase }: BubbleProps) {
  const team = !one.client && !one.name;
  const name = one.name || t(team ? 'core.showing.team' : 'core.showing.someone', { agency: agency.name });
  let said: ReactNode = <p className="mt-1 text-sm break-words whitespace-pre-line">{one.text}</p>;
  if (one.gone) said = <p className={`mt-1 text-sm italic ${MUTED}`}>{t('core.showing.gone')}</p>;
  if (one.file)
    said = <p className={`mt-1 text-sm break-words ${MUTED}`}>{t('core.showing.sent_file', { name: one.file })}</p>;

  return (
    <li className="flex gap-3">
      {team ? <AgencyMark name={agency.name} image={agency.logo} /> : <Avatar name={name} team={!one.client} />}
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
          <bdi className="font-medium break-words">{name}</bdi>
          {about && <span className={`text-xs ${MUTED}`}>{about}</span>}
          <time dateTime={one.at} className={`text-xs tabular-nums ${MUTED}`}>
            {stamp(one.at, timeZone, currentLocale())}
          </time>
        </p>
        {one.mark && (
          <p
            className={`mt-1 w-fit rounded-md px-1.5 py-0.5 text-xs font-medium ${
              one.mark === 'asks'
                ? 'bg-[var(--status-warning-soft)] text-[var(--status-warning)]'
                : `bg-[var(--surface-subtle)] ${MUTED}`
            }`}
          >
            {t(one.mark === 'asks' ? 'core.showing.asks' : 'core.showing.kept')}
          </p>
        )}
        {said}
      </div>
      {onErase && (
        <Menu
          label={t('core.showing.options')}
          icon={<IconMore />}
          choices={[{ id: 'erase', label: t('core.showing.erase'), icon: <IconTrash />, onSelect: onErase }]}
        />
      )}
    </li>
  );
}

interface WriteProps {
  label: string;
  hint?: string;
  send: string;
  max: number;
  disabled?: boolean;
  /** Goes between the field and the button. */
  children?: ReactNode;
  /** Runs fn when the message is there, or answers what is wrong. */
  onSend: (text: string, done: { sent: () => void; wrong: (message: string) => void; end: () => void }) => void;
}

/** The field of a message. What somebody wrote stays there until it is sent. */
export function Write({ label, hint, send, max, disabled, children, onSend }: WriteProps) {
  const [text, setText] = useState('');
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  useHold(text !== '');

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (busy || disabled) return;
        setBusy(true);
        setError(undefined);
        onSend(text, { sent: () => setText(''), wrong: setError, end: () => setBusy(false) });
      }}
    >
      <TextAreaField
        label={label}
        hint={hint}
        rows={3}
        maxLength={max}
        disabled={disabled}
        value={text}
        error={error}
        onChange={(event) => setText(event.target.value)}
      />
      {children && <div className="mt-3">{children}</div>}
      <div className="mt-3 flex justify-end">
        <Button type="submit" variant="primary" disabled={disabled || busy}>
          {send}
        </Button>
      </div>
    </form>
  );
}
