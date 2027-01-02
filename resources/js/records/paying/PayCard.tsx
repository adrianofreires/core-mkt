import { useState } from 'react';
import { router, usePage } from '@inertiajs/react';
import {
  Button,
  Dialog,
  Notice,
  TextAreaField,
  TextField,
  formatDate,
  formatDateTime,
  formatMoney,
  languageName,
  moduleText,
  t,
} from '../../../../web/ui-kit';
import type { SharedProps } from '../../layouts/AgencyLayout';
import { FormDrawer } from '../FormDrawer';
import { useHold } from '../fresh';
import { CARD, H2, MUTED } from '../look';
import { byWay, type Automatic, type PayDesk, type Sent } from './pay';
import { Payments } from './Payments';

interface PayCardProps {
  desk: PayDesk;
  /** The page of the record. */
  address: string;
}

/** What the team does with the page where the client reads an invoice and how to pay it (EM-148). */
export function PayCard({ desk, address }: PayCardProps) {
  const { user } = usePage<SharedProps>().props;
  const [doing, setDoing] = useState<'send' | 'stop' | 'automatic'>();
  const [busy, setBusy] = useState(false);
  const [said, setSaid] = useState<{ text: string; bad?: boolean; link?: string }>();
  const home = `${address}/paying`;
  const when = (at: string) => formatDateTime(at, user.timeZone);

  const copy = async () => {
    setBusy(true);
    try {
      const link = await newLink(home);
      try {
        await navigator.clipboard.writeText(link);
        setSaid({ text: t('core.pay.copied') });
      } catch {
        setSaid({ text: '', link }); // The browser does not let the page write there.
      }
      router.reload({ only: ['paying'] });
    } catch {
      setSaid({ text: t('core.pay.copy_failed'), bad: true });
    }
    setBusy(false);
  };

  return (
    <section aria-labelledby="client-page" className={`${CARD} space-y-3 p-5 text-sm`}>
      <h2 id="client-page" className={H2}>
        {t('core.pay.card')}
      </h2>
      <p className={MUTED}>
        {desk.asks || desk.sent.length === 0 ? t('core.pay.card_about') : t('core.pay.card_done')}
      </p>
      <a
        href={home}
        className="inline-flex min-h-6 items-center underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)] max-md:min-h-11"
      >
        {t('core.pay.see')}
      </a>
      {desk.asks && desk.closed && <p className={`text-xs ${MUTED}`}>{t('core.pay.card_closed')}</p>}
      {desk.sends && !desk.copies && <p className={`text-xs ${MUTED}`}>{t('core.pay.card_test')}</p>}
      {desk.nameless && <p className={`text-xs ${MUTED}`}>{t('core.pay.nameless')}</p>}
      {(desk.waits ?? []).map((one) => (
        <Notice key={one.paidOn + one.gross} tone="warning">
          {t('core.pay.waits', { amount: formatMoney(one.gross, desk.currency), date: formatDate(one.paidOn) })}{' '}
          {moduleText(one.why)}
        </Notice>
      ))}
      {desk.sent.length > 0 && (
        <ul className="divide-y divide-[var(--border-subtle)] border-y border-[var(--border-subtle)]">
          {desk.sent.map((one) => (
            <li key={one.email} className="space-y-0.5 py-2.5 break-words">
              {one.email ? (
                <bdi dir="ltr" className="font-medium">
                  {one.email}
                </bdi>
              ) : (
                <span className="font-medium">{t('core.pay.sent_copied', { name: one.by })}</span>
              )}
              <span className={`block text-xs ${one.failed ? 'text-[var(--status-danger)]' : MUTED}`}>
                {stateOf(one, when)}
              </span>
              {one.opened && (
                <span className={`block text-xs ${MUTED}`}>{t('core.pay.sent_opened', { at: when(one.opened) })}</span>
              )}
            </li>
          ))}
        </ul>
      )}
      {said && (
        <div role="status">
          {said.link ? (
            <TextField label={t('core.pay.copy')} dir="ltr" readOnly value={said.link} onChange={() => undefined} />
          ) : (
            <p className={said.bad ? 'text-[var(--status-danger)]' : MUTED}>{said.text}</p>
          )}
        </div>
      )}
      <div className="flex flex-wrap gap-2 empty:hidden">
        {desk.sends && desk.mails && (
          <Button onClick={() => setDoing('send')}>
            {t(desk.sent.some(({ email }) => email) ? 'core.pay.send_again' : 'core.pay.send')}
          </Button>
        )}
        {desk.sends && desk.copies && (
          <Button variant="ghost" disabled={busy} onClick={() => void copy()}>
            {t('core.pay.copy')}
          </Button>
        )}
        {desk.sent.length > 0 && desk.stops && (
          <Button variant="ghost" onClick={() => setDoing('stop')}>
            {t('core.pay.stop')}
          </Button>
        )}
      </div>
      {desk.automatic && (
        <div className="space-y-1.5 border-t border-[var(--border-subtle)] pt-3">
          <h3 className="font-medium">{t('core.pay.auto')}</h3>
          {auto(desk.automatic, desk.due).map((text) => (
            <p key={text} className={MUTED}>
              {text}
            </p>
          ))}
          {desk.stops && (
            <Button variant="ghost" onClick={() => setDoing('automatic')}>
              {t('core.pay.auto_stop')}
            </Button>
          )}
        </div>
      )}
      {!!desk.payments?.length && <Payments desk={desk} home={home} />}
      {doing === 'send' && <SendDrawer desk={desk} home={home} onClose={() => setDoing(undefined)} />}
      {doing === 'stop' && <Stop home={home} onClose={() => setDoing(undefined)} />}
      {doing === 'automatic' && desk.automatic && (
        <StopAutomatic of={desk.automatic} home={home} onClose={() => setDoing(undefined)} />
      )}
    </section>
  );
}

/** What the team reads about the payments that the client allowed (EM-154). */
function auto(of: Automatic, due: string): string[] {
  const { what, label, upTo, currency, since, email } = of;
  const all = [
    t(byWay('core.pay.auto_team', of), { amount: formatMoney(upTo, currency), card: label, date: formatDate(since) }),
  ];
  if (email) all.push(t('core.pay.auto_team_email', { email }));
  if (what === 'takes') all.push(t(byWay('core.pay.auto_team_takes', of), { date: formatDate(due) }));
  else if (what === 'more') all.push(t('core.pay.auto_team_more'));
  else if (what) all.push(t(byWay(`core.pay.auto_team_${what}`, of)));

  return all;
}

function stateOf({ email, at, failed }: Sent, when: (at: string) => string): string {
  if (failed) return t('core.pay.sent_failed');
  if (!at) return t('core.pay.sent_waiting');

  return t(email ? 'core.pay.sent_to' : 'core.pay.sent_copied_at', { at: when(at) });
}

function SendDrawer({ desk, home, onClose }: { desk: PayDesk; home: string; onClose: () => void }) {
  const [email, setEmail] = useState(desk.email);
  const [message, setMessage] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  return (
    <FormDrawer
      title={t('core.pay.send')}
      submitLabel={t('core.pay.send_run')}
      processing={busy}
      dirty={message !== '' || email !== desk.email}
      onSubmit={() => {
        setBusy(true);
        router.post(
          home,
          { email: email.trim(), message },
          {
            preserveScroll: true,
            preserveState: true,
            onSuccess: onClose,
            onError: setErrors,
            onFinish: () => setBusy(false),
          },
        );
      }}
      onClose={onClose}
    >
      {errors.pay && <Notice tone="danger">{errors.pay}</Notice>}
      <p className="text-sm">
        {t('core.pay.send_about')} {t('core.pay.send_language', { language: languageName(desk.locale) })}
      </p>
      <TextField
        label={t('core.clients.email')}
        type="email"
        dir="ltr"
        autoComplete="off"
        maxLength={254}
        value={email}
        error={errors.email}
        onChange={(event) => setEmail(event.target.value)}
      />
      <TextAreaField
        label={t('core.sign.message')}
        hint={t('core.pay.message_help')}
        rows={3}
        maxLength={desk.max}
        value={message}
        error={errors.message}
        onChange={(event) => setMessage(event.target.value)}
      />
    </FormDrawer>
  );
}

function Stop({ home, onClose }: { home: string; onClose: () => void }) {
  useHold(true);

  return (
    <Dialog title={t('core.pay.stop_ask')} onClose={onClose}>
      <p className="text-sm">{t('core.pay.stop_help')}</p>
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button
          variant="danger"
          onClick={() =>
            router.post(`${home}/stop`, {}, { preserveScroll: true, preserveState: true, onFinish: onClose })
          }
        >
          {t('core.pay.stop')}
        </Button>
      </div>
    </Dialog>
  );
}

function StopAutomatic({ of, home, onClose }: { of: Automatic; home: string; onClose: () => void }) {
  useHold(true);

  return (
    <Dialog title={t('core.pay.auto_stop_ask')} onClose={onClose}>
      <p className="text-sm">{t(byWay('core.pay.auto_stop_help', of))}</p>
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          {t('core.form.cancel')}
        </Button>
        <Button
          variant="danger"
          onClick={() =>
            router.post(`${home}/automatic/stop`, {}, { preserveScroll: true, preserveState: true, onFinish: onClose })
          }
        >
          {t('core.pay.auto_stop')}
        </Button>
      </div>
    </Dialog>
  );
}

/** Asks the server for a new link, which it says only once. */
async function newLink(home: string): Promise<string> {
  const response = await fetch(`${home}/link`, {
    method: 'POST',
    headers: { Accept: 'application/json' },
    redirect: 'manual',
  });
  const said = response.ok ? ((await response.json()) as { link?: string }) : {};
  if (!said.link) throw new Error(`The link answered ${response.status}`);

  return said.link;
}
