import type { FormEvent } from 'react';
import { Link, useForm, usePage } from '@inertiajs/react';
import { Button, Notice, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from '../layouts/AgencyLayout';
import { EntryLayout, entryLinkClass } from '../layouts/EntryLayout';

export default function ForgotPassword({ available }: { available: boolean }) {
  const { base } = useEntry();
  const { status } = usePage<SharedProps>().props;
  const form = useForm<{ email: string; form?: string }>({ email: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(`${base}/forgot-password`);
  };

  return (
    <EntryLayout title={t('core.auth.forgot_password')}>
      {available ? (
        <form onSubmit={submit} className="space-y-4">
          <p className="text-sm text-[var(--text-secondary)]">{t('core.auth.forgot_password_help')}</p>
          {status && !form.errors.form && <Notice tone="positive">{status}</Notice>}
          {form.errors.form && <Notice tone="danger">{form.errors.form}</Notice>}
          <TextField
            label={t('core.auth.email')}
            type="email"
            name="email"
            dir="ltr"
            autoComplete="username"
            autoFocus
            required
            value={form.data.email}
            onChange={(event) => form.setData('email', event.target.value)}
            error={form.errors.email}
          />
          <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
            {t('core.auth.send_link')}
          </Button>
        </form>
      ) : (
        <Notice tone="warning">{t('core.auth.mail_unavailable')}</Notice>
      )}
      <Link href={`${base}/login`} className={entryLinkClass}>
        {t('core.auth.back_to_sign_in')}
      </Link>
    </EntryLayout>
  );
}
