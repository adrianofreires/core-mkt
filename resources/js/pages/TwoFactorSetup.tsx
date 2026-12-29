import type { FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, Notice, QRCode, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import { EntryLayout, entryLinkClass } from '../layouts/EntryLayout';

interface TwoFactorSetupProps {
  /** The person cannot use the ERP without it. */
  required: boolean;
  secret: string;
  uri: string;
  qr: { size: number; path: string };
}

export default function TwoFactorSetup({ required, secret, uri, qr }: TwoFactorSetupProps) {
  const { portal, base, twoFactor } = useEntry();
  const form = useForm<{ code: string; form?: string }>({ code: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(`${base}/two-factor/setup`, { onError: () => form.reset('code') });
  };

  return (
    <EntryLayout title={t('core.two_factor.setup')}>
      <div className="space-y-4 text-sm text-[var(--text-secondary)]">
        {required && <p>{t(portal ? 'core.portal.factor_required_help' : 'core.two_factor.required_help')}</p>}
        <p>{t('core.two_factor.setup_steps')}</p>
        <div className="flex justify-center">
          <QRCode label={t('core.two_factor.qr')} size={qr.size} path={qr.path} />
        </div>
        <div className="space-y-1">
          <p>{t('core.two_factor.key')}</p>
          <p className="font-mono break-words text-[var(--text-primary)]" dir="ltr">
            {secret.match(/.{1,4}/g)?.join(' ')}
          </p>
          <a href={uri} className={`${entryLinkClass} md:hidden`}>
            {t('core.two_factor.open_app')}
          </a>
        </div>
      </div>
      <form onSubmit={submit} className="space-y-4">
        {form.errors.form && <Notice tone="danger">{form.errors.form}</Notice>}
        <TextField
          label={t('core.two_factor.app_code')}
          name="code"
          dir="ltr"
          inputMode="numeric"
          autoComplete="one-time-code"
          required
          value={form.data.code}
          onChange={(event) => form.setData('code', event.target.value)}
          error={form.errors.code}
        />
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {t('core.two_factor.enable')}
        </Button>
      </form>
      {required ? (
        <Link href={`${base}/logout`} method="post" as="button" className={entryLinkClass}>
          {t('core.two_factor.sign_in_as_other')}
        </Link>
      ) : (
        <Link href={twoFactor} className={entryLinkClass}>
          {t('core.identity.cancel')}
        </Link>
      )}
    </EntryLayout>
  );
}
