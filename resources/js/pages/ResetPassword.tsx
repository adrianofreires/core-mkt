import type { FormEvent } from 'react';
import { Link, useForm } from '@inertiajs/react';
import { Button, PasswordField, t } from '../../../web/ui-kit';
import { useEntry } from '../entry';
import { CheckingLink, EntryLayout, entryLinkClass, useLinkToken } from '../layouts/EntryLayout';

export default function ResetPassword({ valid, minCharacters }: { valid: boolean; minCharacters: number }) {
  const { base } = useEntry();
  const path = `${base}/reset-password`;
  const opening = useLinkToken(path);
  const form = useForm({ password: '' });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    form.post(path);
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
        <Link href={`${base}/forgot-password`} className={entryLinkClass}>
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
