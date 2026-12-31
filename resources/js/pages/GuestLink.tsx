import type { FormEvent } from 'react';
import { router, useForm, usePage } from '@inertiajs/react';
import { Button, Notice, TextField, t } from '../../../web/ui-kit';
import { CheckingLink, EntryLayout, entryLinkClass, useLinkToken } from '../layouts/EntryLayout';
import type { GuestProps } from '../layouts/GuestLayout';

const PATH = '/g';

interface GuestLinkProps {
  /** Ask is for a code, and enter for an agency that asks for none. */
  step: 'again' | 'dead' | 'ask' | 'enter' | 'code';
  /** The e-mail of the contact with most of it hidden. */
  hint?: string;
  /** Where to ask for another link, if the agency wrote it. */
  email: string;
  minutes: number;
  /** The server can send e-mail. */
  mail: boolean;
}

/** The way in for who has a link. Before the code it says nothing about what is behind it. */
export default function GuestLink({ step, hint = '', email, minutes, mail }: GuestLinkProps) {
  const opening = useLinkToken(PATH);
  const { status } = usePage<GuestProps>().props;
  const form = useForm({ code: '' });
  const ask = () =>
    router.post(`${PATH}/code`, {}, { preserveState: true, onError: (errors) => form.setError('code', errors.code) });

  if (opening) {
    return (
      <EntryLayout title={t('core.guest.title')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (step === 'again' || step === 'dead') {
    return (
      <EntryLayout title={t(`core.guest.${step}_title`)}>
        <p className="text-sm break-words">
          {step === 'again'
            ? t('core.guest.again_help')
            : email
              ? t('core.guest.dead_help_email', { email })
              : t('core.guest.dead_help')}
        </p>
      </EntryLayout>
    );
  }
  if (step === 'ask') {
    return (
      <EntryLayout title={t('core.guest.ask_title')}>
        <p className="text-sm">{t('core.guest.ask_help')}</p>
        {(form.errors.code || !mail) && (
          <Notice tone="danger">{form.errors.code || t('core.auth.mail_unavailable')}</Notice>
        )}
        <Button variant="primary" className="min-h-11 w-full" disabled={!mail} onClick={ask}>
          {t('core.guest.send_code')}
        </Button>
      </EntryLayout>
    );
  }
  if (step === 'enter') {
    return (
      <EntryLayout title={t('core.guest.enter_title')}>
        <p className="text-sm">{t('core.guest.enter_help')}</p>
        {form.errors.code && <Notice tone="danger">{form.errors.code}</Notice>}
        <Button
          variant="primary"
          className="min-h-11 w-full"
          disabled={form.processing}
          onClick={() => form.post(`${PATH}/enter`)}
        >
          {t('core.guest.continue')}
        </Button>
      </EntryLayout>
    );
  }
  const enter = (event: FormEvent) => {
    event.preventDefault();
    form.post(`${PATH}/enter`, { onError: () => form.reset('code') });
  };

  return (
    <EntryLayout title={t('core.guest.code_title')}>
      {status && <Notice tone="positive">{status}</Notice>}
      <form noValidate onSubmit={enter} className="space-y-5">
        <p className="text-sm break-words">{t('core.guest.code_help', { email: hint, minutes })}</p>
        <TextField
          label={t('core.guest.code')}
          name="code"
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={6}
          dir="ltr"
          autoFocus
          required
          value={form.data.code}
          error={form.errors.code}
          onChange={(event) => {
            form.setData('code', event.target.value.replace(/\D/g, ''));
            form.clearErrors();
          }}
          className="text-center font-mono text-lg tracking-[.4em]"
        />
        <Button
          type="submit"
          variant="primary"
          className="min-h-11 w-full"
          disabled={form.processing || form.data.code.length < 6}
        >
          {t('core.guest.continue')}
        </Button>
      </form>
      <button type="button" onClick={ask} className={`${entryLinkClass} block text-start`}>
        {t('core.guest.send_again')}
      </button>
    </EntryLayout>
  );
}
