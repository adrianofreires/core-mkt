import { useState, type FormEvent } from 'react';
import { Link, useForm, usePage } from '@inertiajs/react';
import { Button, Notice, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from '../layouts/AgencyLayout';
import { EntryLayout, entryLinkClass } from '../layouts/EntryLayout';

export default function TwoFactorChallenge() {
  const { portal, base } = useEntry();
  const { agency } = usePage<SharedProps>().props;
  const [recovery, setRecovery] = useState(false);
  const form = useForm<{ code: string; form?: string }>({ code: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(`${base}/two-factor`, { onError: () => form.reset('code') });
  };

  return (
    <EntryLayout title={t('core.two_factor.title')}>
      <form onSubmit={submit} className="space-y-4">
        {form.errors.form && <Notice tone="danger">{form.errors.form}</Notice>}
        <p className="text-sm text-[var(--text-secondary)]">
          {recovery
            ? t(portal ? 'core.portal.lost_app' : 'core.two_factor.lost_app')
            : t('core.two_factor.app_help', { agency: agency.name })}
        </p>
        <TextField
          key={recovery ? 'recovery' : 'app'}
          label={recovery ? t('core.two_factor.recovery_code') : t('core.two_factor.app_code')}
          name="code"
          dir="ltr"
          inputMode={recovery ? 'text' : 'numeric'}
          autoComplete={recovery ? 'off' : 'one-time-code'}
          autoFocus
          required
          value={form.data.code}
          onChange={(event) => form.setData('code', event.target.value)}
          error={form.errors.code}
        />
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {t('core.two_factor.verify')}
        </Button>
      </form>
      <div className="space-y-2">
        <button
          type="button"
          className={`${entryLinkClass} block text-start`}
          onClick={() => {
            form.reset('code');
            form.clearErrors();
            setRecovery(!recovery);
          }}
        >
          {recovery ? t('core.two_factor.use_app') : t('core.two_factor.use_recovery')}
        </button>
        <Link href={`${base}/logout`} method="post" as="button" className={`${entryLinkClass} block text-start`}>
          {t('core.two_factor.sign_in_as_other')}
        </Link>
      </div>
    </EntryLayout>
  );
}
