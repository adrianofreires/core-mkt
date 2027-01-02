import { useEffect, useRef, useState } from 'react';
import { router } from '@inertiajs/react';
import { Button, CheckboxField, TextField, formatMoney, t } from '../../../../web/ui-kit';
import { MUTED } from '../look';
import type { Keep, Offer } from './pay';
import { loadStripe, type Stripe, type StripeElements } from './stripe';

/** The yes of a client to the next charges, with the amount that they read. */
export interface Yes {
  keep: true;
  upTo: number;
  email?: string;
}

interface CardFormProps {
  form: NonNullable<Offer['form']>;
  /** What the client pays today. */
  amount: number;
  currency: string;
  /** What the client may allow for the next ones, and to whom (EM-154). */
  keep?: Keep;
  agency: string;
  /** Asks the server for the secret of the charge. */
  charge: (yes?: Yes) => Promise<{ secret?: string; error?: string }>;
}

/** Copies the look of the page, which the frame of the service does not reach. */
function look() {
  const style = getComputedStyle(document.documentElement);
  const of = (name: string) => style.getPropertyValue(name).trim();

  return {
    theme: 'flat',
    variables: {
      colorPrimary: of('--accent-solid'),
      colorBackground: of('--surface-subtle'),
      colorText: of('--text-primary'),
      colorTextSecondary: of('--text-secondary'),
      colorTextPlaceholder: of('--text-tertiary'),
      colorDanger: of('--status-danger'),
      borderRadius: '8px',
      fontFamily: of('--font-sans'),
      fontSizeBase: '16px',
    },
  };
}

/** The fields of a card on the page of an invoice, which the service draws in frames of its own (EM-151). */
export function CardForm({ form, amount, currency, keep, agency, charge }: CardFormProps) {
  const at = useRef<HTMLDivElement>(null);
  const made = useRef<{ stripe: Stripe; elements: StripeElements }>(undefined);
  const [step, setStep] = useState<'loading' | 'ready' | 'paying' | 'done' | 'down'>('loading');
  const [wrong, setWrong] = useState('');
  const [keeps, setKeeps] = useState(false);
  const [email, setEmail] = useState('');

  useEffect(() => {
    let gone = false;
    let close = () => {};
    loadStripe(form.script).then(
      (load) => {
        if (gone || !at.current) return;
        const stripe = load(form.key, { locale: document.documentElement.lang || 'auto' });
        const elements = stripe.elements({
          mode: 'payment',
          amount,
          currency: currency.toLowerCase(),
          allowedPaymentMethodTypes: ['card'],
          appearance: look(),
        });
        const element = elements.create('payment', {
          wallets: { applePay: 'never', googlePay: 'never', link: 'never' },
        });
        element.on('ready', () => !gone && setStep('ready'));
        element.on('loaderror', () => !gone && setStep('down'));
        element.mount(at.current);
        made.current = { stripe, elements };
        close = () => element.destroy();
      },
      () => !gone && setStep('down'),
    );

    return () => {
      gone = true;
      close();
    };
  }, [form.script, form.key, amount, currency]);

  const pay = async () => {
    const { stripe, elements } = made.current!;
    setStep('paying');
    setWrong('');
    const yes: Yes | undefined =
      keep && keeps ? { keep: true, upTo: keep.upTo, email: keep.asks ? email.trim() : undefined } : undefined;
    const stop = (why?: string) => {
      setWrong(why || t('core.pay.way_form_failed'));
      setStep('ready');
    };
    try {
      elements.update({ setupFutureUsage: yes ? 'off_session' : null });
      const checked = await elements.submit();
      if (checked.error) return setStep('ready'); // The fields already say what is wrong.
      const { secret, error } = await charge(yes);
      if (!secret) return stop(error);
      const paid = await stripe.confirmPayment({
        elements,
        clientSecret: secret,
        confirmParams: { return_url: window.location.origin + window.location.pathname },
        redirect: 'if_required',
      });
      if (paid.error) return stop(paid.error.message);
      setStep('done');
      await charge(yes); // The server asks the service now, and the page says that it was paid.
      router.reload({ only: ['page', 'offer'] });
    } catch {
      stop();
    }
  };

  if (step === 'down') {
    return (
      <p role="status" className="text-[var(--status-danger)]">
        {t('core.pay.way_form_down')}
      </p>
    );
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault();
        void pay();
      }}
    >
      <p>{t('core.pay.way_form_help', { name: form.name })}</p>
      {step === 'loading' && (
        <p role="status" className={MUTED}>
          {t('core.pay.way_making')}
        </p>
      )}
      <div ref={at} hidden={step === 'done'} />
      {keep && step !== 'done' && (
        <fieldset disabled={step === 'paying'} className="space-y-3">
          <CheckboxField
            label={t('core.pay.keep')}
            hint={t('core.pay.keep_help', { agency, amount: formatMoney(keep.upTo, currency), name: form.name })}
            checked={keeps}
            onChange={(event) => setKeeps(event.target.checked)}
          />
          {keeps && keep.asks && (
            <TextField
              label={t('core.pay.keep_email')}
              type="email"
              dir="ltr"
              autoComplete="email"
              required
              maxLength={254}
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
          )}
        </fieldset>
      )}
      {wrong && (
        <p role="alert" className="text-[var(--status-danger)]">
          {wrong}
        </p>
      )}
      {step === 'done' ? (
        <p role="status">{t('core.pay.way_form_done')}</p>
      ) : (
        <Button type="submit" variant="primary" disabled={step !== 'ready'}>
          {step === 'paying'
            ? t('core.pay.way_form_paying')
            : t('core.pay.way_form_pay', { amount: formatMoney(amount, currency) })}
        </Button>
      )}
    </form>
  );
}
