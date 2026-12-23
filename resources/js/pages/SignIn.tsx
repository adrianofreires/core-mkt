import '../../../web/ui-kit/tokens.css';
import type { FormEvent } from 'react';
import { useForm, usePage } from '@inertiajs/react';
import { Button, TextField, t } from '../../../web/ui-kit';
import type { SharedProps } from '../layouts/AgencyLayout';

export default function SignIn() {
  const { agency } = usePage<SharedProps>().props;
  const form = useForm<{ email: string; password: string; form?: string }>({ email: '', password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post('/auth/agency/login', { onError: () => form.reset('password') });
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[var(--surface-canvas)] px-6 py-10 text-[var(--text-primary)]">
      <main className="w-full max-w-sm space-y-6 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-6">
        <h1 className="text-xl font-semibold tracking-tight">{t('core.auth.sign_in_to', { agency: agency.name })}</h1>
        <form onSubmit={submit} className="space-y-4">
          {form.errors.form && (
            <p
              role="alert"
              className="rounded-md bg-[var(--status-danger-soft)] px-3 py-2 text-sm text-[var(--status-danger)]"
            >
              {form.errors.form}
            </p>
          )}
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
      </main>
    </div>
  );
}
