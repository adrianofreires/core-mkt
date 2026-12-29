import type { FormEvent } from 'react';
import { Link, useForm, usePage } from '@inertiajs/react';
import { Button, Notice, TextField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import type { SharedProps } from '../layouts/AgencyLayout';
import { EntryLayout, entryLinkClass } from '../layouts/EntryLayout';

export default function SignIn() {
  const { portal, base } = useEntry();
  const { agency, status } = usePage<SharedProps>().props;
  const form = useForm<{ email: string; password: string; form?: string }>({ email: '', password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(`${base}/login`, { onError: () => form.reset('password') });
  };

  return (
    <EntryLayout title={portal ? t('core.portal.sign_in') : t('core.auth.sign_in_to', { agency: agency.name })}>
      <form onSubmit={submit} className="space-y-4">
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
        <TextField
          label={t('core.auth.password')}
          type="password"
          name="password"
          dir="ltr"
          autoComplete="current-password"
          required
          value={form.data.password}
          onChange={(event) => form.setData('password', event.target.value)}
          error={form.errors.password}
        />
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {t('core.auth.sign_in')}
        </Button>
      </form>
      <Link href={`${base}/forgot-password`} className={entryLinkClass}>
        {t('core.auth.forgot_password')}
      </Link>
    </EntryLayout>
  );
}
