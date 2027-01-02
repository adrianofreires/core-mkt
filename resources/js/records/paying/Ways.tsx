import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, formatMoney, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import { CardForm } from './CardForm';
import { KeepFields, yesTo, type Yes } from './KeepFields';
import type { Offer, PayWay } from './pay';

/** What the service gave to pay a charge. */
interface Shown {
  code: string;
  image?: string;
  link?: string;
  secret?: string;
}

const ON =
  'aria-pressed:bg-[var(--surface-base)] aria-pressed:font-medium aria-pressed:shadow-[var(--shadow-sm)] focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-solid)]';

interface WaysProps {
  offer: Offer;
  /** What to pay today. */
  amount: number;
  currency: string;
  /** Where the client chooses, or nothing for the team, which only looks. */
  path?: string;
  /** How to pay without a service, for when it does not answer. */
  how?: string;
  /** Who charges. */
  agency: string;
}

/** The ways to pay on the page of an invoice. Nothing is charged before the client chooses one. */
export function Ways({ offer: { ways, form, keep }, amount, currency, path, how, agency }: WaysProps) {
  const [way, setWay] = useState<PayWay | undefined>(
    // One form alone is open at once, because looking at it charges nothing.
    path && ways.length === 1 && form?.ways.includes(ways[0]) ? ways[0] : undefined,
  );
  const [got, setGot] = useState<Shown>();
  const [wrong, setWrong] = useState('');
  const [said, setSaid] = useState('');
  const [keeps, setKeeps] = useState(false);
  const [email, setEmail] = useState('');
  /** The code on the screen also allows the next ones. */
  const [allows, setAllows] = useState(false);
  const asked = useRef(0);

  const ask = async (chosen: PayWay, yes?: Yes) => {
    const response = await fetch(path!, {
      method: 'POST',
      headers: { Accept: 'application/json', 'content-type': 'application/json' },
      body: JSON.stringify({ way: chosen, ...yes }),
      redirect: 'manual',
    });

    return { ok: response.ok, answer: (await response.json().catch(() => ({}))) as Shown & { error?: string } };
  };

  const inside = !!way && !!path && !!form?.ways.includes(way);
  const asksKeep = !!way && !!path && !inside && !!keep?.ways.includes(way);
  // A client who wants to allow the next ones does not pay, by mistake, the code that only pays this one.
  const old = asksKeep && keeps && !allows;
  const choose = async (next: PayWay, yes?: Yes) => {
    const mine = ++asked.current;
    setWay(next);
    setGot(undefined);
    setWrong('');
    setSaid('');
    setAllows(!!yes);
    if (!yes) setKeeps(false);
    if (!path || form?.ways.includes(next)) return; // A form charges only when the client sends it.
    try {
      const { ok, answer } = await ask(next, yes);
      if (mine !== asked.current) return; // They chose another one by now.
      if (ok && (answer.code || answer.link)) setGot(answer);
      else setWrong(answer.error ?? t('core.pay.way_failed'));
      if (!ok) router.reload(); // Something changed, or somebody has just paid.
    } catch {
      if (mine === asked.current) setWrong(t('core.pay.way_failed'));
    }
  };

  // The page changes on its own when the money arrives.
  const waits = !!got || inside;
  useEffect(() => {
    if (!waits) return;
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') router.reload({ only: ['page', 'offer'] });
    }, 10_000);

    return () => clearInterval(timer);
  }, [waits]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(got!.code);
      setSaid(t('core.pay.way_copied'));
    } catch {
      setSaid(t('core.pay.way_copy_failed'));
    }
  };

  return (
    <div className="space-y-4">
      <div
        role="group"
        aria-label={t('core.pay.way_choose')}
        className="flex gap-1 rounded-md bg-[var(--surface-subtle)] p-1"
      >
        {ways.map((one) => (
          <button
            key={one}
            type="button"
            aria-pressed={way === one}
            className={`min-h-11 flex-1 rounded px-3 ${ON}`}
            onClick={() => void choose(one)}
          >
            {t(`core.pay.way_${one}`)}
          </button>
        ))}
      </div>
      <div role="status" className="space-y-4">
        {!way && <p className={MUTED}>{t('core.pay.way_choose_help')}</p>}
        {way && !path && <p>{t('core.pay.way_team')}</p>}
        {way && path && !inside && !got && !wrong && <p className={MUTED}>{t('core.pay.way_making')}</p>}
        {wrong && <p className="text-[var(--status-danger)]">{wrong}</p>}
        {wrong && how && <p className="break-words whitespace-pre-line">{how}</p>}
        {got && <p className="sr-only">{t(way === 'card' ? 'core.pay.way_card_ready' : 'core.pay.way_ready')}</p>}
      </div>
      {inside && (
        <CardForm
          form={form!}
          amount={amount}
          currency={currency}
          keep={keep?.ways.includes(way) ? keep : undefined}
          agency={agency}
          charge={async (yes) => (await ask(way, yes)).answer}
        />
      )}
      {got && allows && <p className="font-medium">{t('core.pay.keep_ready')}</p>}
      {got && !old && (
        <>
          {got.image && (
            // A camera needs a light square in both themes, which the PNG has.
            <img
              src={`data:image/png;base64,${got.image}`}
              alt={t('core.pay.way_image')}
              className="mx-auto size-56 rounded-md border border-[var(--border-subtle)]"
            />
          )}
          {way === 'card' && (
            <>
              <p>{t('core.pay.way_card_help')}</p>
              <a
                href={got.link}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-11 items-center rounded-md [background:var(--accent-fill)] px-4 font-medium text-[var(--accent-on-fill)] hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
              >
                {t('core.pay.way_open_card')}
              </a>
              <p className={`text-xs ${MUTED}`}>{t('core.pay.way_card_after')}</p>
            </>
          )}
        </>
      )}
      {got && !old && way !== 'card' && (
        <>
          <p>{t(way === 'pix' ? 'core.pay.way_pix_help' : 'core.pay.way_boleto_help')}</p>
          <p
            dir="ltr"
            className="max-h-24 overflow-y-auto rounded-md bg-[var(--surface-subtle)] px-3 py-2 text-start font-mono text-xs break-all"
            tabIndex={0}
          >
            {got.code}
          </p>
          <div className="flex flex-wrap items-center gap-3">
            <Button variant="primary" onClick={() => void copy()}>
              {t(way === 'pix' ? 'core.pay.way_copy_pix' : 'core.pay.way_copy_boleto')}
            </Button>
            {got.link && way === 'boleto' && (
              <a
                href={got.link}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-11 items-center underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--accent-solid)]"
              >
                {t('core.pay.way_open_boleto')}
              </a>
            )}
            <span role="status" className={`text-xs ${MUTED}`}>
              {said}
            </span>
          </div>
          <p className={`text-xs ${MUTED}`}>
            {t(way === 'pix' ? 'core.pay.way_pix_after' : 'core.pay.way_boleto_after')}
          </p>
        </>
      )}
      {asksKeep && (got || wrong) && (
        <form
          className="space-y-3 border-t border-[var(--border-subtle)] pt-4"
          onSubmit={(event) => {
            event.preventDefault();
            void choose(way!, yesTo(keep!, email));
          }}
        >
          <KeepFields
            keep={{ ...keep!, asks: keep!.asks && !allows }}
            help={t('core.pay.keep_help_pix', { agency, amount: formatMoney(keep!.upTo, currency) })}
            keeps={keeps}
            setKeeps={(next) => {
              setKeeps(next);
              if (!next && allows) void choose(way!); // Back to the code that only pays.
            }}
            email={email}
            setEmail={setEmail}
          />
          {keeps && !allows && <Button type="submit">{t('core.pay.keep_new_code')}</Button>}
        </form>
      )}
    </div>
  );
}
