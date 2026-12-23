import type { FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, PasswordField, t } from '../../../web/ui-kit';
import { CheckingLink, EntryLayout, entryLinkClass, useLinkToken } from '../layouts/EntryLayout';

const PATH = '/auth/agency/reset-password';

export default function ResetPassword({ valid, minCharacters }: { valid: boolean; minCharacters: number }) {
  const opening = useLinkToken(PATH);
  const form = useForm({ password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(PATH);
  };

  if (opening) {
    return (
      <EntryLayout title={t('core.auth.new_password')}>
        <CheckingLink />
      </EntryLayout>
    );
  }
  if (!valid) {
    return (
      <EntryLayout title={t('core.auth.link_invalid')}>
        <p className="text-sm text-[var(--text-secondary)]">{t('core.auth.link_invalid_reset')}</p>
        <Link href="/auth/agency/forgot-password" className={entryLinkClass}>
          {t('core.auth.ask_new_link')}
        </Link>
      </EntryLayout>
    );
  }

  return (
    <EntryLayout title={t('core.auth.new_password')}>
      <form onSubmit={submit} className="space-y-4">
        <PasswordField
          label={t('core.auth.password')}
          name="password"
          autoFocus
          required
          minLength={minCharacters}
          hint={t('core.auth.password_hint', { min: minCharacters })}
          value={form.data.password}
          onChange={(event) => form.setData('password', event.target.value)}
          error={form.errors.password}
        />
        <Button type="submit" variant="primary" className="w-full" disabled={form.processing}>
          {t('core.auth.save_password')}
        </Button>
      </form>
    </EntryLayout>
  );
}
